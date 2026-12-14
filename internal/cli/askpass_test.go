package cli

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

const sudoPrompt = "[sudo] password for rafa: "

func tagsOf(t *testing.T, title string) []string {
	t.Helper()
	metas, err := store.LoadMetadata()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range metas {
		if m.Title == title {
			return m.Tags
		}
	}
	t.Fatalf("secret %q not found", title)
	return nil
}

func TestAskpassPicksRemembersAndReusesTheChoice(t *testing.T) {
	isolate(t)
	mustSave(t, "sudo-laptop", "", "pw1")
	mustSave(t, "github", "", "ghp")

	code, stdout, stderr := harness{tty: true, ttyInput: "1\ny\n"}.run(t, "askpass", "--", sudoPrompt)
	if code != 0 || stdout != "pw1\n" {
		t.Fatalf("first run = %d %q (%s), want pw1", code, stdout, stderr)
	}
	if !slices.Contains(tagsOf(t, "sudo-laptop"), askpassTag(sudoPrompt)) {
		t.Fatalf("choice not remembered: tags %v", tagsOf(t, "sudo-laptop"))
	}
	if slices.Contains(tagsOf(t, "github"), askpassTag(sudoPrompt)) {
		t.Error("the other secret was tagged")
	}
	// An empty terminal would cancel the picker, so success proves the remembered path.
	code, stdout, stderr = harness{tty: true}.run(t, "askpass", "--", sudoPrompt)
	if code != 0 || stdout != "pw1\n" {
		t.Fatalf("second run = %d %q (%s), want pw1", code, stdout, stderr)
	}
	if !strings.Contains(stderr, `Filling with "sudo-laptop"`) {
		t.Errorf("terminal output lacks the filling note: %q", stderr)
	}
}

func TestAskpassCancelPrintsNothingAndRemembersNothing(t *testing.T) {
	isolate(t)
	mustSave(t, "sudo-laptop", "", "pw1")
	code, stdout, _ := harness{tty: true, ttyInput: "\n"}.run(t, "askpass", "--", sudoPrompt)
	if code != 1 || stdout != "" {
		t.Fatalf("cancel = %d %q, want exit 1 and no stdout", code, stdout)
	}
	if len(tagsOf(t, "sudo-laptop")) != 0 {
		t.Errorf("tags added on cancel: %v", tagsOf(t, "sudo-laptop"))
	}
}

func TestAskpassFilterThenNumberWithoutRemembering(t *testing.T) {
	isolate(t)
	mustSave(t, "sudo-laptop", "", "pw1")
	mustSave(t, "github", "", "ghp")
	code, stdout, stderr := harness{tty: true, ttyInput: "git\n1\n\n"}.run(t, "askpass", "--", "Password: ")
	if code != 0 || stdout != "ghp\n" {
		t.Fatalf("= %d %q (%s), want ghp", code, stdout, stderr)
	}
	if len(tagsOf(t, "github")) != 0 {
		t.Errorf("remembered although the answer was empty: %v", tagsOf(t, "github"))
	}
}

func TestAskpassAnswersUsernamePromptsWithTheUsername(t *testing.T) {
	isolate(t)
	prompt := "Username for 'https://github.com': "
	if err := store.SaveSecret(store.SecretMeta{Title: "gh", Username: "rafa", Tags: []string{askpassTag(prompt)}}, "ghp"); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := harness{tty: true}.run(t, "askpass", "--", prompt)
	if code != 0 || stdout != "rafa\n" {
		t.Fatalf("= %d %q (%s), want the username", code, stdout, stderr)
	}
}

func TestAskpassRefusesMultiLineValues(t *testing.T) {
	isolate(t)
	if err := store.SaveSecret(store.SecretMeta{Title: "key", Tags: []string{askpassTag(sudoPrompt)}}, "line1\nline2"); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := harness{tty: true}.run(t, "askpass", "--", sudoPrompt)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "multi-line") {
		t.Fatalf("= %d %q (%s), want exit 1, no stdout and a multi-line error", code, stdout, stderr)
	}
}

func TestAskpassNeedsATerminal(t *testing.T) {
	isolate(t)
	mustSave(t, "sudo-laptop", "", "pw1")
	code, stdout, stderr := harness{}.run(t, "askpass", "--", sudoPrompt)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "terminal") {
		t.Fatalf("= %d %q (%s), want exit 1 and a terminal error", code, stdout, stderr)
	}
}

func TestAskpassSSHConfirmMode(t *testing.T) {
	isolate(t)
	env := map[string]string{"SSH_ASKPASS_PROMPT": "confirm"}
	// noMaster: a vault unlock would hit the harness's "unexpected hidden prompt" failure.
	code, stdout, stderr := harness{tty: true, ttyInput: "y\n", env: env, noMaster: true}.run(t, "askpass", "--", "Allow use of key?")
	if code != 0 || stdout != "" {
		t.Errorf("yes = %d %q (%s), want exit 0 and no stdout", code, stdout, stderr)
	}
	code, stdout, _ = harness{tty: true, ttyInput: "n\n", env: env, noMaster: true}.run(t, "askpass", "--", "Allow use of key?")
	if code != 1 || stdout != "" {
		t.Errorf("no = %d %q, want exit 1 and no stdout", code, stdout)
	}
}

func TestAskpassHostKeyQuestionIsRelayedWithoutUnlocking(t *testing.T) {
	isolate(t)
	prompt := "Are you sure you want to continue connecting (yes/no/[fingerprint])? "
	code, stdout, stderr := harness{tty: true, ttyInput: "yes\n", noMaster: true}.run(t, "askpass", "--", prompt)
	if code != 0 || stdout != "yes\n" {
		t.Fatalf("= %d %q (%s), want yes", code, stdout, stderr)
	}
}

func TestIsAskpassProgram(t *testing.T) {
	cases := []struct {
		argv0 string
		want  bool
	}{
		{"/usr/local/bin/pandora-askpass", true},
		{"pandora-askpass", true},
		{"/usr/local/bin/pandora", false},
		{"pandora-askpass-old", false},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, struct {
			argv0 string
			want  bool
		}{`C:\bin\PANDORA-ASKPASS.EXE`, true})
	}
	for _, c := range cases {
		if got := IsAskpassProgram(c.argv0); got != c.want {
			t.Errorf("IsAskpassProgram(%q) = %v, want %v", c.argv0, got, c.want)
		}
	}
}

func TestAskpassTagFitsTheTagRules(t *testing.T) {
	tags, err := store.NormalizeTags([]string{askpassTag(sudoPrompt)})
	if err != nil || tags[0] != askpassTag(sudoPrompt) {
		t.Fatalf("tag %q does not survive NormalizeTags: %v %v", askpassTag(sudoPrompt), tags, err)
	}
}

func TestPromptWords(t *testing.T) {
	got := promptWords("Password for 'https://rafa@github.com': ")
	want := []string{"rafa", "github.com", "github"}
	if !slices.Equal(got, want) {
		t.Errorf("promptWords = %q, want %q", got, want)
	}
}
