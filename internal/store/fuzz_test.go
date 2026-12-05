package store

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Fuzz targets for the files that come from outside the process: a vault from
// a synced folder, three vault files handed to the merge, a share file from a
// peer. Seeds are the fixtures in testdata/. A crasher that fuzzing finds is
// kept by go under testdata/fuzz/<Target> and runs with every `go test`.
//
//	go test -run '^$' -fuzz '^FuzzParseVault$' -fuzztime 30s ./internal/store

// allocBudget bounds what parsing len(data) bytes may allocate: linear in the
// input plus a constant, never proportional to a size the input claims.
func allocBudget(n int) uint64 { return uint64(64*n) + 4<<20 }

func allocated() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.TotalAlloc
}

func seedFile(f *testing.F, name string) []byte {
	f.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		f.Fatal(err)
	}
	return raw
}

func FuzzParseVault(f *testing.F) {
	for _, name := range []string{"vault-v3-plain.json", "vault-v3-sharing.json", "vault-v3-defaultkdf.json", "vault-v2-refused.json"} {
		f.Add(seedFile(f, name))
	}
	f.Add([]byte(`{"version":3}`))
	f.Add([]byte(`{"version":3,"kdf":{"alg":"argon2id","time":4294967295,"memory_kib":4294967295,"threads":255}}`))
	// The data key of the plain fixture lets the fuzzer reach the manifest and
	// record checks, which every mutated file must fail cleanly.
	useFixture(f, "vault-v3-plain.json")
	vf, err := readVault()
	if err != nil {
		f.Fatal(err)
	}
	key, err := vf.unwrap(fixturePassword)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		vf, err := parseVault(data)
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		if err := checkKDF(vf.KDF); err != nil {
			t.Fatalf("parseVault accepted KDF parameters that checkKDF refuses: %v", err)
		}
		_, _ = vf.records(key) // must not panic; almost always ErrVaultCorrupt
	})
}

// FuzzMerge hands the merge one valid vault of ours and arbitrary base and
// other files. It must refuse (leaving our file as it was) or write a vault
// that opens.
func FuzzMerge(f *testing.F) {
	ours := seedFile(f, "vault-v3-plain.json")
	// A vault with the same data key that changed one secret: a merge that works.
	path := useFixture(f, "vault-v3-plain.json")
	if err := Unlock(fixturePassword); err != nil {
		f.Fatal(err)
	}
	if err := SaveSecret(SecretMeta{Title: "added-elsewhere", Created: "2026-02-02"}, "synthetic"); err != nil {
		f.Fatal(err)
	}
	changed, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	Lock()
	for _, other := range [][]byte{changed, ours, seedFile(f, "vault-v3-sharing.json"), seedFile(f, "vault-v2-refused.json"), []byte("{}")} {
		f.Add(ours, other)
		f.Add(other, changed)
	}

	dir := f.TempDir()
	SetVaultPath(filepath.Join(dir, "unused-vault.json"))
	f.Cleanup(func() { SetVaultPath("") })
	into := filepath.Join(dir, "into.json")
	baseFile := filepath.Join(dir, "base.json")
	otherFile := filepath.Join(dir, "other.json")
	f.Fuzz(func(t *testing.T, base, other []byte) {
		for p, b := range map[string][]byte{into: ours, baseFile: base, otherFile: other} {
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		basePath := baseFile
		if len(base) == 0 {
			basePath = ""
		}
		_, err := MergeFile(fixturePassword, into, basePath, []string{otherFile})
		after, rerr := os.ReadFile(into)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if err != nil {
			if !bytes.Equal(after, ours) {
				t.Fatalf("the merge failed (%v) but changed the vault file", err)
			}
			return
		}
		vf, err := parseVault(after)
		if err != nil {
			t.Fatalf("the merge wrote a vault that does not parse: %v", err)
		}
		key, err := vf.unwrap(fixturePassword)
		if err != nil {
			t.Fatalf("the merge wrote a vault that does not unlock: %v", err)
		}
		defer zero(key)
		if _, err := vf.records(key); err != nil {
			t.Fatalf("the merge wrote a vault whose records do not load: %v", err)
		}
	})
}

// FuzzOpenShare feeds arbitrary bytes to the share-file reader of a vault
// that trusts one sender. It must refuse without touching the vault file.
func FuzzOpenShare(f *testing.F) {
	share := seedFile(f, "share-v1.age")
	f.Add(share)
	f.Add(share[:len(share)/2])
	f.Add([]byte("-----BEGIN AGE ENCRYPTED FILE-----\n"))
	f.Add([]byte("age-encryption.org/v1\n"))
	f.Add([]byte{})
	path := useFixture(f, "vault-v3-sharing.json")
	if err := Unlock(fixturePassword); err != nil {
		f.Fatal(err)
	}
	vaultBytes, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		payload, from, err := OpenShare(data)
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("opening %d bytes allocated %d", len(data), used)
		}
		if err == nil && (from.Name != "sender" || len(payload) == 0) {
			t.Fatalf("a share file was accepted from %q with %d payload bytes", from.Name, len(payload))
		}
		if now, rerr := os.ReadFile(path); rerr != nil || !bytes.Equal(now, vaultBytes) {
			t.Fatal("OpenShare changed the vault file")
		}
	})
}
