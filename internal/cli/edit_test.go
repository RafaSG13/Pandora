package cli

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// seedEditable stores "a" with every optional field set.
func seedEditable(t *testing.T) {
	t.Helper()
	isolate(t)
	meta := store.SecretMeta{Title: "a", Category: "Old", Username: "bob", Created: "2026-01-02", Expires: "2031-03-04", Notes: "keep me", Tags: []string{"x"}}
	if err := store.SaveSecret(meta, "v1"); err != nil {
		t.Fatal(err)
	}
}

func metaOf(t *testing.T, title string) store.SecretMeta {
	t.Helper()
	items, err := store.LoadMetadata()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range items {
		if m.Title == title {
			return m
		}
	}
	t.Fatalf("no secret %q", title)
	return store.SecretMeta{}
}

func TestEditChangesOnlyTheGivenFlags(t *testing.T) {
	seedEditable(t)
	code, _, stderr := harness{}.run(t, "edit", "a", "-c", "New", "--notes", "")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	m := metaOf(t, "a")
	if m.Category != "New" || m.Notes != "" || m.Username != "bob" || m.Expires != "2031-03-04" || !reflect.DeepEqual(m.Tags, []string{"x"}) || m.Created != "2026-01-02" {
		t.Errorf("meta = %+v", m)
	}
	if v, _ := store.GetSecretValue("a"); v != "v1" {
		t.Errorf("value = %q, want v1", v)
	}
}

func TestEditCanClearEveryOptionalField(t *testing.T) {
	seedEditable(t)
	if code, _, stderr := (harness{}).run(t, "edit", "a", "-u", "", "--tag", "", "--expires", ""); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	m := metaOf(t, "a")
	if m.Username != "" || len(m.Tags) != 0 || m.Expires != "" {
		t.Errorf("meta = %+v, want username, tags and expiry cleared", m)
	}
}

func TestEditRenameKeepsHistory(t *testing.T) {
	seedEditable(t)
	store.SetHistoryDepth(3)
	if code, _, stderr := (harness{stdin: "v2\n"}).run(t, "edit", "a", "--value-stdin"); code != 0 {
		t.Fatalf("value change: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := (harness{}).run(t, "edit", "a", "--title", "b"); code != 0 {
		t.Fatalf("rename: exit %d, stderr %q", code, stderr)
	}
	_, stdout, _ := harness{}.run(t, "list", "--json")
	if !strings.Contains(stdout, `"title": "b"`) || strings.Contains(stdout, `"title": "a"`) {
		t.Errorf("list --json = %s", stdout)
	}
	_, stdout, _ = harness{}.run(t, "history", "b", "--json")
	var versions []json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &versions); err != nil || len(versions) != 1 {
		t.Errorf("history b --json = %s (%v), want one entry", stdout, err)
	}
}

func TestEditValueStdinReplacesTheValueWithoutPrintingIt(t *testing.T) {
	seedEditable(t)
	code, stdout, stderr := harness{stdin: "v2secret\n"}.run(t, "edit", "a", "--value-stdin")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if strings.Contains(stdout+stderr, "v2secret") {
		t.Errorf("value printed: %q %q", stdout, stderr)
	}
	_, stdout, _ = harness{}.run(t, "get", "a")
	if stdout != "v2secret\n" {
		t.Errorf("get a = %q, want the new value", stdout)
	}
}

func TestEditEmptyValueIsRefused(t *testing.T) {
	seedEditable(t)
	if code, _, _ := (harness{}).run(t, "edit", "a", "--value-stdin"); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if v, _ := store.GetSecretValue("a"); v != "v1" {
		t.Errorf("value = %q, want v1", v)
	}
}

func TestEditValueStdinOnMissingSecretDoesNotPrompt(t *testing.T) {
	seedEditable(t)
	h := harness{tty: true, hidden: []string{}}
	code, _, stderr := h.run(t, "edit", "missing", "--value-stdin")
	if code != 1 || !strings.Contains(stderr, "not found") {
		t.Errorf("exit %d, stderr %q; want 1 and not found", code, stderr)
	}
}

