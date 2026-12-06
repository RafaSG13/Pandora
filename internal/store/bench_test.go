package store

import (
	"fmt"
	"strings"
	"testing"
)

// Benchmarks of the per-command cost of a vault with many secrets. Run:
//
//	go test ./internal/store -run '^$' -bench 'Vault' -benchtime 20x
//
// "small" holds 64-byte values; "mixed" makes every tenth value 32 KB.

func seedVault(b *testing.B, n int, big bool) {
	b.Helper()
	dir := b.TempDir()
	b.Setenv("HOME", dir)
	b.Setenv("XDG_CONFIG_HOME", dir+"/.config")
	b.Setenv("AppData", dir)
	SetVaultPath("")
	FastKDFForTests()
	b.Cleanup(Lock)
	Lock()
	if err := Create(testPassword); err != nil {
		b.Fatal(err)
	}
	recs := make([]record, n)
	for i := range recs {
		id, err := newID()
		if err != nil {
			b.Fatal(err)
		}
		value := strings.Repeat("v", 64)
		if big && i%10 == 0 {
			value = strings.Repeat("v", MaxValueBytes)
		}
		recs[i] = record{
			ID: id, Value: value, Added: int64(i), Modified: int64(i),
			SecretMeta: SecretMeta{Title: fmt.Sprintf("secret-%05d", i), Category: "bench", Created: "2026-01-01", Tags: []string{"a", "b"}},
		}
	}
	if err := saveRecords(recs); err != nil {
		b.Fatal(err)
	}
}

func benchSizes(b *testing.B, run func(b *testing.B, n int)) {
	for _, big := range []bool{false, true} {
		kind := "small"
		if big {
			kind = "mixed"
		}
		for _, n := range []int{100, 1000, 5000} {
			b.Run(fmt.Sprintf("%s/%d", kind, n), func(b *testing.B) {
				seedVault(b, n, big)
				b.ResetTimer()
				run(b, n)
			})
		}
	}
}

func BenchmarkVaultList(b *testing.B) {
	benchSizes(b, func(b *testing.B, n int) {
		for range b.N {
			if _, err := LoadMetadata(); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkVaultGet(b *testing.B) {
	benchSizes(b, func(b *testing.B, n int) {
		title := fmt.Sprintf("secret-%05d", n/2)
		for range b.N {
			if _, err := GetSecretValue(title); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkVaultAdd(b *testing.B) {
	benchSizes(b, func(b *testing.B, n int) {
		for i := range b.N {
			if err := SaveSecret(SecretMeta{Title: fmt.Sprintf("new-%d", i), Category: "bench"}, "x"); err != nil {
				b.Fatal(err)
			}
		}
	})
}
