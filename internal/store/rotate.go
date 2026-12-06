package store

import (
	"crypto/rand"
	"strings"
)

// PasswordCleanupError reports that the master password was changed and the
// vault is complete, but some old data could not be updated (a backup that
// still holds the old wrapping, the audit log). Show it as a warning.
type PasswordCleanupError struct {
	// Problems describes what is left behind; it never contains a value.
	Problems []string
}

func (e *PasswordCleanupError) Error() string {
	return "master password changed, but some old data could not be removed: " + strings.Join(e.Problems, "; ")
}

// RotateKey changes the master password to newPw and replaces the data key
// with a fresh random one. Unlike ChangePassword, anyone who kept an old copy
// of vault.json (a backup, a synced folder's history) and knows the old
// password can no longer read the current vault, because every record is
// sealed again under the new key.
//
// Under the vault write lock it unwraps the data key with oldPw, decrypts the
// records and the share state, stages the re-encrypted audit log, and writes
// the new vault.json (new KDF salt, new wrapped key, every record resealed)
// and vault.json.bak. Any failure before that write leaves the vault
// untouched. After it, it switches an unlocked session to the new key and
// installs the audit log; failures there are returned as
// *PasswordCleanupError.
//
// The share identity is replaced by a fresh one, because a copy of the old
// vault plus the old password could otherwise decrypt future shares and forge
// signed ones. The peers are kept; they have to add this vault again. The new
// share key is returned (also together with a *PasswordCleanupError), or ""
// when the vault had no share identity.
func RotateKey(oldPw, newPw string) (newShareKey string, err error) {
	release, err := lockVault()
	if err != nil {
		return "", err
	}
	defer release()
	vf, err := readVault()
	if err != nil {
		return "", err
	}
	oldKey, err := vf.unwrap(oldPw)
	if err != nil {
		return "", err
	}
	defer zero(oldKey)
	if err := checkPassword(newPw); err != nil {
		return "", err
	}
	recs, err := vf.records(oldKey)
	if err != nil {
		return "", err
	}
	sh, err := vf.sharing(oldKey)
	if err != nil {
		return "", err
	}
	newKey := make([]byte, keyLen)
	if _, err := rand.Read(newKey); err != nil {
		return "", err
	}
	defer zero(newKey)

	p, err := newKDF()
	if err != nil {
		return "", err
	}
	kek := deriveKEK(newPw, p)
	defer zero(kek)
	wrapped, err := seal(kek, newKey, []byte(aadKey))
	if err != nil {
		return "", err
	}
	nvf := vaultFile{Version: vaultVersion, KDF: p, WrappedKey: wrapped}
	if err := nvf.setRecords(newKey, recs); err != nil {
		return "", err
	}
	if sh != nil {
		fresh, err := newSharing()
		if err != nil {
			return "", err
		}
		fresh.Peers = sh.Peers
		if newShareKey, err = fresh.shareKey(); err != nil {
			return "", err
		}
		if err := nvf.setSharing(newKey, fresh); err != nil {
			return "", err
		}
	}
	// Rotating matters more than the audit log, but aborting before the
	// commit is safe and can be repeated.
	staged, err := stageAuditReseal(oldKey, newKey)
	if err != nil {
		return "", err
	}
	backupErr, err := commitVault(nvf)
	if err != nil {
		staged.discard()
		return "", err
	}

	// The vault is committed: collect problems instead of returning early.
	var problems []string
	if backupErr != nil {
		problems = append(problems, "vault.json.bak still holds the old key: "+backupErr.Error())
	}
	if IsUnlocked() {
		setSession(newKey, wrapped)
	}
	if err := staged.commit(); err != nil {
		problems = append(problems, "audit log: "+err.Error())
	}
	problems = append(problems, refreshBackupsLocked()...)
	if len(problems) > 0 {
		return newShareKey, &PasswordCleanupError{Problems: problems}
	}
	return newShareKey, nil
}
