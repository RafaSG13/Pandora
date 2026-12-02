package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

// setupHistory is setup with history enabled to depth.
func setupHistory(t *testing.T, depth int) {
	t.Helper()
	setup(t)
	SetHistoryDepth(depth)
	t.Cleanup(func() { SetHistoryDepth(0) })
}

func update(t *testing.T, title, value string) {
	t.Helper()
	if err := UpdateSecret(title, SecretMeta{Title: title, Category: "X"}, &value); err != nil {
		t.Fatalf("UpdateSecret(%q): %v", title, err)
	}
}

func versionValues(t *testing.T, title string) []string {
	t.Helper()
	infos, err := Versions(title)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for back := 1; back <= len(infos); back++ {
		v, err := GetVersion(title, back)
		if err != nil {
			t.Fatalf("GetVersion(%q, %d): %v", title, back, err)
		}
		out = append(out, v)
	}
	return out
}

func TestUpdateKeepsPreviousValuesUpToTheDepth(t *testing.T) {
	setupHistory(t, 2)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v2")
	update(t, "k", "v3")
	update(t, "k", "v4")

	if got, _ := GetSecretValue("k"); got != "v4" {
		t.Errorf("current = %q", got)
	}
	if got := versionValues(t, "k"); !reflect.DeepEqual(got, []string{"v3", "v2"}) {
		t.Errorf("history = %q, want [v3 v2] newest first", got)
	}
	infos, _ := Versions("k")
	if len(infos) != 2 || infos[0].Replaced == "" {
		t.Errorf("versions = %+v, want two with a replaced date", infos)
	}
}

func TestUpdateWithHistoryDisabledDropsTheOldValue(t *testing.T) {
	setupHistory(t, 0)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v2")
	if len(versionValues(t, "k")) != 0 || len(recOf(t, "k").History) != 0 {
		t.Error("history is disabled but the old value was kept")
	}
}

func TestSettingTheSameValueCreatesNoVersion(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v1")
	if got := versionValues(t, "k"); len(got) != 0 {
		t.Errorf("history = %q after saving an unchanged value", got)
	}
}

func TestMetadataChangesAndRenamesKeepTheHistory(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "old", "X", "v1")
	update(t, "old", "v2")
	if err := UpdateSecret("old", SecretMeta{Title: "new", Category: "Y", Notes: "n"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := versionValues(t, "new"); !reflect.DeepEqual(got, []string{"v1"}) {
		t.Errorf("history after rename = %q", got)
	}
	if _, err := Versions("old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Versions(old) = %v, want ErrNotFound", err)
	}
}

func TestDeleteRemovesEveryVersion(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v2")
	mustSave(t, "other", "X", "o")
	if err := DeleteSecret("k"); err != nil {
		t.Fatal(err)
	}
	if _, err := GetVersion("k", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetVersion after delete = %v, want ErrNotFound", err)
	}
	if n := len(readVaultFile(t).Records); n != 1 {
		t.Errorf("vault holds %d records, want only the other secret", n)
	}
}

func TestLongValuesRestoreFromHistoryIntact(t *testing.T) {
	setupHistory(t, 2)
	big := pemLike(7000)
	mustSave(t, "k", "X", big)
	update(t, "k", "short")
	if got, err := GetVersion("k", 1); err != nil || got != big {
		t.Fatalf("previous value damaged: len %d, %v", len(got), err)
	}
	if err := RestoreVersion("k", 1); err != nil {
		t.Fatal(err)
	}
	if got, _ := GetSecretValue("k"); got != big {
		t.Error("restored long value differs")
	}
	if got := versionValues(t, "k"); !reflect.DeepEqual(got, []string{"short"}) {
		t.Errorf("history after restore = %q", got)
	}
}

func TestRestoreVersionSwapsAndCanBeUndone(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v2")
	update(t, "k", "v3")

	if err := RestoreVersion("k", 2); err != nil { // v1
		t.Fatal(err)
	}
	if got, _ := GetSecretValue("k"); got != "v1" {
		t.Errorf("current = %q, want v1", got)
	}
	if got := versionValues(t, "k"); !reflect.DeepEqual(got, []string{"v3", "v2"}) {
		t.Errorf("history = %q, want [v3 v2]: the replaced value goes on top", got)
	}

	if err := RestoreVersion("k", 1); err != nil { // v3
		t.Fatal(err)
	}
	if got, _ := GetSecretValue("k"); got != "v3" {
		t.Errorf("undo: current = %q, want v3", got)
	}
}

