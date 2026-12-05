package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The fixtures in testdata/ were written once by gen_fixtures_test.go and are
// never regenerated: they prove that what an older build wrote still opens.

const fixturePassword = "fixture correct horse"

type fixtureRepeat struct {
	Unit  string `json:"unit"`
	Times int    `json:"times"`
}

type fixtureSecret struct {
	Title    string         `json:"title"`
	Category string         `json:"category"`
	Username string         `json:"username,omitempty"`
	Created  string         `json:"created"`
	Expires  string         `json:"expires,omitempty"`
	Notes    string         `json:"notes,omitempty"`
	Tags     []string       `json:"tags,omitempty"`
	Value    string         `json:"value"`
	Repeat   *fixtureRepeat `json:"value_repeat,omitempty"` // replaces Value for large values
	History  []string       `json:"history,omitempty"`      // previous values, newest first
}

func (s fixtureSecret) value() string {
	if s.Repeat != nil {
		return strings.Repeat(s.Repeat.Unit, s.Repeat.Times)
	}
	return s.Value
}

type fixtureSidecar struct {
	Password string          `json:"password"`
	Secrets  []fixtureSecret `json:"secrets"`
	Peers    []string        `json:"peers,omitempty"`
}

func readSidecar(t *testing.T, name string) fixtureSidecar {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var s fixtureSidecar
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// useFixture copies a fixture vault to a temp dir and points the store at it.
func useFixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	t.Setenv("AppData", dir)
	path := filepath.Join(dir, "vault.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	Lock()
	SetVaultPath(path)
	t.Cleanup(func() { Lock(); SetVaultPath(""); SetHistoryDepth(0) })
	return path
}

func checkSecrets(t *testing.T, want []fixtureSecret) {
	t.Helper()
	items, err := LoadMetadata()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != len(want) {
		t.Fatalf("%d secrets, want %d", len(items), len(want))
	}
	for i, w := range want {
		m := items[i]
		m.Updated = "" // set by the update that built the history
		wm := SecretMeta{Title: w.Title, Category: w.Category, Username: w.Username, Created: w.Created, Expires: w.Expires, Notes: w.Notes, Tags: w.Tags}
		if !reflect.DeepEqual(m, wm) {
			t.Errorf("secret %d = %+v, want %+v", i, m, wm)
		}
		v, err := GetSecretValue(w.Title)
		if err != nil || v != w.value() {
			t.Errorf("%q: value mismatch (err %v, len %d, want len %d)", w.Title, err, len(v), len(w.value()))
		}
		for n, prev := range w.History {
			got, err := GetVersion(w.Title, n+1)
			if err != nil || got != prev {
				t.Errorf("%q version %d = %q (%v), want %q", w.Title, n+1, got, err, prev)
			}
		}
		if _, err := GetVersion(w.Title, len(w.History)+1); len(w.History) < 3 && !errors.Is(err, ErrNoSuchVersion) {
			t.Errorf("%q: version beyond its history gave %v, want ErrNoSuchVersion", w.Title, err)
		}
	}
}

func TestV3FixturesOpenWithTheCurrentCode(t *testing.T) {
	for _, name := range []string{"vault-v3-plain", "vault-v3-defaultkdf", "vault-v3-sharing"} {
		t.Run(name, func(t *testing.T) {
			useFixture(t, name+".json")
			exp := readSidecar(t, name+".expected.json")
			if err := Unlock(exp.Password); err != nil {
				t.Fatal(err)
			}
			checkSecrets(t, exp.Secrets)
		})
	}
}

func TestV3FixtureRejectsAWrongPassword(t *testing.T) {
	useFixture(t, "vault-v3-plain.json")
	if err := Unlock("not the fixture password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("Unlock = %v, want ErrWrongPassword", err)
	}
}

// Saving one secret re-seals only that record: the others keep their bytes.
func TestSavingIntoAV3FixtureKeepsTheOtherRecordsByteForByte(t *testing.T) {
	path := useFixture(t, "vault-v3-plain.json")
	if err := Unlock(fixturePassword); err != nil {
		t.Fatal(err)
	}
	before, err := readVault()
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveSecret(SecretMeta{Title: "added-later", Created: "2026-02-02"}, "synthetic"); err != nil {
		t.Fatal(err)
	}
	after, err := readVault()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Records) != len(before.Records)+1 {
		t.Fatalf("%d records after, %d before", len(after.Records), len(before.Records))
	}
	for id, blob := range before.Records {
		if !bytes.Equal(after.Records[id], blob) {
			t.Errorf("record %s changed", id)
		}
	}
	Lock()
	if err := Unlock(fixturePassword); err != nil {
		t.Fatalf("the saved fixture no longer unlocks (%s): %v", path, err)
	}
}

