package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// onMachine makes the following runs use home as the user's home: its own
// config directory, backup, merge base and own-write list.
func onMachine(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AppData", home)
	store.Lock()
}

// syncedBase returns the merge base of the current machine.
func syncedBase(t *testing.T) []byte {
	t.Helper()
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pandora", "vault.synced.json"))
	if err != nil {
		t.Fatalf("no merge base: %v", err)
	}
	return raw
}

func readBytes(t *testing.T, p string) []byte {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func putBytes(t *testing.T, p string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func updateValue(t *testing.T, title, value string) {
	t.Helper()
	items, err := store.LoadMetadata()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range items {
		if m.Title == title {
			if err := store.UpdateSecret(title, m, &value); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no secret %q", title)
}

func mustRun(t *testing.T, h harness, args ...string) (stdout, stderr string) {
	t.Helper()
	code, stdout, stderr := h.run(t, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	return stdout, stderr
}

func TestTwoMachinesConvergeThroughASyncedFolder(t *testing.T) {
	isolate(t)
	shared := t.TempDir()
	vault := filepath.Join(shared, "vault.json")
	env := map[string]string{"PANDORA_VAULT": vault}
	homeA, homeB := t.TempDir(), t.TempDir()

	onMachine(t, homeA)
	mustRun(t, harness{env: env, tty: true, noMaster: true, hidden: []string{testMaster, testMaster}}, "list")
	mustRun(t, harness{env: env, stdin: "ghp-one"}, "add", "github-token")
	mustRun(t, harness{env: env, stdin: "aws-one"}, "add", "aws-key")

	onMachine(t, homeB)
	mustRun(t, harness{env: env}, "list") // B's first look: the merge base
	v1 := readBytes(t, vault)

	onMachine(t, homeA)
	mustRun(t, harness{env: env}, "list")
	updateValue(t, "github-token", "ghp-two")
	copyPath := filepath.Join(shared, "vault.sync-conflict-20261203-101010-ABCDEFG.json")
	if err := os.Rename(vault, copyPath); err != nil {
		t.Fatal(err)
	}
	theirs := readBytes(t, copyPath)
	putBytes(t, vault, v1) // the sync tool kept B's file

	onMachine(t, homeB)
	mustRun(t, harness{env: env}, "list")
	updateValue(t, "aws-key", "aws-two")

	onMachine(t, homeA)
	if _, stderr := mustRun(t, harness{env: env}, "list"); !strings.Contains(stderr, "conflict cop") {
		t.Errorf("no conflict copy warning:\n%s", stderr)
	}

	onMachine(t, homeB)
	stdout, _ := mustRun(t, harness{env: env}, "merge")
	if !strings.Contains(stdout, "Merged 1 file") {
		t.Errorf("merge output:\n%s", stdout)
	}
	if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
		t.Errorf("conflict copy still there: %v", err)
	}
	for title, want := range map[string]string{"github-token": "ghp-two", "aws-key": "aws-two"} {
		if got, _ := mustRun(t, harness{env: env}, "get", title); strings.TrimSpace(got) != want {
			t.Errorf("%s = %q, want %q", title, got, want)
		}
	}
	if !bytes.Equal(syncedBase(t), theirs) {
		t.Error("B's merge base is not the merged-in conflict copy")
	}

	onMachine(t, homeA)
	if _, stderr := mustRun(t, harness{env: env}, "list"); strings.Contains(stderr, "conflict") {
		t.Errorf("warning after the merge:\n%s", stderr)
	}
	if !bytes.Equal(syncedBase(t), readBytes(t, vault)) {
		t.Error("A's merge base is not the merged vault")
	}

	entries, err := os.ReadDir(shared)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		raw := readBytes(t, filepath.Join(shared, e.Name()))
		for _, plain := range []string{"github-token", "aws-key", "ghp-", "aws-one", "aws-two"} {
			if bytes.Contains(raw, []byte(plain)) {
				t.Errorf("%s contains %q in plain text", e.Name(), plain)
			}
		}
	}
}

func TestMergeErrorsChangeNothing(t *testing.T) {
	isolate(t)
	mustSave(t, "a", "", "one")
	vault, err := store.VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	before := readBytes(t, vault)
	other := filepath.Join(t.TempDir(), "other.json")
	putBytes(t, other, before)

	if code, _, _ := (harness{env: map[string]string{masterEnv: "wrong password!"}}).run(t, "merge", other); code != 1 {
		t.Errorf("wrong password: exit %d, want 1", code)
	}
	if !bytes.Equal(readBytes(t, vault), before) {
		t.Error("a wrong password changed the vault")
	}

	if _, err := store.RotateKey(testMaster, testMaster); err != nil {
		t.Fatal(err)
	}
	putBytes(t, other, readBytes(t, vault))
	putBytes(t, vault, before)
	code, _, stderr := harness{}.run(t, "merge", other)
	if code != 1 || !strings.Contains(stderr, "different data keys") {
		t.Errorf("rotated other: exit %d, %s", code, stderr)
	}
	if !bytes.Equal(readBytes(t, vault), before) {
		t.Error("a refused merge changed the vault")
	}
}

func TestMergeUsageAndNothingToMerge(t *testing.T) {
	isolate(t)
	if code, _, _ := (harness{}).run(t, "merge", "--into", "x"); code != 2 {
		t.Errorf("--into without OTHER: exit %d, want 2", code)
	}
	code, stdout, _ := harness{}.run(t, "merge")
	if code != 0 || !strings.Contains(stdout, "No sync conflict copies") {
		t.Errorf("merge without copies: exit %d, %q", code, stdout)
	}
}

func git(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestMergeWorksAsGitMergeDriver(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	isolate(t)
	mustSave(t, "one", "", "1")
	mustSave(t, "two", "", "2")
	vault, err := store.VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	base := readBytes(t, vault)
	updateValue(t, "one", "1-a")
	sideA := readBytes(t, vault)
	putBytes(t, vault, base)
	updateValue(t, "two", "2-b")
	sideB := readBytes(t, vault)
	putBytes(t, vault, base)

	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	root := t.TempDir()
	repoA, repoB := filepath.Join(root, "a"), filepath.Join(root, "b")
	if err := os.Mkdir(repoA, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, repoA, env, "init", "-q")
	putBytes(t, filepath.Join(repoA, ".gitattributes"), []byte("vault.json merge=pandora\n"))
	putBytes(t, filepath.Join(repoA, "vault.json"), base)
	git(t, repoA, env, "add", ".")
	git(t, repoA, env, "commit", "-q", "-m", "base")
	git(t, root, env, "clone", "-q", repoA, repoB)

	putBytes(t, filepath.Join(repoA, "vault.json"), sideA)
	git(t, repoA, env, "commit", "-q", "-am", "a")
	putBytes(t, filepath.Join(repoB, "vault.json"), sideB)
	git(t, repoB, env, "commit", "-q", "-am", "b")
	git(t, repoB, env, "config", "merge.pandora.driver", "'"+filepath.ToSlash(exe)+"' merge --base %O --into %A %B")
	git(t, repoB, append(env, "PANDORA_TEST_RUN_CLI=1", masterEnv+"="+testMaster), "pull", "-q", "--no-rebase", "--no-edit")

	putBytes(t, vault, readBytes(t, filepath.Join(repoB, "vault.json")))
	store.Lock()
	if err := store.Unlock(testMaster); err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]string{"one": "1-a", "two": "2-b"} {
		if got, err := store.GetSecretValue(title); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", title, got, err, want)
		}
	}
}
