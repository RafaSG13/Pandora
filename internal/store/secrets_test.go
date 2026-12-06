package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

const testPassword = "correct horse battery"

// setup isolates the config directory and leaves a fresh, unlocked vault.
func setup(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	t.Setenv("AppData", dir)
	SetVaultPath("")
	FastKDFForTests()
	t.Cleanup(Lock)
	Lock()
	if err := Create(testPassword); err != nil {
		t.Fatal(err)
	}
}

func mustSave(t *testing.T, title, category, value string) {
	t.Helper()
	if err := SaveSecret(SecretMeta{Title: title, Category: category, Created: "2026-01-02"}, value); err != nil {
		t.Fatalf("SaveSecret(%q): %v", title, err)
	}
}

// idOf returns the record ID of the secret titled title.
func idOf(t *testing.T, title string) string {
	t.Helper()
	return recOf(t, title).ID
}

func titles(t *testing.T) []string {
	t.Helper()
	items, err := LoadMetadata()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(items))
	for i, m := range items {
		out[i] = m.Title
	}
	return out
}

func TestSaveRejectsDuplicateAndKeepsOriginalValue(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")

	err := SaveSecret(SecretMeta{Title: "a", Category: "Y"}, "two")
	if !errors.Is(err, ErrExists) {
		t.Fatalf("err = %v, want ErrExists", err)
	}
	if v, _ := GetSecretValue("a"); v != "one" {
		t.Errorf("value = %q, want original %q", v, "one")
	}
	if got := titles(t); len(got) != 1 {
		t.Errorf("titles = %v, want one entry", got)
	}
}

func TestDelete(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	mustSave(t, "b", "X", "two")

	if err := DeleteSecret("a"); err != nil {
		t.Fatal(err)
	}
	if got := titles(t); len(got) != 1 || got[0] != "b" {
		t.Errorf("titles = %v, want [b]", got)
	}
	if _, err := GetSecretValue("a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSecretValue after delete: err = %v, want ErrNotFound", err)
	}
	if err := DeleteSecret("a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete err = %v, want ErrNotFound", err)
	}
}

func TestUpdateCategoryOnlyKeepsValueAndCreated(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")

	if err := UpdateSecret("a", SecretMeta{Title: "a", Category: "Y", Created: "1999-01-01"}, nil); err != nil {
		t.Fatal(err)
	}
	items, _ := LoadMetadata()
	if items[0].Category != "Y" || items[0].Created != "2026-01-02" {
		t.Errorf("meta = %+v, want category Y and original created date", items[0])
	}
	if v, _ := GetSecretValue("a"); v != "one" {
		t.Errorf("value = %q, want one", v)
	}
}

func TestUpdateNewValue(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")

	nv := "two"
	if err := UpdateSecret("a", SecretMeta{Title: "a", Category: "X"}, &nv); err != nil {
		t.Fatal(err)
	}
	if v, _ := GetSecretValue("a"); v != "two" {
		t.Errorf("value = %q, want two", v)
	}
}

func TestUpdateRenameKeepsTheRecord(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	mustSave(t, "z", "X", "last")
	id := idOf(t, "a")

	if err := UpdateSecret("a", SecretMeta{Title: "b", Category: "X"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := titles(t); !reflect.DeepEqual(got, []string{"b", "z"}) {
		t.Errorf("titles = %v, want [b z]", got)
	}
	if v, _ := GetSecretValue("b"); v != "one" {
		t.Errorf("value under new name = %q, want one", v)
	}
	if _, err := GetSecretValue("a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("old name still resolves: err = %v", err)
	}
	if idOf(t, "b") != id {
		t.Error("rename changed the record ID")
	}
}

func TestUpdateErrors(t *testing.T) {
	setup(t)
	mustSave(t, "a", "X", "one")
	mustSave(t, "b", "X", "two")

	if err := UpdateSecret("a", SecretMeta{Title: "b"}, nil); !errors.Is(err, ErrExists) {
		t.Errorf("rename onto existing: err = %v, want ErrExists", err)
	}
	if v, _ := GetSecretValue("b"); v != "two" {
		t.Errorf("existing value clobbered: %q", v)
	}
	if err := UpdateSecret("nope", SecretMeta{Title: "nope"}, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: err = %v, want ErrNotFound", err)
	}
}

func TestSecretsAreListedByCreationDateThenInTheOrderAdded(t *testing.T) {
	setup(t)
	for _, m := range []SecretMeta{
		{Title: "late", Created: "2026-03-01"},
		{Title: "beta", Created: "2026-01-01"},
		{Title: "Alpha", Created: "2026-01-01"},
		{Title: "early", Created: "2025-12-31"},
	} {
		if err := SaveSecret(m, "v"); err != nil {
			t.Fatal(err)
		}
	}
	if got := titles(t); !reflect.DeepEqual(got, []string{"early", "beta", "Alpha", "late"}) {
		t.Errorf("titles = %v", got)
	}
}

func TestLoadCollapsesDuplicateTitles(t *testing.T) {
	setup(t)
	recs := []record{
		{ID: "1", SecretMeta: SecretMeta{Title: "a", Category: "X", Created: "1"}},
		{ID: "2", SecretMeta: SecretMeta{Title: "b", Category: "X", Created: "2"}},
		{ID: "3", SecretMeta: SecretMeta{Title: "a", Category: "Y", Created: "3"}},
	}
	if err := saveRecords(recs); err != nil {
		t.Fatal(err)
	}

	items, err := LoadMetadata()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Title != "a" || items[0].Category != "Y" || items[1].Title != "b" {
		t.Errorf("items = %+v, want [a(Y) b]", items)
	}
}

func TestCorruptVaultIsNotOverwritten(t *testing.T) {
	setup(t)
	file, _ := VaultPath()
	if err := os.WriteFile(file, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := SaveSecret(SecretMeta{Title: "a"}, "v"); err == nil {
		t.Fatal("SaveSecret succeeded on corrupt vault")
	}
	data, _ := os.ReadFile(file)
	if string(data) != "{not json" {
		t.Errorf("corrupt file was modified: %q", data)
	}
}

func TestVaultFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX file modes")
	}
	setup(t)
	mustSave(t, "a", "X", "one")
	file, _ := VaultPath()
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", st.Mode().Perm())
	}
}

// saveRecords seals recs into the vault file on disk, whatever it holds now.
func saveRecords(recs []record) error {
	vf, err := readVault()
	if err != nil {
		return err
	}
	return saveRecordsTo(vf, recs)
}
