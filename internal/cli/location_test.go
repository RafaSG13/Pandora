package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestVaultPathSettingMovesOnlyTheVault(t *testing.T) {
	isolate(t)
	vault := filepath.Join(t.TempDir(), "sync", "vault.json")
	env := map[string]string{"PANDORA_VAULT": vault}

	if code, _, stderr := (harness{env: env, tty: true, noMaster: true, hidden: []string{testMaster, testMaster}}).run(t, "list"); code != 0 {
		t.Fatalf("first list: exit %d, %s", code, stderr)
	}
	if _, err := os.Stat(vault); err != nil {
		t.Fatalf("no vault created at the configured path: %v", err)
	}
	if code, _, stderr := (harness{env: env, stdin: "s3cret"}).run(t, "add", "Token"); code != 0 {
		t.Fatalf("add: exit %d, %s", code, stderr)
	}
	if _, stdout, _ := (harness{env: env}).run(t, "list"); !strings.Contains(stdout, "Token") {
		t.Errorf("configured vault does not list Token:\n%s", stdout)
	}
	if _, stdout, _ := (harness{}).run(t, "list"); strings.Contains(stdout, "Token") {
		t.Errorf("default vault lists Token, so the secret was not written to the configured file:\n%s", stdout)
	}

	entries, err := os.ReadDir(filepath.Dir(vault))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !reflect.DeepEqual(names, []string{"vault.json"}) {
		t.Errorf("vault folder holds %v, want only vault.json", names)
	}

	resolved, err := filepath.EvalSymlinks(vault)
	if err != nil {
		t.Fatal(err)
	}
	if _, stdout, stderr := (harness{env: env}).run(t, "doctor"); !strings.Contains(stdout, "Vault file: "+resolved) {
		t.Errorf("doctor does not name the vault file:\n%s\n%s", stdout, stderr)
	}
}

func TestConfigGetVaultPathRoundTrips(t *testing.T) {
	isolate(t)
	abs := filepath.Join(t.TempDir(), "vault.json")
	quoted, err := json.Marshal(abs)
	if err != nil {
		t.Fatal(err)
	}
	writeConfig(t, `{"vault_path": `+string(quoted)+`}`)
	code, stdout, stderr := (harness{noMaster: true}).run(t, "config", "get", "vault_path")
	if code != 0 || stdout != abs+"\n" {
		t.Errorf("config get vault_path = %d %q %q, want %q", code, stdout, stderr, abs)
	}
}
