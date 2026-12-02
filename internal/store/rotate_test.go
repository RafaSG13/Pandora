package store

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

const rotatedPassword = "another long password"

// rotationFixture creates a short value, a long one and one with a history
// version.
func rotationFixture(t *testing.T) (values map[string]string) {
	t.Helper()
	setupHistory(t, 2)
	long := strings.Repeat("0123456789abcdef", 400)
	values = map[string]string{"short": "s3cret", "long": long, "hist": "new-value"}
	mustSave(t, "short", "", values["short"])
	mustSave(t, "long", "", values["long"])
	mustSave(t, "hist", "", "old-value")
	next := values["hist"]
	if err := UpdateSecret("hist", SecretMeta{Title: "hist", Created: "2026-01-02"}, &next); err != nil {
		t.Fatal(err)
	}
	return values
}

func TestRotateKeyKeepsValuesAndLocksOutTheOldKey(t *testing.T) {
	values := rotationFixture(t)
	oldVault := readVaultBytes(t)

	if _, err := RotateKey(testPassword, rotatedPassword); err != nil {
		t.Fatal(err)
	}

	for title, want := range values {
		if got, err := GetSecretValue(title); err != nil || got != want {
			t.Errorf("GetSecretValue(%q) = %d bytes, %v; want the original", title, len(got), err)
		}
	}
	if got, err := GetVersion("hist", 1); err != nil || got != "old-value" {
		t.Errorf("GetVersion = %q, %v; want the previous value", got, err)
	}
	if cur := readVaultBytes(t); !bytes.Equal(cur, mustRead(t, backupPath(t))) {
		t.Error("vault.json.bak does not equal the new vault.json")
	}

	Lock()
	if err := Unlock(testPassword); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("Unlock(old) = %v, want ErrWrongPassword", err)
	}
	if err := Unlock(rotatedPassword); err != nil {
		t.Errorf("Unlock(new): %v", err)
	}

	// The core property: the old password plus a pre-rotation copy of
	// vault.json yields a key that no longer opens any current record.
	old, err := parseVault(oldVault)
	if err != nil {
		t.Fatal(err)
	}
	oldKey, err := old.unwrap(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	cur := readVaultFile(t)
	if _, err := cur.records(oldKey); err == nil {
		t.Error("the current vault opens with the pre-rotation data key")
	}
	for id, blob := range cur.Records {
		if _, err := open(oldKey, blob, aadRecord(id)); err == nil {
			t.Errorf("record %s still opens with the pre-rotation data key", id)
		}
	}
}

func backupPath(t *testing.T) string {
	t.Helper()
	p, err := VaultPath()
	if err != nil {
		t.Fatal(err)
	}
	return p + ".bak"
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRotateKeyKeepsTheAuditLogReadable(t *testing.T) {
	setupAudit(t)
	mustSave(t, "k", "", "v")
	if err := RecordAudit("get", "k"); err != nil {
		t.Fatal(err)
	}
	if _, err := RotateKey(testPassword, rotatedPassword); err != nil {
		t.Fatal(err)
	}
	entries, bad, err := ReadAudit(time.Time{})
	if err != nil || bad != 0 || len(entries) != 1 || entries[0].Title != "k" {
		t.Errorf("ReadAudit after rotation = %v, %d unreadable, %v", entries, bad, err)
	}
}

func TestRotateKeyRefusesADamagedVaultAndChangesNothing(t *testing.T) {
	setup(t)
	mustSave(t, "good", "", "fine")
	mustSave(t, "bad", "", "doomed")
	vf := readVaultFile(t)
	vf.Records[idOf(t, "bad")][40] ^= 1
	before := writeVaultFile(t, vf)

	if _, err := RotateKey(testPassword, rotatedPassword); !errors.Is(err, ErrVaultCorrupt) {
		t.Fatalf("RotateKey = %v, want ErrVaultCorrupt", err)
	}
	if !bytes.Equal(readVaultBytes(t), before) {
		t.Error("vault.json changed although the rotation aborted")
	}
	Lock()
	if err := Unlock(testPassword); err != nil {
		t.Fatalf("old password no longer works: %v", err)
	}
}

func TestRotateKeyRejectsAWrongOldPassword(t *testing.T) {
	setup(t)
	if _, err := RotateKey("not the password", rotatedPassword); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("RotateKey = %v, want ErrWrongPassword", err)
	}
	if _, err := RotateKey(testPassword, "short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Errorf("RotateKey with a short password = %v, want ErrPasswordTooShort", err)
	}
}

func TestSessionOfARotatedVaultLocksItself(t *testing.T) {
	setup(t)
	mustSave(t, "k", "", "v")
	key, err := currentKey()
	if err != nil {
		t.Fatal(err)
	}
	session.mu.Lock()
	wrapped := append([]byte(nil), session.wrapped...)
	session.mu.Unlock()
	Lock()
	if err := Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := RotateKey(testPassword, rotatedPassword); err != nil {
		t.Fatal(err)
	}
	Lock()
	setSession(key, wrapped) // another process still holding the pre-rotation key

	if _, err := LoadMetadata(); !errors.Is(err, ErrKeyChanged) {
		t.Fatalf("LoadMetadata = %v, want ErrKeyChanged", err)
	}
	if IsUnlocked() {
		t.Error("the stale session stayed unlocked")
	}
}

func TestPasswordChangeElsewhereIsNotAKeyChange(t *testing.T) {
	setup(t)
	mustSave(t, "k", "", "v")
	if err := ChangePassword(testPassword, rotatedPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMetadata(); err != nil || !IsUnlocked() {
		t.Errorf("LoadMetadata after a plain password change = %v, unlocked=%v", err, IsUnlocked())
	}
}
