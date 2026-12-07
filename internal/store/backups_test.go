package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupBackups(t *testing.T, keep int, auto bool) {
	t.Helper()
	setup(t)
	SetBackups(keep, auto)
	t.Cleanup(func() { SetBackups(DefaultBackupsKeep, false) })
}

func mustBackup(t *testing.T) BackupInfo {
	t.Helper()
	b, err := CreateBackup("")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	return b
}

func listNames(t *testing.T) []string {
	t.Helper()
	list, err := ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range list {
		out = append(out, b.Name)
	}
	return out
}

func TestBackupOpensWithPasswordAndHoldsNothingReadable(t *testing.T) {
	setupBackups(t, 10, false)
	mustSave(t, "visible-title", "visible-category", "hunter2-value")
	b := mustBackup(t)

	reports, err := InspectBackups(testPassword)
	if err != nil || len(reports) != 1 {
		t.Fatalf("InspectBackups = %v, %v", reports, err)
	}
	if r := reports[0]; r.Name != b.Name || r.Health != FileOK || r.Entries != 1 {
		t.Errorf("report = %+v, want %s OK with 1 secret", r, b.Name)
	}
	raw, err := os.ReadFile(b.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"visible-title", "visible-category", "hunter2-value"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the backup contains %q in clear", s)
		}
	}
}

func TestBackupsKeepExactlyTheNewestN(t *testing.T) {
	setupBackups(t, 3, false)
	var made []string
	for _, title := range []string{"a", "b", "c", "d", "e"} {
		mustSave(t, title, "X", "v")
		made = append(made, mustBackup(t).Name)
	}
	got := listNames(t)
	want := []string{made[4], made[3], made[2]}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("backups = %v, want the newest three %v", got, want)
	}
}

func TestBackupOfUnchangedVaultIsNotRepeated(t *testing.T) {
	setupBackups(t, 10, false)
	mustSave(t, "a", "X", "v")
	first := mustBackup(t)
	if again := mustBackup(t); again.Name != first.Name || len(listNames(t)) != 1 {
		t.Errorf("second backup = %s, list %v; want the first one reused", again.Name, listNames(t))
	}
}

func TestBackupToAnotherFolderKeepsEverything(t *testing.T) {
	setupBackups(t, 1, false)
	mustSave(t, "a", "X", "v")
	dir := filepath.Join(t.TempDir(), "out")
	for range 3 {
		if _, err := CreateBackup(dir); err != nil {
			t.Fatal(err)
		}
	}
	list, err := listBackupsIn(dir)
	if err != nil || len(list) != 3 {
		t.Errorf("%d backups in %s (%v), want 3: -o never rotates", len(list), dir, err)
	}
	if n := len(listNames(t)); n != 0 {
		t.Errorf("%d backups in the default folder, want none", n)
	}
}

func TestBackupRefusesDamagedVault(t *testing.T) {
	setupBackups(t, 10, false)
	mustSave(t, "a", "X", "v")
	p, _ := VaultPath()
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateBackup(""); !errors.Is(err, ErrVaultCorrupt) {
		t.Errorf("CreateBackup of a damaged vault = %v, want ErrVaultCorrupt", err)
	}
	if n := len(listNames(t)); n != 0 {
		t.Errorf("%d backups of a damaged vault", n)
	}
}

func TestPasswordChangeAndRotationDeleteOldBackups(t *testing.T) {
	for _, rotate := range []bool{false, true} {
		setupBackups(t, 10, false)
		mustSave(t, "a", "X", "v")
		mustBackup(t)
		var err error
		if rotate {
			_, err = RotateKey(testPassword, "another long password")
		} else {
			err = ChangePassword(testPassword, "another long password")
		}
		if err != nil {
			t.Fatalf("rotate=%v: %v", rotate, err)
		}
		if n := len(listNames(t)); n != 0 {
			t.Errorf("rotate=%v: %d backups left; they hold the old password", rotate, n)
		}
	}
}

func TestPasswordChangeMakesFirstBackupWhenAutomatic(t *testing.T) {
	setupBackups(t, 10, true)
	mustSave(t, "a", "X", "v")
	mustBackup(t)
	if err := ChangePassword(testPassword, "another long password"); err != nil {
		t.Fatal(err)
	}
	reports, err := InspectBackups("another long password")
	if err != nil || len(reports) != 1 || reports[0].Health != FileOK {
		t.Errorf("after the change: %v, %v; want one backup that opens with the new password", reports, err)
	}
}

func TestRestoreBackupKeepsTheCurrentVault(t *testing.T) {
	setupBackups(t, 1, false)
	mustSave(t, "old", "X", "v")
	b := mustBackup(t)
	mustSave(t, "newer", "X", "v")

	if err := RestoreBackup(testPassword, b.Name); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if got := titles(t); len(got) != 1 || got[0] != "old" {
		t.Errorf("titles after restore = %v, want [old]", got)
	}
	reports, err := InspectBackups(testPassword)
	if err != nil || len(reports) != 2 {
		t.Fatalf("backups after restore = %d (%v), want the restored one and a copy of the replaced vault, though keep is 1", len(reports), err)
	}
	var sizes []int
	for _, r := range reports {
		sizes = append(sizes, r.Entries)
	}
	if !(sizes[0] == 2 && sizes[1] == 1) {
		t.Errorf("secrets per backup (newest first) = %v, want [2 1]", sizes)
	}
}

func TestRestoreBackupRefusals(t *testing.T) {
	setupBackups(t, 10, false)
	mustSave(t, "a", "X", "v")
	b := mustBackup(t)

	if err := RestoreBackup("wrong password here", b.Name); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("wrong password = %v, want ErrWrongPassword", err)
	}
	for _, name := range []string{"nope", "../" + b.Name, "vault-20200101T000000.000Z.json"} {
		if err := RestoreBackup(testPassword, name); !errors.Is(err, ErrBackupNotFound) {
			t.Errorf("RestoreBackup(%q) = %v, want ErrBackupNotFound", name, err)
		}
	}
}

func TestRestoreBackupReplacesDamagedVaultAndKeepsIt(t *testing.T) {
	setupBackups(t, 10, false)
	mustSave(t, "a", "X", "v")
	b := mustBackup(t)
	p, _ := VaultPath()
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreBackup(testPassword, b.Name); err != nil {
		t.Fatal(err)
	}
	if got := titles(t); len(got) != 1 {
		t.Errorf("titles = %v, want the restored secret", got)
	}
	corrupt, _ := localFile(corruptName)
	if raw, err := os.ReadFile(corrupt); err != nil || string(raw) != "{broken" {
		t.Errorf("vault.json.corrupt = %q, %v; want the damaged file", raw, err)
	}
}

func TestAutomaticBackupBeforeReplacingSecrets(t *testing.T) {
	for _, auto := range []bool{true, false} {
		setupBackups(t, 10, auto)
		mustSave(t, "a", "X", "v")
		v := "new"
		if err := RestoreSecrets([]Restore{{Meta: SecretMeta{Title: "fresh", Category: "X"}, Value: &v}}); err != nil {
			t.Fatal(err)
		}
		if n := len(listNames(t)); n != 0 {
			t.Errorf("auto=%v: adding only new secrets made %d backups", auto, n)
		}
		if err := RestoreSecrets([]Restore{{Meta: SecretMeta{Title: "a", Category: "Y"}, Value: &v}}); err != nil {
			t.Fatal(err)
		}
		want := 0
		if auto {
			want = 1
		}
		if n := len(listNames(t)); n != want {
			t.Errorf("auto=%v: replacing a secret left %d backups, want %d", auto, n, want)
		}
	}
}
