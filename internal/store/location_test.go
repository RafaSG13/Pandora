package store

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// isolateEnv points the config directory at a temp dir and resets the store
// settings this file changes, without creating a vault.
func isolateEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	t.Setenv("AppData", dir)
	FastKDFForTests()
	t.Cleanup(Lock)
	Lock()
}

// setupAt creates an unlocked vault at vault ("" = the default location).
func setupAt(t *testing.T, vault string) {
	t.Helper()
	isolateEnv(t)
	SetVaultPath(vault)
	t.Cleanup(func() { SetVaultPath("") })
	if err := Create(testPassword); err != nil {
		t.Fatal(err)
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	sort.Strings(names)
	return names
}

func TestCustomVaultPathKeepsSideFilesLocal(t *testing.T) {
	vault := filepath.Join(t.TempDir(), "sync", "vault.json") // parent does not exist yet
	setupAt(t, vault)
	SetAuditEnabled(true)
	t.Cleanup(func() { SetAuditEnabled(false) })

	mustSave(t, "a", "", "one")
	v2 := "two"
	if err := UpdateSecret("a", SecretMeta{Title: "a", Created: "2026-01-02"}, &v2); err != nil {
		t.Fatal(err)
	}
	if err := DeleteSecret("a"); err != nil {
		t.Fatal(err)
	}
	if err := RecordAudit("delete", "a"); err != nil {
		t.Fatal(err)
	}

	if got := dirNames(t, filepath.Dir(vault)); !reflect.DeepEqual(got, []string{"vault.json"}) {
		t.Errorf("vault folder holds %v, want only vault.json", got)
	}
	local, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, n := range dirNames(t, local) {
		have[n] = true
	}
	for _, want := range []string{"vault.json.bak", "vault.lock", "audit.log", "vault.written"} {
		if !have[want] {
			t.Errorf("local config folder lacks %s: %v", want, have)
		}
	}
	if have["vault.json"] {
		t.Error("a vault.json was written to the local config folder")
	}
}

func TestSymlinkAtDefaultPathSurvivesSaves(t *testing.T) {
	isolateEnv(t)
	SetVaultPath("")
	target := filepath.Join(t.TempDir(), "vault.json") // dangling until Create
	local, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(local, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(local, "vault.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create a symlink here: %v", err)
	}

	if err := Create(testPassword); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"a", "b", "c"} {
		mustSave(t, title, "", "v-"+title)
	}

	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("vault.json is no longer a symlink: %v", fi.Mode())
	}
	if got, _ := os.Readlink(link); got != target {
		t.Errorf("link points at %q, want %q", got, target)
	}
	if fi, err := os.Lstat(target); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("target is not a regular file: %v %v", fi, err)
	}
	Lock()
	if err := Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if got := titles(t); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("titles = %v", got)
	}
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := VaultPath(); err != nil || got != want {
		t.Errorf("VaultPath() = %q, %v; want %q", got, err, want)
	}
	if got := dirNames(t, filepath.Dir(target)); !reflect.DeepEqual(got, []string{"vault.json"}) {
		t.Errorf("target folder holds %v, want only vault.json", got)
	}
}