func TestV3SharingFixtureHasItsPeerAndOpensItsShareFile(t *testing.T) {
	useFixture(t, "vault-v3-sharing.json")
	exp := readSidecar(t, "vault-v3-sharing.expected.json")
	if err := Unlock(exp.Password); err != nil {
		t.Fatal(err)
	}
	peers, err := Peers()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range peers {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, exp.Peers) {
		t.Fatalf("peers = %v, want %v", names, exp.Peers)
	}
	data, err := os.ReadFile(filepath.Join("testdata", "share-v1.age"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "share-v1.payload.json"))
	if err != nil {
		t.Fatal(err)
	}
	payload, from, err := OpenShare(data)
	if err != nil {
		t.Fatal(err)
	}
	if from.Name != "sender" || string(bytes.TrimSpace(payload)) != string(bytes.TrimSpace(want)) {
		t.Errorf("OpenShare = %q from %q, want the fixture payload from sender", payload, from.Name)
	}
}

func TestV2FixtureIsRefusedAndNeverModified(t *testing.T) {
	path := useFixture(t, "vault-v2-refused.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	statBefore, _ := os.Stat(path)
	if err := CheckOldData(); !errors.Is(err, ErrOldVault) {
		t.Errorf("CheckOldData = %v, want ErrOldVault", err)
	}
	if err := Unlock(fixturePassword); !errors.Is(err, ErrOldVault) {
		t.Errorf("Unlock = %v, want ErrOldVault", err)
	}
	if err := Create(fixturePassword); err == nil {
		t.Error("Create replaced an old vault")
	}
	after, _ := os.ReadFile(path)
	statAfter, _ := os.Stat(path)
	if !bytes.Equal(before, after) || !statBefore.ModTime().Equal(statAfter.ModTime()) {
		t.Error("the v2 vault file was modified")
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*.bak")); len(matches) != 0 {
		t.Errorf("a backup was written: %v", matches)
	}
}

// Every persisted layout is an API: a new field must be omitempty, so that a
// build that does not set it writes the same bytes as before.
func TestPersistedLayoutsHaveOnlyTheFrozenRequiredKeys(t *testing.T) {
	keys := func(v any) []string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	for _, tc := range []struct {
		name string
		v    any
		want []string
	}{
		{"vault file", vaultFile{}, []string{"kdf", "manifest", "records", "version", "wrapped_key"}},
		{"kdf", kdfParams{}, []string{"alg", "memory_kib", "salt", "threads", "time"}},
		{"record", record{}, []string{"category", "created", "title", "value"}},
		{"history entry", version{}, []string{"value"}},
		{"sharing", sharing{}, []string{"identity", "sign_seed"}},
		{"share envelope", shareEnvelope{}, []string{"format", "from", "payload", "sig", "to", "version"}},
	} {
		if got := keys(tc.v); !slices.Equal(got, tc.want) {
			t.Errorf("%s writes %v for an empty value, want %v: a new field needs omitempty, a removed or renamed one breaks old files", tc.name, got, tc.want)
		}
	}
}

// Bumping vaultVersion must not delete the evidence that the previous
// versions are still handled.
func TestEveryVaultVersionHasAFixture(t *testing.T) {
	for v := 2; v <= vaultVersion; v++ {
		pattern := filepath.Join("testdata", "vault-v"+string(rune('0'+v))+"-*.json")
		matches, _ := filepath.Glob(pattern)
		if len(matches) == 0 {
			t.Errorf("no fixture matching %s: keep one for every vault version", pattern)
		}
	}
}
