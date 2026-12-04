package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func vaultBytes(t *testing.T) []byte {
	t.Helper()
	p, err := VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// putVault replaces the vault file with raw, as a sync tool would.
func putVault(t *testing.T, raw []byte) {
	t.Helper()
	p, err := VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeTemp writes raw to a new file named name in a temp dir.
func writeTemp(t *testing.T, name string, raw []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func setValue(t *testing.T, title, value string) {
	t.Helper()
	if err := UpdateSecret(title, recOf(t, title).SecretMeta, &value); err != nil {
		t.Fatal(err)
	}
}

// values returns title → value of the whole vault after unlocking it again
// with pw, which also verifies the manifest.
func values(t *testing.T, pw string) map[string]string {
	t.Helper()
	Lock()
	if err := Unlock(pw); err != nil {
		t.Fatal(err)
	}
	recs, err := loadRecords()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMetadata(); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range recs {
		out[r.Title] = r.Value
	}
	return out
}

// sides builds a base with base(), then "theirs" with theirs() from that base
// (returned as a file) and "ours" with ours() in the vault.
func sides(t *testing.T, base, theirs, ours func()) (basePath, theirsPath string) {
	t.Helper()
	base()
	b := vaultBytes(t)
	theirs()
	theirsPath = writeTemp(t, "theirs.json", vaultBytes(t))
	putVault(t, b)
	ours()
	return writeTemp(t, "base.json", b), theirsPath
}

func noteKinds(notes []MergeNote) map[MergeKind][]string {
	out := map[MergeKind][]string{}
	for _, n := range notes {
		out[n.Kind] = append(out[n.Kind], n.Title)
	}
	return out
}

func TestMergeKeepsEditsToDifferentSecrets(t *testing.T) {
	setup(t)
	base, theirs := sides(t,
		func() { mustSave(t, "a", "", "a0"); mustSave(t, "b", "", "b0"); mustSave(t, "gone", "", "g") },
		func() { setValue(t, "a", "a-theirs"); mustSave(t, "new-theirs", "", "nt") },
		func() { setValue(t, "b", "b-ours"); _ = DeleteSecret("gone") },
	)
	res, err := MergeIntoVault(base, []string{theirs})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.NoBase || len(res.Notes) != 0 {
		t.Errorf("result = %+v", res)
	}
	want := map[string]string{"a": "a-theirs", "b": "b-ours", "new-theirs": "nt"}
	if got := values(t, testPassword); !reflect.DeepEqual(got, want) {
		t.Errorf("merged = %v, want %v", got, want)
	}
}

func TestMergeConflictKeepsNewerAndOtherValueInHistory(t *testing.T) {
	setup(t) // history depth 0: the merge keeps the loser anyway
	mustSave(t, "a", "", "a0")
	b := vaultBytes(t)
	setValue(t, "a", "ours")
	o := vaultBytes(t)
	putVault(t, b)
	setValue(t, "a", "theirs") // later Modified
	theirs := writeTemp(t, "theirs.json", vaultBytes(t))
	putVault(t, o)

	res, err := MergeIntoVault(writeTemp(t, "base.json", b), []string{theirs})
	if err != nil {
		t.Fatal(err)
	}
	if got := noteKinds(res.Notes); !reflect.DeepEqual(got, map[MergeKind][]string{MergeConflict: {"a"}}) {
		t.Errorf("notes = %v", got)
	}
	if got := values(t, testPassword); got["a"] != "theirs" {
		t.Errorf("a = %q, want the newer edit", got["a"])
	}
	if prev, err := GetVersion("a", 1); err != nil || prev != "ours" {
		t.Errorf("previous value = %q, %v; want the other edit", prev, err)
	}
}

func TestMergeKeepsSecretDeletedOnOneSideAndEditedOnTheOther(t *testing.T) {
	setup(t)
	base, theirs := sides(t,
		func() { mustSave(t, "a", "", "a0") },
		func() { setValue(t, "a", "edited") },
		func() { _ = DeleteSecret("a") },
	)
	res, err := MergeIntoVault(base, []string{theirs})
	if err != nil {
		t.Fatal(err)
	}
	if got := noteKinds(res.Notes); !reflect.DeepEqual(got, map[MergeKind][]string{MergeKeptEdited: {"a"}}) {
		t.Errorf("notes = %v", got)
	}
	if got := values(t, testPassword); got["a"] != "edited" {
		t.Errorf("merged = %v", got)
	}
}

func TestMergeRenamesSameTitleAddedOnBothSides(t *testing.T) {
	setup(t)
	base, theirs := sides(t,
		func() {},
		func() { mustSave(t, "T", "", "theirs") },
		func() { mustSave(t, "T", "", "ours") },
	)
	res, err := MergeIntoVault(base, []string{theirs})
	if err != nil {
		t.Fatal(err)
	}
	want := []MergeNote{{Kind: MergeRenamed, Title: "T (2)", From: "T"}}
	if !reflect.DeepEqual(res.Notes, want) {
		t.Errorf("notes = %+v, want %+v", res.Notes, want)
	}
	if got := values(t, testPassword); !reflect.DeepEqual(got, map[string]string{"T": "ours", "T (2)": "theirs"}) {
		t.Errorf("merged = %v", got)
	}
}

func TestMergeWithoutBaseIsAUnion(t *testing.T) {
	setup(t)
	_, theirs := sides(t,
		func() { mustSave(t, "a", "", "a0") },
		func() { mustSave(t, "b", "", "b0") },
		func() { _ = DeleteSecret("a") },
	)
	res, err := MergeIntoVault("", []string{theirs}) // no vault.synced.json yet
	if err != nil {
		t.Fatal(err)
	}
	if !res.NoBase {
		t.Error("NoBase not reported")
	}
	if got := noteKinds(res.Notes)[MergeMayHaveReturned]; !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("may have returned = %v", got)
	}
	if got := values(t, testPassword); !reflect.DeepEqual(got, map[string]string{"a": "a0", "b": "b0"}) {
		t.Errorf("merged = %v", got)
	}
}

func TestMergeRefusesFileWithAnotherDataKey(t *testing.T) {
	setup(t)
	mustSave(t, "a", "", "a0")
	b := vaultBytes(t)
	if _, err := RotateKey(testPassword, testPassword); err != nil {
		t.Fatal(err)
	}
	theirs := writeTemp(t, "theirs.json", vaultBytes(t))
	putVault(t, b)
	Lock()
	if err := Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := MergeIntoVault("", []string{theirs}); !errors.Is(err, ErrMergeKeyMismatch) {
		t.Fatalf("err = %v, want ErrMergeKeyMismatch", err)
	}
	if !bytes.Equal(vaultBytes(t), b) {
		t.Error("the vault was changed by a refused merge")
	}
}

func TestMergeTakesPasswordChangedOnOneSide(t *testing.T) {
	setup(t)
	const newPw = "a different master password"
	mustSave(t, "a", "", "a0")
	b := vaultBytes(t)
	if err := ChangePassword(testPassword, newPw); err != nil {
		t.Fatal(err)
	}
	theirs := writeTemp(t, "theirs.json", vaultBytes(t))
	putVault(t, b)
	Lock()
	if err := Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	setValue(t, "a", "ours")

	res, err := MergeIntoVault(writeTemp(t, "base.json", b), []string{theirs})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OtherPassword {
		t.Errorf("result = %+v, want OtherPassword", res)
	}
	if got, err := GetSecretValue("a"); err != nil || got != "ours" {
		t.Errorf("session after merge: %q, %v", got, err)
	}
	Lock()
	if err := Unlock(testPassword); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("old password: %v", err)
	}
	if got := values(t, newPw); got["a"] != "ours" {
		t.Errorf("merged = %v", got)
	}
}

func TestMergeIsSymmetric(t *testing.T) {
	setup(t)
	mustSave(t, "a", "", "a0")
	mustSave(t, "b", "", "b0")
	mustSave(t, "c", "", "c0")
	b := vaultBytes(t)
	setValue(t, "a", "a-1")
	setValue(t, "b", "b-1")
	one := vaultBytes(t)
	putVault(t, b)
	setValue(t, "b", "b-2")
	_ = DeleteSecret("c")
	mustSave(t, "d", "", "d")
	two := vaultBytes(t)
	base := writeTemp(t, "base.json", b)

	merge := func(into, other []byte) map[string]string {
		putVault(t, into)
		if _, err := MergeIntoVault(base, []string{writeTemp(t, "other.json", other)}); err != nil {
			t.Fatal(err)
		}
		return values(t, testPassword)
	}
	ab, ba := merge(one, two), merge(two, one)
	if !reflect.DeepEqual(ab, ba) {
		t.Errorf("one into two = %v, two into one = %v", ba, ab)
	}
	want := map[string]string{"a": "a-1", "b": "b-2", "d": "d"}
	if !reflect.DeepEqual(ab, want) {
		t.Errorf("merged = %v, want %v", ab, want)
	}
}

func TestMergeOfIdenticalFileChangesNothing(t *testing.T) {
	setup(t)
	mustSave(t, "a", "", "a0")
	b := vaultBytes(t)
	res, err := MergeIntoVault("", []string{writeTemp(t, "same.json", b)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed || !bytes.Equal(vaultBytes(t), b) {
		t.Errorf("Changed = %v; the vault was rewritten", res.Changed)
	}
}

func TestMergeFileWithoutSession(t *testing.T) {
	setup(t)
	mustSave(t, "a", "", "a0")
	mustSave(t, "b", "", "b0")
	b := vaultBytes(t)
	setValue(t, "a", "a-ours")
	ours := writeTemp(t, "ours.json", vaultBytes(t))
	putVault(t, b)
	setValue(t, "b", "b-theirs")
	theirs := writeTemp(t, "theirs.json", vaultBytes(t))
	putVault(t, b)
	Lock()

	if _, err := MergeFile("wrong password!", ours, writeTemp(t, "base.json", b), []string{theirs}); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	res, err := MergeFile(testPassword, ours, writeTemp(t, "base.json", b), []string{theirs})
	if err != nil || !res.Changed {
		t.Fatalf("MergeFile = %+v, %v", res, err)
	}
	if IsUnlocked() {
		t.Error("MergeFile unlocked the session")
	}
	putVault(t, mustRead(t, ours))
	if got := values(t, testPassword); !reflect.DeepEqual(got, map[string]string{"a": "a-ours", "b": "b-theirs"}) {
		t.Errorf("merged = %v", got)
	}
}

func TestConflictCopyNames(t *testing.T) {
	for _, vault := range []string{"vault.json", "secrets.json"} {
		stem := strings.TrimSuffix(vault, ".json")
		dir := t.TempDir()
		copies := []string{
			stem + ".sync-conflict-20261203-101010-ABCDEFG.json",
			stem + " (Rafa's conflicted copy 2026-12-03).json",
			stem + " (conflicted copy 2026-12-03 101010).json",
			stem + " 2.json",
		}
		others := []string{vault, vault + ".bak", stem + " 10.json", stem + "-1.tmp", "other 2.json"}
		for _, n := range append(append([]string{}, copies...), others...) {
			if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Mkdir(filepath.Join(dir, stem+" 3.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		got, err := conflictCopies(filepath.Join(dir, vault))
		if err != nil {
			t.Fatal(err)
		}
		want := make([]string, len(copies))
		for i, n := range copies {
			want[i] = filepath.Join(dir, n)
		}
		slices.Sort(want)
		if !reflect.DeepEqual(got, want) { // sorted, absolute
			t.Errorf("%s: copies = %v, want %v", vault, got, want)
		}
	}
}

func syncedBase(t *testing.T) ([]byte, bool) {
	t.Helper()
	p, err := localFile(syncedName)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	return raw, err == nil
}

func TestOwnWritesNeverBecomeTheBase(t *testing.T) {
	setup(t)
	mustSave(t, "a", "", "a0")
	setValue(t, "a", "a1")
	if copies, err := SyncCheck(); err != nil || copies != nil {
		t.Fatalf("SyncCheck = %v, %v", copies, err)
	}
	if _, ok := syncedBase(t); ok {
		t.Error("an own write became the merge base")
	}
}

func TestForeignVaultBecomesTheBaseUnlessThereIsAConflictCopy(t *testing.T) {
	setup(t)
	mustSave(t, "a", "", "a0")
	foreign := append(vaultBytes(t), '\n') // bytes this machine never wrote
	p, err := VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(filepath.Dir(p), "vault 2.json")
	if err := os.WriteFile(copyPath, foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	putVault(t, foreign)

	copies, err := SyncCheck()
	if err != nil || !reflect.DeepEqual(copies, []string{copyPath}) {
		t.Fatalf("SyncCheck = %v, %v; want the copy", copies, err)
	}
	if _, ok := syncedBase(t); ok {
		t.Error("the base was replaced while a conflict copy exists")
	}

	if err := os.Remove(copyPath); err != nil {
		t.Fatal(err)
	}
	if copies, err := SyncCheck(); err != nil || copies != nil {
		t.Fatalf("SyncCheck = %v, %v", copies, err)
	}
	if got, ok := syncedBase(t); !ok || !bytes.Equal(got, foreign) {
		t.Error("the foreign vault did not become the merge base")
	}
}

func TestMergeDeletesConflictCopyAndBaseIsTheMergedInFile(t *testing.T) {
	setup(t)
	mustSave(t, "a", "", "a0")
	b := vaultBytes(t)
	setValue(t, "a", "theirs")
	theirsRaw := vaultBytes(t)
	putVault(t, b)
	mustSave(t, "b", "", "ours")
	p, err := VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(filepath.Dir(p), "vault.sync-conflict-1.json")
	if err := os.WriteFile(copyPath, theirsRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	copies, err := SyncCheck()
	if err != nil || len(copies) != 1 {
		t.Fatalf("SyncCheck = %v, %v", copies, err)
	}
	if _, err := MergeIntoVault(writeTemp(t, "base.json", b), copies); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
		t.Errorf("conflict copy still there: %v", err)
	}
	if got, ok := syncedBase(t); !ok || !bytes.Equal(got, theirsRaw) {
		t.Error("the base is not the merged-in file")
	}
	if got := values(t, testPassword); !reflect.DeepEqual(got, map[string]string{"a": "theirs", "b": "ours"}) {
		t.Errorf("merged = %v", got)
	}
}
