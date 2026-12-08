package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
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
	SetProfile("")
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

func TestEditSecretChangesOnlyTheEditedFields(t *testing.T) {
	setup(t)
	if err := SaveSecret(SecretMeta{Title: "a", Category: "C", Created: "2026-01-02", Notes: "n", Tags: []string{"x"}}, "one"); err != nil {
		t.Fatal(err)
	}
	changed, err := EditSecret("a", nil, func(m *SecretMeta) { m.Expires = "2031-01-02" })
	if err != nil || !changed {
		t.Fatalf("EditSecret = %v, %v; want true, nil", changed, err)
	}
	items, _ := LoadMetadata()
	m := items[0]
	if m.Category != "C" || m.Notes != "n" || !reflect.DeepEqual(m.Tags, []string{"x"}) || m.Created != "2026-01-02" || m.Expires != "2031-01-02" {
		t.Errorf("meta = %+v; only Expires should have changed", m)
	}
	if want := time.Now().Format(DateLayout); m.Updated != want {
		t.Errorf("Updated = %q, want %q", m.Updated, want)
	}
	if v, _ := GetSecretValue("a"); v != "one" {
		t.Errorf("value = %q, want one", v)
	}
}

func TestEditSecretRenameKeepsIDAndHistory(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "old", "X", "v1")
	id := idOf(t, "old")
	v2 := "v2"
	if changed, err := EditSecret("old", &v2, func(m *SecretMeta) { m.Title = "new" }); err != nil || !changed {
		t.Fatalf("EditSecret = %v, %v", changed, err)
	}
	if got := idOf(t, "new"); got != id {
		t.Errorf("record ID changed: %q -> %q", id, got)
	}
	if v, err := GetVersion("new", 1); err != nil || v != "v1" {
		t.Errorf("GetVersion = %q, %v; want v1", v, err)
	}
	if _, err := GetSecretValue("old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("old title err = %v, want ErrNotFound", err)
	}
}

func TestEditSecretNoChangeWritesNothing(t *testing.T) {
	setup(t)
	mustSave(t, "a", "C", "one")
	before, err := os.ReadFile(vaultPath(t))
	if err != nil {
		t.Fatal(err)
	}
	same := "one"
	changed, err := EditSecret("a", &same, func(m *SecretMeta) { m.Category = "C" })
	if err != nil || changed {
		t.Fatalf("EditSecret = %v, %v; want false, nil", changed, err)
	}
	after, _ := os.ReadFile(vaultPath(t))
	if string(before) != string(after) {
		t.Error("vault.json changed although nothing did")
	}
}

func TestEditSecretErrors(t *testing.T) {
	setup(t)
	mustSave(t, "a", "C", "one")
	mustSave(t, "b", "C", "two")

	if _, err := EditSecret("missing", nil, func(m *SecretMeta) { m.Category = "Z" }); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing title err = %v, want ErrNotFound", err)
	}
	if _, err := EditSecret("a", nil, func(m *SecretMeta) { m.Title = "b" }); !errors.Is(err, ErrExists) {
		t.Errorf("rename onto a used title err = %v, want ErrExists", err)
	}
	if got := titles(t); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("titles = %v, want [a b]", got)
	}
	if v, _ := GetSecretValue("b"); v != "two" {
		t.Errorf("b = %q, want two", v)
	}
	if _, err := EditSecret("a", nil, func(m *SecretMeta) { m.Category = "bad\x1b[31m" }); !errors.Is(err, ErrInvalidText) {
		t.Errorf("control character err = %v, want ErrInvalidText", err)
	}
}

func vaultPath(t *testing.T) string {
	t.Helper()
	p, err := VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	return p
}