func TestEditUsageErrorsWriteNothing(t *testing.T) {
	seedEditable(t)
	before, err := os.ReadFile(vaultFilePath(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"edit", "a"},
		{"edit", "a", "--title", ""},
		{"edit", "a", "--expires", "2031-13-40"},
		{"edit", "a", "--tag", "two words"},
		{"edit"},
		{"edit", "a", "-c", "bad\x1b[31m"},
	} {
		if code, _, _ := (harness{}).run(t, args...); code != 2 {
			t.Errorf("%q: exit %d, want 2", args, code)
		}
	}
	after, _ := os.ReadFile(vaultFilePath(t))
	if string(before) != string(after) {
		t.Error("vault.json changed after usage errors")
	}
}

func TestEditMissingAndTakenTitles(t *testing.T) {
	seedEditable(t)
	mustSave(t, "b", "C", "other")
	code, _, stderr := harness{}.run(t, "edit", "missing", "-c", "X")
	if code != 1 || !strings.Contains(stderr, "not found") {
		t.Errorf("missing: exit %d, stderr %q", code, stderr)
	}
	code, _, stderr = harness{}.run(t, "edit", "a", "--title", "b")
	if code != 1 || !strings.Contains(stderr, "already exists") {
		t.Errorf("taken: exit %d, stderr %q", code, stderr)
	}
}

func TestTagAddAndRemove(t *testing.T) {
	seedEditable(t)
	if code, _, stderr := (harness{}).run(t, "tag", "add", "a", "prod,db"); code != 0 {
		t.Fatalf("add: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := (harness{}).run(t, "tag", "rm", "a", "prod", "x"); code != 0 {
		t.Fatalf("rm: exit %d, stderr %q", code, stderr)
	}
	if got := metaOf(t, "a").Tags; !reflect.DeepEqual(got, []string{"db"}) {
		t.Errorf("tags = %v, want [db]", got)
	}
	before, _ := os.ReadFile(vaultFilePath(t))
	code, _, stderr := harness{}.run(t, "tag", "rm", "a", "nope")
	if code != 0 || !strings.Contains(stderr, "No change") {
		t.Errorf("no-op: exit %d, stderr %q", code, stderr)
	}
	after, _ := os.ReadFile(vaultFilePath(t))
	if string(before) != string(after) {
		t.Error("vault.json changed on a no-op tag rm")
	}
}

func TestTagUsageErrors(t *testing.T) {
	seedEditable(t)
	for _, args := range [][]string{
		{"tag", "bogus", "a", "x"},
		{"tag", "add", "a"},
		{"tag", "add", "a", "bad tag"},
	} {
		if code, _, _ := (harness{}).run(t, args...); code != 2 {
			t.Errorf("%q: exit %d, want 2", args, code)
		}
	}
	if code, _, _ := (harness{}).run(t, "tag", "add", "missing", "x"); code != 1 {
		t.Errorf("missing secret: exit %d, want 1", code)
	}
}

func TestEditAndTagAuditOnlyRealChanges(t *testing.T) {
	seedEditable(t)
	writeConfig(t, `{"audit_log":true}`)
	if code, _, stderr := (harness{}).run(t, "edit", "a", "--title", "b", "-c", "X"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if got := logEntries(t); !reflect.DeepEqual(got, []string{"edit:b"}) {
		t.Fatalf("log = %v, want [edit:b]", got)
	}
	if code, _, _ := (harness{}).run(t, "tag", "rm", "b", "nope"); code != 0 {
		t.Fatal("no-op tag rm failed")
	}
	if got := logEntries(t); !reflect.DeepEqual(got, []string{"edit:b"}) {
		t.Errorf("log after no-op = %v, want unchanged", got)
	}
}

func vaultFilePath(t *testing.T) string {
	t.Helper()
	p, err := store.VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	return p
}
