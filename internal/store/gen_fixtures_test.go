//go:build fixturegen

package store

// Fixture generator. Run once, commit the result, never run it again for an
// existing fixture: it refuses to overwrite one. See testdata/README.md.
//
//	go test -tags fixturegen -run TestGenerateFixtures ./internal/store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeNew(t *testing.T, name string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join("testdata", name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
}

func fixtureEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	t.Setenv("AppData", dir)
	t.Cleanup(func() { Lock(); SetVaultPath(""); SetHistoryDepth(0) })
	Lock()
}

// useVault points the store at a new vault file and creates it.
func createFixtureVault(t *testing.T, path string) {
	t.Helper()
	Lock()
	SetVaultPath(path)
	if err := Create(fixturePassword); err != nil {
		t.Fatal(err)
	}
}

func saveFixture(t *testing.T, s fixtureSecret) {
	t.Helper()
	meta := SecretMeta{Title: s.Title, Category: s.Category, Username: s.Username, Created: s.Created, Expires: s.Expires, Notes: s.Notes, Tags: s.Tags}
	// History is listed newest first: save the oldest value, then replace it
	// step by step up to the current one.
	values := []string{s.value()}
	for _, h := range s.History {
		values = append([]string{h}, values...)
	}
	if err := SaveSecret(meta, values[0]); err != nil {
		t.Fatal(err)
	}
	for _, v := range values[1:] {
		if err := UpdateSecret(s.Title, meta, &v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGenerateFixtures(t *testing.T) {
	fixtureEnv(t)
	SetHistoryDepth(3)
	production := defaultKDF
	FastKDFForTests()
	t.Cleanup(func() { defaultKDF = production })

	plain := fixtureSidecar{Password: fixturePassword, Secrets: []fixtureSecret{
		{Title: "github-token", Category: "Tokens", Username: "octo", Created: "2026-01-02", Expires: "2031-03-04", Notes: "synthetic note", Tags: []string{"ci", "prod"},
			Value: "ghp_synthetic_0003", History: []string{"ghp_synthetic_0002", "ghp_synthetic_0001"}},
		{Title: "ssh-key", Category: "Keys", Created: "2026-01-03",
			Value: "-----BEGIN FAKE KEY-----\nline one\n\nline three\n-----END FAKE KEY-----\n"},
		{Title: "big-value", Category: "Blobs", Created: "2026-01-04", Repeat: &fixtureRepeat{Unit: "0123456789abcdef", Times: MaxValueBytes / 16}},
		{Title: "ünïcode-ñandú-🔑", Created: "2026-01-05", Value: "pässwörd-日本語"},
		{Title: "empty-value", Category: "Misc", Created: "2026-01-06", Value: ""},
	}}
	createFixtureVault(t, filepath.Join("testdata", "vault-v3-plain.json"))
	for _, s := range plain.Secrets {
		saveFixture(t, s)
	}
	Lock()
	writeSidecar(t, "vault-v3-plain.expected.json", plain)

	// Production Argon2 cost: proves the real defaults still open.
	one := fixtureSidecar{Password: fixturePassword, Secrets: []fixtureSecret{{Title: "default-kdf", Category: "Tokens", Created: "2026-01-02", Value: "synthetic-default-kdf"}}}
	defaultKDF = production
	createFixtureVault(t, filepath.Join("testdata", "vault-v3-defaultkdf.json"))
	saveFixture(t, one.Secrets[0])
	Lock()
	writeSidecar(t, "vault-v3-defaultkdf.expected.json", one)

	FastKDFForTests()
	// Sharing: vault A (the fixture) trusts a sender; the sender seals a file for A.
	senderPath := filepath.Join(t.TempDir(), "sender.json")
	createFixtureVault(t, senderPath)
	senderKey, err := ShareKey()
	if err != nil {
		t.Fatal(err)
	}
	Lock()
	createFixtureVault(t, filepath.Join("testdata", "vault-v3-sharing.json"))
	recipientKey, err := ShareKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := AddPeer("sender", senderKey); err != nil {
		t.Fatal(err)
	}
	saveFixture(t, fixtureSecret{Title: "own-secret", Category: "Tokens", Created: "2026-01-02", Value: "synthetic-own"})
	Lock()
	SetVaultPath(senderPath)
	if err := Unlock(fixturePassword); err != nil {
		t.Fatal(err)
	}
	if err := AddPeer("recipient", recipientKey); err != nil {
		t.Fatal(err)
	}
	payload := `{"format":"pandora-export","version":1,"exported":"2026-01-02T00:00:00Z","values_included":true,"secrets":[{"title":"shared-token","category":"Tokens","created":"2026-01-02","value":"synthetic-shared"}]}`
	share, err := SealShare([]byte(payload), []string{"recipient"})
	if err != nil {
		t.Fatal(err)
	}
	Lock()
	writeNew(t, "share-v1.age", share)
	writeNew(t, "share-v1.payload.json", []byte(payload+"\n"))
	writeSidecar(t, "vault-v3-sharing.expected.json", fixtureSidecar{Password: fixturePassword, Secrets: []fixtureSecret{
		{Title: "own-secret", Category: "Tokens", Created: "2026-01-02", Value: "synthetic-own"}}, Peers: []string{"sender"}})

	// A vault from Pandora 0.7 or earlier (version 2): synthetic, only the
	// version decides that it is refused.
	v2 := `{"version":2,"kdf":{"alg":"argon2id","salt":"c3ludGhldGljLXNhbHQtMTY=","time":1,"memory_kib":8,"threads":1},"wrapped_key":"c3ludGhldGljLXdyYXBwZWQta2V5LW5vdC1yZWFs","metadata":"c3ludGhldGljLW1ldGFkYXRh"}` + "\n"
	writeNew(t, "vault-v2-refused.json", []byte(v2))
}

func writeSidecar(t *testing.T, name string, s fixtureSidecar) {
	t.Helper()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeNew(t, name, append(b, '\n'))
}
