package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func readVaultBytes(t *testing.T) []byte {
	t.Helper()
	p, _ := vaultPath()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readVaultFile(t *testing.T) vaultFile {
	t.Helper()
	var vf vaultFile
	if err := json.Unmarshal(readVaultBytes(t), &vf); err != nil {
		t.Fatal(err)
	}
	return vf
}

func writeVaultFile(t *testing.T, vf vaultFile) []byte {
	t.Helper()
	out, err := marshalVault(vf)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := vaultPath()
	if err := os.WriteFile(p, out, 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNothingSensitiveIsStoredInPlainText(t *testing.T) {
	setup(t)
	meta := SecretMeta{Title: "Pypi Key", Category: "Cat-Sensitive", Username: "user-sensitive", Created: "2026-01-02", Notes: "note-sensitive", Expires: "2031-05-06", Tags: []string{"tag-sensitive"}}
	if err := SaveSecret(meta, "value-sensitive"); err != nil {
		t.Fatal(err)
	}
	mustSave(t, "second", "Other", "v2") // creates vault.json.bak from the first write

	p, _ := vaultPath()
	bak, err := os.ReadFile(p + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	secrets := []string{"Pypi Key", "Cat-Sensitive", "user-sensitive", "note-sensitive", "2031-05-06", "tag-sensitive", "value-sensitive"}
	for name, data := range map[string][]byte{"vault.json": readVaultBytes(t), "vault.json.bak": bak} {
		for _, s := range secrets {
			if bytes.Contains(bytes.ToLower(data), []byte(strings.ToLower(s))) {
				t.Errorf("%s contains %q", name, s)
			}
		}
	}
	for id := range readVaultFile(t).Records {
		if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
			t.Errorf("record ID %q is not 32 random hex digits", id)
		}
	}
}

func TestWrongPasswordLeavesVaultUntouched(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	before := readVaultBytes(t)
	Lock()

	if err := Unlock("not the password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("err = %v, want ErrWrongPassword", err)
	}
	if IsUnlocked() {
		t.Error("vault unlocked by a wrong password")
	}
	if !bytes.Equal(before, readVaultBytes(t)) {
		t.Error("vault changed after a failed unlock")
	}
	if err := Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if v, _ := GetSecretValue("a"); v != "one" {
		t.Errorf("value = %q after unlock", v)
	}
}

func TestLockedStoreRefusesEverything(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	Lock()

	nv := "x"
	calls := map[string]error{
		"LoadMetadata":   func() error { _, err := LoadMetadata(); return err }(),
		"SaveSecret":     SaveSecret(SecretMeta{Title: "b"}, "v"),
		"GetSecretValue": func() error { _, err := GetSecretValue("a"); return err }(),
		"UpdateSecret":   UpdateSecret("a", SecretMeta{Title: "a"}, &nv),
		"DeleteSecret":   DeleteSecret("a"),
		"RestoreSecrets": RestoreSecrets([]Restore{{Meta: SecretMeta{Title: "c"}}}),
	}
	for name, err := range calls {
		if !errors.Is(err, ErrLocked) {
			t.Errorf("%s while locked: err = %v, want ErrLocked", name, err)
		}
	}
}

func TestChangePasswordKeepsValuesAndRejectsOldPassword(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	mustSave(t, "b", "X", "two")

	if err := ChangePassword("wrong wrong wrong", "another long password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong old password: err = %v", err)
	}
	if err := ChangePassword(testPassword, "short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("short new password: err = %v", err)
	}
	if err := ChangePassword(testPassword, "another long password"); err != nil {
		t.Fatal(err)
	}

	Lock()
	if err := Unlock(testPassword); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("old password still works: err = %v", err)
	}
	if err := Unlock("another long password"); err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]string{"a": "one", "b": "two"} {
		if v, err := GetSecretValue(title); err != nil || v != want {
			t.Errorf("%s = %q, %v; want %q", title, v, err, want)
		}
	}
	p, _ := vaultPath()
	bak, _ := os.ReadFile(p + ".bak")
	if !bytes.Equal(bak, readVaultBytes(t)) {
		t.Error("backup still holds the old key wrapping after a password change")
	}
}

