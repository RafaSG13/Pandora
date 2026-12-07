package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

func backupNames(t *testing.T) []string {
	t.Helper()
	list, err := store.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range list {
		out = append(out, b.Name)
	}
	return out
}

func TestBackupCommandWritesATimestampedCopyAndKeepsTheConfiguredNumber(t *testing.T) {
	isolate(t)
	writeConfig(t, `{"backups_keep":2}`)
	mustSave(t, "a", "c", "v")
	for _, title := range []string{"b", "c", "d"} {
		if code, _, stderr := (harness{}).run(t, "backup"); code != 0 {
			t.Fatalf("backup: exit %d, %s", code, stderr)
		}
		mustSave(t, title, "c", "v")
	}
	if got := backupNames(t); len(got) != 2 {
		t.Errorf("backups = %v, want the newest 2 (backups_keep)", got)
	}
}

func TestBackupToFolderPrintsWhereAndNeverRotates(t *testing.T) {
	isolate(t)
	mustSave(t, "a", "c", "v")
	dir := filepath.Join(t.TempDir(), "out")
	code, stdout, stderr := harness{}.run(t, "backup", "-o", dir)
	if code != 0 || !strings.Contains(stdout, dir) {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("%d files in %s (%v), want 1", len(entries), dir, err)
	}
	if n := len(backupNames(t)); n != 0 {
		t.Errorf("-o also wrote %d backups to the default folder", n)
	}
}

func TestDoctorListsBackupsAndRestoresTheChosenOne(t *testing.T) {
	isolate(t)
	mustSave(t, "old", "c", "v-old")
	if code, _, stderr := (harness{}).run(t, "backup"); code != 0 {
		t.Fatalf("backup: exit %d, %s", code, stderr)
	}
	name := backupNames(t)[0]
	mustSave(t, "new", "c", "v-new")

	code, stdout, stderr := harness{}.run(t, "doctor")
	if code != 0 || !strings.Contains(stdout, "Backups (1, newest first):") || !strings.Contains(stdout, name+": OK (1 secrets") {
		t.Fatalf("doctor: exit %d\n%s%s", code, stdout, stderr)
	}

	code, stdout, stderr = harness{}.run(t, "doctor", "--fix", "--from", name, "-y")
	if code != 0 || !strings.Contains(stdout, "Restored vault.json from "+name) {
		t.Fatalf("doctor --fix --from: exit %d\n%s%s", code, stdout, stderr)
	}
	if _, err := store.GetSecretValue("new"); err == nil {
		t.Error("the secret added after the backup is still there")
	}
	if got := backupNames(t); len(got) != 2 {
		t.Errorf("backups = %v, want the restored one and a copy of the replaced vault", got)
	}
}

func TestDoctorFromNeedsFixAndAKnownBackup(t *testing.T) {
	isolate(t)
	mustSave(t, "a", "c", "v")
	if code, _, _ := (harness{}).run(t, "doctor", "--from", "x"); code != 2 {
		t.Errorf("--from without --fix: exit %d, want 2", code)
	}
	if code, _, stderr := (harness{}).run(t, "doctor", "--fix", "--from", "vault-20200101T000000.000Z.json", "-y"); code != 1 || !strings.Contains(stderr, "backup not found") {
		t.Errorf("unknown backup: exit %d, %q; want 1 and 'backup not found'", code, stderr)
	}
}

func TestDoctorSuggestsATimestampedBackupWhenTheBakIsUnusable(t *testing.T) {
	isolate(t)
	mustSave(t, "a", "c", "v")
	if code, _, stderr := (harness{}).run(t, "backup"); code != 0 {
		t.Fatalf("backup: exit %d, %s", code, stderr)
	}
	name := backupNames(t)[0]
	vault, backup := vaultFiles(t)
	for _, p := range []string{vault, backup} {
		if err := os.WriteFile(p, []byte("garbage"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code, _, stderr := harness{}.run(t, "doctor")
	if code != 1 || !strings.Contains(stderr, "doctor --fix --from "+name) {
		t.Errorf("doctor: exit %d, %q; want a hint to restore %s", code, stderr, name)
	}
}
