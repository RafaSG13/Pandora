package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// profileSetup isolates a default vault holding "k"="default-value" and a
// profile "work" whose vault holds "k"="work-value". It returns the work vault
// file and the config folder.
func profileSetup(t *testing.T) (workFile, stateDir string) {
	t.Helper()
	isolate(t)
	mustSave(t, "k", "", "default-value")
	workFile = filepath.Join(t.TempDir(), "work.json")
	store.Lock()
	store.SetVaultPath(workFile)
	store.SetProfile("work")
	if err := store.Create(testMaster); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSecret(store.SecretMeta{Title: "k", Created: "2026-01-02"}, "work-value"); err != nil {
		t.Fatal(err)
	}
	store.Lock()
	store.SetVaultPath("")
	store.SetProfile("")
	data, _ := json.Marshal(map[string]any{"profiles": map[string]string{"work": workFile}})
	writeConfig(t, string(data))
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return workFile, filepath.Join(dir, "pandora")
}

func TestVaultFlagPicksTheProfileForOneRun(t *testing.T) {
	profileSetup(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--vault", "work", "get", "k"}, "work-value\n"},
		{[]string{"--vault=work", "get", "k"}, "work-value\n"},
		{[]string{"get", "k"}, "default-value\n"},
	} {
		code, out, stderr := harness{}.run(t, c.args...)
		if code != 0 || out != c.want {
			t.Errorf("%q: exit %d, out %q, stderr %q; want %q", c.args, code, out, stderr, c.want)
		}
	}
}

func TestVaultFlagBeatsTheEnvironmentAndAcceptsAFile(t *testing.T) {
	workFile, _ := profileSetup(t)
	env := map[string]string{"PANDORA_VAULT": filepath.Join(t.TempDir(), "elsewhere.json")}
	if code, out, _ := (harness{env: env}).run(t, "--vault", "work", "get", "k"); code != 0 || out != "work-value\n" {
		t.Errorf("--vault over PANDORA_VAULT: exit %d, out %q", code, out)
	}
	t.Chdir(filepath.Dir(workFile))
	if code, out, _ := (harness{}).run(t, "--vault", "./work.json", "get", "k"); code != 0 || out != "work-value\n" {
		t.Errorf("--vault ./work.json: exit %d, out %q", code, out)
	}
}

func TestVaultFlagErrorsAreUsageErrors(t *testing.T) {
	profileSetup(t)
	for _, args := range [][]string{
		{"--vault", "nope", "get", "k"},
		{"--vault"},
		{"--vault="},
	} {
		code, out, stderr := harness{}.run(t, args...)
		if code != 2 || out != "" {
			t.Errorf("%q: exit %d, out %q, stderr %q; want 2", args, code, out, stderr)
		}
	}
	if _, _, stderr := (harness{}).run(t, "--vault", "nope", "get", "k"); !strings.Contains(stderr, "work") {
		t.Errorf("stderr %q should list the known profiles", stderr)
	}
}

func TestProfilesKeepTheirOwnSideFiles(t *testing.T) {
	workFile, state := profileSetup(t)
	// Two writes in the default vault leave a vault.json.bak there.
	if code, _, stderr := (harness{stdin: "d2\n"}).run(t, "edit", "k", "--value-stdin"); code != 0 {
		t.Fatalf("default edit: %s", stderr)
	}
	defBak, err := os.ReadFile(filepath.Join(state, "vault.json.bak"))
	if err != nil {
		t.Fatalf("default vault has no backup: %v", err)
	}
	if code, _, stderr := (harness{stdin: "w2\n"}).run(t, "--vault", "work", "edit", "k", "--value-stdin"); code != 0 {
		t.Fatalf("work edit: %s", stderr)
	}
	if got, _ := os.ReadFile(filepath.Join(state, "vault.json.bak")); string(got) != string(defBak) {
		t.Error("a write in the work vault touched the default vault's backup")
	}
	for _, name := range []string{"vault.json.bak", "vault.lock"} {
		if _, err := os.Stat(filepath.Join(state, "profiles", "work", name)); err != nil {
			t.Errorf("profile side file %s missing: %v", name, err)
		}
	}
	if _, err := os.Stat(workFile); err != nil {
		t.Error(err)
	}
}

func TestProfileList(t *testing.T) {
	workFile, _ := profileSetup(t)
	code, out, stderr := harness{}.run(t, "--vault", "work", "profile", "list", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var rows []profileRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 || rows[0].Name != "work" || rows[0].Path != workFile || !rows[0].Active {
		t.Errorf("rows = %+v (%v), want work in use", rows, err)
	}
	_, out, _ = harness{}.run(t, "profile", "list", "--json")
	if err := json.Unmarshal([]byte(out), &rows); err != nil || rows[0].Active {
		t.Errorf("without --vault, work must not be in use: %s", out)
	}
	if code, _, _ := (harness{}).run(t, "profile", "bogus"); code != 2 {
		t.Errorf("profile bogus: exit %d, want 2", code)
	}
}