// A synced folder or git diffs the file line by line: an edit must touch
// only the edited secret's line and the manifest's.
func TestEditingOneSecretRewritesOnlyItsRecord(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	mustSave(t, "b", "X", "two")
	mustSave(t, "c", "X", "three")
	before := strings.Split(string(readVaultBytes(t)), "\n")

	nv := "two, changed"
	if err := UpdateSecret("b", SecretMeta{Title: "b", Category: "X"}, &nv); err != nil {
		t.Fatal(err)
	}
	after := strings.Split(string(readVaultBytes(t)), "\n")
	if len(after) != len(before) {
		t.Fatalf("line count %d -> %d", len(before), len(after))
	}
	var changed []string
	for i := range after {
		if after[i] != before[i] {
			key, _, _ := strings.Cut(strings.TrimSpace(after[i]), ":")
			changed = append(changed, key)
		}
	}
	want := []string{`"` + idOf(t, "b") + `"`, `"manifest"`}
	slices.Sort(changed)
	slices.Sort(want)
	if !slices.Equal(changed, want) {
		t.Errorf("changed lines %q, want b's record and the manifest %q", changed, want)
	}
}

func TestRecordSizeDoesNotRevealTheExactValueLength(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "x")
	mustSave(t, "b", "X", strings.Repeat("y", 100))
	vf := readVaultFile(t)
	if la, lb := len(vf.Records[idOf(t, "a")]), len(vf.Records[idOf(t, "b")]); la != lb {
		t.Errorf("sealed sizes %d and %d differ for values of 1 and 100 bytes", la, lb)
	}
}

func TestTamperedRecordsAreRejectedAndNotOverwritten(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	mustSave(t, "b", "X", "two")
	older := readVaultFile(t).Records[idOf(t, "a")]
	nv := "one, changed"
	if err := UpdateSecret("a", SecretMeta{Title: "a", Category: "X"}, &nv); err != nil {
		t.Fatal(err)
	}
	good := readVaultFile(t)
	ida, idb := idOf(t, "a"), idOf(t, "b")

	for name, mutate := range map[string]func(*vaultFile){
		"flipped byte":  func(v *vaultFile) { v.Records[ida][40] ^= 1 },
		"swapped":       func(v *vaultFile) { v.Records[ida], v.Records[idb] = v.Records[idb], v.Records[ida] },
		"deleted":       func(v *vaultFile) { delete(v.Records, idb) },
		"older copy":    func(v *vaultFile) { v.Records[ida] = older },
		"duplicated":    func(v *vaultFile) { v.Records[strings.Repeat("0", 32)] = v.Records[ida] },
		"manifest byte": func(v *vaultFile) { v.Manifest[30] ^= 1 },
	} {
		vf := good
		vf.Records = map[string][]byte{}
		for id, blob := range good.Records {
			vf.Records[id] = bytes.Clone(blob)
		}
		vf.Manifest = bytes.Clone(good.Manifest)
		mutate(&vf)
		tampered := writeVaultFile(t, vf)

		if _, err := LoadMetadata(); !errors.Is(err, ErrVaultCorrupt) {
			t.Errorf("%s: LoadMetadata = %v, want ErrVaultCorrupt", name, err)
		}
		if err := SaveSecret(SecretMeta{Title: "c"}, "v"); err == nil {
			t.Errorf("%s: SaveSecret succeeded on a tampered vault", name)
		}
		if !bytes.Equal(readVaultBytes(t), tampered) {
			t.Errorf("%s: the tampered vault was overwritten", name)
		}
	}
}

func TestHostileKDFParametersAreRejected(t *testing.T) {
	setup(t)
	Lock()
	for name, mutate := range map[string]func(*vaultFile){
		"memory":  func(v *vaultFile) { v.KDF.MemoryKiB = 4194304 },
		"time":    func(v *vaultFile) { v.KDF.Time = 1000 },
		"threads": func(v *vaultFile) { v.KDF.Threads = 0 },
		"alg":     func(v *vaultFile) { v.KDF.Alg = "scrypt" },
		"version": func(v *vaultFile) { v.Version = 0 },
	} {
		vf := readVaultFile(t)
		mutate(&vf)
		writeVaultFile(t, vf)
		err := Unlock(testPassword)
		if err == nil || errors.Is(err, ErrWrongPassword) {
			t.Errorf("%s: err = %v, want a parameter error without running the KDF", name, err)
		}
		if IsUnlocked() {
			t.Errorf("%s: unlocked with hostile parameters", name)
		}
	}
}