func TestRestoreVersionRefusesWithoutChangingAnything(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v2")
	p, _ := VaultPath()
	snapshot := func() []byte { b, _ := os.ReadFile(p); return b }
	before := snapshot()

	for _, back := range []int{0, -1, 2, 99} {
		if err := RestoreVersion("k", back); !errors.Is(err, ErrNoSuchVersion) {
			t.Errorf("back %d: err = %v, want ErrNoSuchVersion", back, err)
		}
		if _, err := GetVersion("k", back); !errors.Is(err, ErrNoSuchVersion) {
			t.Errorf("GetVersion back %d: err = %v", back, err)
		}
	}
	if err := RestoreVersion("nope", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown title: %v", err)
	}
	if !bytes.Equal(snapshot(), before) {
		t.Error("a refused restore rewrote the vault")
	}
}

func TestLoweringTheDepthPrunesOnTheNextChange(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v2")
	update(t, "k", "v3")
	update(t, "k", "v4")

	SetHistoryDepth(1)
	update(t, "k", "v5")
	if got := versionValues(t, "k"); !reflect.DeepEqual(got, []string{"v4"}) {
		t.Errorf("history = %q, want [v4]", got)
	}
}

func TestFailedVaultWriteLeavesTheOldValueAndHistoryUntouched(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "k", "X", "v1")
	update(t, "k", "v2")
	readOnlyVaultDir(t)

	v3 := "v3"
	if err := UpdateSecret("k", SecretMeta{Title: "k", Category: "X"}, &v3); err == nil {
		t.Fatal("UpdateSecret succeeded with an unwritable vault")
	}
	if got, err := GetSecretValue("k"); err != nil || got != "v2" {
		t.Errorf("current = %q, %v", got, err)
	}
	if got := versionValues(t, "k"); !reflect.DeepEqual(got, []string{"v1"}) {
		t.Errorf("history = %q", got)
	}
}

func TestRestoreSecretsKeepsHistoryAndIgnoresUnchangedValues(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "k", "X", "v1")
	v2, same := "v2", "v2"
	if err := RestoreSecrets([]Restore{{Meta: SecretMeta{Title: "k", Category: "Z"}, Value: &v2}}); err != nil {
		t.Fatal(err)
	}
	if err := RestoreSecrets([]Restore{{Meta: SecretMeta{Title: "k", Category: "Z"}, Value: &same}}); err != nil {
		t.Fatal(err)
	}
	if got := versionValues(t, "k"); !reflect.DeepEqual(got, []string{"v1"}) {
		t.Errorf("history = %q, want exactly [v1]: the unchanged import must not add a version", got)
	}
	if got, _ := GetSecretValue("k"); got != "v2" {
		t.Errorf("current = %q", got)
	}
}

func TestVersionCountsListsOnlySecretsWithHistory(t *testing.T) {
	setupHistory(t, 3)
	mustSave(t, "a", "X", "1")
	mustSave(t, "b", "X", "1")
	update(t, "b", "2")
	update(t, "b", "3")
	got, err := VersionCounts()
	if err != nil || !reflect.DeepEqual(got, map[string]int{"b": 2}) {
		t.Errorf("VersionCounts = %v, %v", got, err)
	}
}

// A record without previous values must not carry the field.
func TestHistoryFieldIsOmittedWhenEmpty(t *testing.T) {
	raw, err := json.Marshal(record{ID: "abc", SecretMeta: SecretMeta{Title: "t"}})
	if err != nil || strings.Contains(string(raw), "history") {
		t.Errorf("marshalled record %s (%v) must not mention history", raw, err)
	}
	setupHistory(t, 3)
	mustSave(t, "plain", "X", "v")
	if got, err := Versions("plain"); err != nil || len(got) != 0 {
		t.Errorf("a secret that never changed has versions %v, %v", got, err)
	}
}
