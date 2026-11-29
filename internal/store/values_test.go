package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func pemLike(size int) string {
	var b strings.Builder
	b.WriteString("-----BEGIN PRIVATE KEY-----\n")
	for i := 0; b.Len() < size; i++ {
		b.WriteString(strings.Repeat(string(rune('A'+i%26)), 64) + "\n")
	}
	b.WriteString("-----END PRIVATE KEY-----\n")
	return b.String()
}

func recOf(t *testing.T, title string) record {
	t.Helper()
	recs, err := loadRecords()
	if err != nil {
		t.Fatal(err)
	}
	i := recordIndex(recs, title)
	if i < 0 {
		t.Fatalf("no record %q", title)
	}
	return recs[i]
}

func readOnlyVaultDir(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	p, _ := vaultPath()
	dir := filepath.Dir(p)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
}

func TestValuesRoundTripExactly(t *testing.T) {
	setup(t)
	for name, value := range map[string]string{
		"key":      pemLike(9000),
		"crlf":     "line one\r\nline two\r\n\r\n",
		"trailing": "no newline at the end",
		"spaces":   "  leading and trailing  \n\n",
		"empty":    "",
	} {
		mustSave(t, name, "K", value)
		got, err := GetSecretValue(name)
		if err != nil || got != value {
			t.Errorf("%s: got %q, %v; want the exact value back", name, got, err)
		}
	}
	Lock()
	if err := Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if got, _ := GetSecretValue("spaces"); got != "  leading and trailing  \n\n" {
		t.Errorf("after reopening: %q", got)
	}
}

func TestValueSizeLimit(t *testing.T) {
	setup(t)
	atLimit := strings.Repeat("x", MaxValueBytes)
	mustSave(t, "max", "K", atLimit)
	if got, err := GetSecretValue("max"); err != nil || got != atLimit {
		t.Fatalf("a value of exactly %d bytes must round-trip: %v", MaxValueBytes, err)
	}

	tooBig := atLimit + "x"
	if err := SaveSecret(SecretMeta{Title: "big"}, tooBig); !errors.Is(err, ErrValueTooLarge) {
		t.Errorf("SaveSecret: err = %v, want ErrValueTooLarge", err)
	}
	if err := UpdateSecret("max", SecretMeta{Title: "max"}, &tooBig); !errors.Is(err, ErrValueTooLarge) {
		t.Errorf("UpdateSecret: err = %v, want ErrValueTooLarge", err)
	}
	if got, _ := GetSecretValue("max"); got != atLimit {
		t.Error("a rejected update changed the stored value")
	}
	err := RestoreSecrets([]Restore{{Meta: SecretMeta{Title: "ok"}, Value: &atLimit}, {Meta: SecretMeta{Title: "huge"}, Value: &tooBig}})
	if !errors.Is(err, ErrValueTooLarge) {
		t.Errorf("RestoreSecrets: err = %v, want ErrValueTooLarge", err)
	}
	if got := titles(t); len(got) != 1 || got[0] != "max" {
		t.Errorf("titles = %v; a rejected batch must write nothing", got)
	}
}

func TestFailedUpdateKeepsTheOldValue(t *testing.T) {
	setup(t)
	original := pemLike(5000)
	mustSave(t, "key", "K", original)
	readOnlyVaultDir(t) // the vault cannot be rewritten

	next := pemLike(7000)
	if err := UpdateSecret("key", SecretMeta{Title: "key", Category: "K"}, &next); err == nil {
		t.Fatal("UpdateSecret succeeded although the vault could not be written")
	}
	if got, err := GetSecretValue("key"); err != nil || got != original {
		t.Errorf("old value after a failed update: %v (equal: %v)", err, got == original)
	}
}