func TestOldDataIsRefusedAndLeftAlone(t *testing.T) {
	setup(t)
	if err := CheckOldData(); err != nil {
		t.Fatalf("CheckOldData on a current vault = %v", err)
	}
	p, _ := vaultPath()
	v2 := []byte(`{"version":2,"kdf":{"alg":"argon2id","salt":"AAAAAAAAAAAAAAAAAAAAAA==","time":1,"memory_kib":8,"threads":1},"wrapped_key":"AA==","data":"AA=="}`)
	if err := os.WriteFile(p, v2, 0o600); err != nil {
		t.Fatal(err)
	}
	Lock()
	if err := CheckOldData(); !errors.Is(err, ErrOldVault) || !strings.Contains(err.Error(), "export --values") {
		t.Errorf("CheckOldData on a v2 vault = %v, want ErrOldVault with the steps", err)
	}
	if err := Unlock(testPassword); !errors.Is(err, ErrOldVault) {
		t.Errorf("Unlock on a v2 vault = %v, want ErrOldVault", err)
	}
	if rep, err := InspectVault(testPassword); err != nil || rep.Vault.Health != FileOld {
		t.Errorf("InspectVault = %+v, %v; want FileOld", rep.Vault, err)
	}
	if err := RestoreVaultBackup(testPassword); err == nil {
		t.Error("RestoreVaultBackup replaced a v2 vault")
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, v2) {
		t.Error("the v2 vault was modified")
	}

	// A pre-0.2 profile: metadata.json and no vault.
	for _, f := range []string{p, p + ".bak"} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	legacy := filepath.Join(filepath.Dir(p), "metadata.json")
	if err := os.WriteFile(legacy, []byte(`[{"title":"t"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckOldData(); !errors.Is(err, ErrOldVault) {
		t.Errorf("CheckOldData with metadata.json = %v, want ErrOldVault", err)
	}

	// A damaged vault is not old data: doctor handles it.
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckOldData(); err != nil {
		t.Errorf("CheckOldData on a damaged vault = %v, want nil", err)
	}
}

func TestControlCharactersAreRejected(t *testing.T) {
	setup(t)
	if err := ValidateText("a\x1b[2Jb"); !errors.Is(err, ErrInvalidText) {
		t.Errorf("ValidateText(ESC) = %v", err)
	}
	if err := ValidateText("naïve 日本 ✓"); err != nil {
		t.Errorf("ValidateText(printable unicode) = %v", err)
	}
	for _, m := range []SecretMeta{
		{Title: "a\x1b[2J"}, {Title: "ok", Category: "x\ny"}, {Title: "ok", Notes: "tab\there"},
	} {
		if err := SaveSecret(m, "v"); !errors.Is(err, ErrInvalidText) {
			t.Errorf("SaveSecret(%+v) = %v, want ErrInvalidText", m, err)
		}
	}
	mustSave(t, "fine", "X", "v")
	if err := UpdateSecret("fine", SecretMeta{Title: "fine", Notes: "bad\x07"}, nil); !errors.Is(err, ErrInvalidText) {
		t.Errorf("UpdateSecret = %v, want ErrInvalidText", err)
	}
	if err := RestoreSecrets([]Restore{{Meta: SecretMeta{Title: "r\x1b"}}}); !errors.Is(err, ErrInvalidText) {
		t.Errorf("RestoreSecrets = %v, want ErrInvalidText", err)
	}
	if got := titles(t); len(got) != 1 {
		t.Errorf("titles = %v, want only [fine]", got)
	}
}

func TestCreateRequiresLongPasswordAndNoExistingVault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir+"/.config")
	t.Setenv("AppData", dir)
	FastKDFForTests()
	t.Cleanup(Lock)
	Lock()

	if err := Create("too short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("9 chars: err = %v", err)
	}
	if Exists() {
		t.Fatal("vault written for a rejected password")
	}
	if err := Create("日本語日本語日本語日"); err != nil { // 10 runes, more than 10 bytes
		t.Fatalf("10 runes: %v", err)
	}
	if err := Create(testPassword); !errors.Is(err, ErrVaultExists) {
		t.Errorf("second Create: err = %v, want ErrVaultExists", err)
	}
}
