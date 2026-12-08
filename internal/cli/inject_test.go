package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestInjectRendersExactValuesIncludingMultiLine(t *testing.T) {
	isolate(t)
	mustSave(t, "db", "", "p@ss\nline2")
	mustSave(t, "My Key", "", "pandora://db")
	tmpl := "a: pandora://db\nb: \"pandora://My%20Key\"\nplain: pandora:// x\n"
	code, out, stderr := harness{stdin: tmpl}.run(t, "inject")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if want := "a: p@ss\nline2\nb: \"pandora://db\"\nplain: pandora:// x\n"; out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestInjectUnknownTitleWritesNothing(t *testing.T) {
	isolate(t)
	mustSave(t, "db", "", "v")
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	os.WriteFile(in, []byte("pandora://db pandora://nope"), 0o600)
	code, _, stderr := harness{}.run(t, "inject", "-i", in, "-o", out)
	if code != 1 || !strings.Contains(stderr, "not found") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("output file was created")
	}
}

func TestInjectFileModeOverwriteAndTerminal(t *testing.T) {
	isolate(t)
	mustSave(t, "db", "", "v1")
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	os.WriteFile(in, []byte("x=pandora://db\n"), 0o600)
	if code, _, stderr := (harness{}).run(t, "inject", "-i", in, "-o", out); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if b, _ := os.ReadFile(out); string(b) != "x=v1\n" {
		t.Errorf("out = %q", b)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(out); st.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", st.Mode().Perm())
		}
	}
	if code, _, _ := (harness{}).run(t, "inject", "-i", in, "-o", out); code != 1 {
		t.Errorf("overwrite without --force: exit %d, want 1", code)
	}
	if code, _, _ := (harness{}).run(t, "inject", "-i", in, "-o", out, "--force"); code != 0 {
		t.Errorf("overwrite with --force: exit %d, want 0", code)
	}
	if code, stdout, _ := (harness{outTTY: true}).run(t, "inject", "-i", in); code != 2 || stdout != "" {
		t.Errorf("terminal: exit %d, stdout %q; want 2 and nothing", code, stdout)
	}
}

func TestInjectValuesAreNotExpandedTwice(t *testing.T) {
	isolate(t)
	mustSave(t, "a", "", "pandora://b")
	mustSave(t, "b", "", "SECOND")
	code, out, stderr := harness{stdin: "pandora://a"}.run(t, "inject")
	if code != 0 || out != "pandora://b" {
		t.Errorf("exit %d, out %q, stderr %q", code, out, stderr)
	}
}

func TestInjectBadEscapeIsAUsageError(t *testing.T) {
	isolate(t)
	if code, _, _ := (harness{stdin: "x pandora://100%"}).run(t, "inject"); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestInjectAuditsOncePerSecret(t *testing.T) {
	isolate(t)
	writeConfig(t, `{"audit_log":true}`)
	mustSave(t, "a", "", "1")
	mustSave(t, "b", "", "2")
	if code, _, stderr := (harness{stdin: "pandora://a pandora://b pandora://a"}).run(t, "inject"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got := logEntries(t); !reflect.DeepEqual(got, []string{"inject:a", "inject:b"}) {
		t.Errorf("log = %v", got)
	}
}

func TestRunEnvFileResolvesReferences(t *testing.T) {
	skipWithoutSh(t)
	isolate(t)
	mustSave(t, "tok", "", "line1\nline2")
	mustSave(t, "other", "", "o")
	f := filepath.Join(t.TempDir(), "env")
	os.WriteFile(f, []byte("A=pandora://tok\nB=\"x-pandora://other\"\nC=literal\n"), 0o600)
	code, out, stderr := harness{}.run(t, "run", "--env-file", f, "-s", "other=D", "--", "sh", "-c", `printf '%s|%s|%s|%s' "$A" "$B" "$C" "$D"`)
	if code != 0 || out != "line1\nline2|x-o|literal|o" {
		t.Errorf("exit %d, out %q, stderr %q", code, out, stderr)
	}
}

func TestRunEnvFileErrors(t *testing.T) {
	isolate(t)
	mustSave(t, "tok", "", "v")
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good"), filepath.Join(dir, "bad")
	os.WriteFile(good, []byte("A=pandora://tok\n"), 0o600)
	os.WriteFile(bad, []byte("A=pandora://missing\n"), 0o600)
	cases := []struct {
		args []string
		code int
	}{
		{[]string{"run", "--env-file", bad, "--", "true"}, 1},
		{[]string{"run", "--env-file", good, "-s", "tok=A", "--", "true"}, 2},
		{[]string{"run", "--env-file", good, "--env-file", good, "--", "true"}, 2},
		{[]string{"run", "--env-file", filepath.Join(dir, "none"), "--", "true"}, 1},
		{[]string{"run", "--", "true"}, 2},
	}
	for _, c := range cases {
		if code, _, _ := (harness{}).run(t, c.args...); code != c.code {
			t.Errorf("%q: exit %d, want %d", c.args, code, c.code)
		}
	}
}
