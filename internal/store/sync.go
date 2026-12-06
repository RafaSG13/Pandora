package store

import (
	"os"
	"path/filepath"
	"strings"
)

// Local side files of the folder sync (R-41). Neither ever goes next to the
// vault: they describe what this machine saw and wrote.
const (
	// syncedName is the merge base: a byte copy of the last vault file this
	// machine knows the other machines also had.
	syncedName = "vault.synced.json"
	// writtenName lists the SHA-256 (lowercase hex) of the last ownWritesKept
	// vault contents this machine wrote, newest first, one per line.
	writtenName   = "vault.written"
	ownWritesKept = 8
)

// fileHash is the hex SHA-256 of a whole file's content.
func fileHash(b []byte) string { return recordSum(b) }

// ownWrites returns the hashes listed in vault.written. A missing or
// unreadable list is empty.
func ownWrites() map[string]bool {
	set := map[string]bool{}
	p, err := localFile(writtenName)
	if err != nil {
		return set
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return set
	}
	for _, h := range strings.Fields(string(raw)) {
		set[h] = true
	}
	return set
}

// noteOwnWrite records data as a vault content this machine is writing.
func noteOwnWrite(data []byte) error {
	p, err := localFile(writtenName)
	if err != nil {
		return err
	}
	h := fileHash(data)
	lines := []string{h}
	if raw, err := os.ReadFile(p); err == nil {
		for _, old := range strings.Fields(string(raw)) {
			if len(lines) == ownWritesKept {
				break
			}
			if old != h {
				lines = append(lines, old)
			}
		}
	}
	return replaceFileLazy(p, []byte(strings.Join(lines, "\n")+"\n"))
}

// isConflictName reports whether name is a conflict copy, in the naming of a
// common sync tool, of the file stem+ext.
func isConflictName(name, stem, ext string) bool {
	switch {
	case strings.HasPrefix(name, stem+".sync-conflict-") && strings.HasSuffix(name, ext): // Syncthing
		return true
	case strings.HasPrefix(name, stem+" (") && strings.HasSuffix(name, ")"+ext) && strings.Contains(name, "conflicted copy"): // Dropbox, Nextcloud
		return true
	}
	for d := '2'; d <= '9'; d++ { // iCloud Drive
		if name == stem+" "+string(d)+ext {
			return true
		}
	}
	return false
}

// conflictCopies returns the conflict copies of vaultPath in its folder,
// sorted absolute paths. Only names are looked at, never contents. Names
// with control or invisible formatting characters are never a sync tool's
// and are skipped, so no caller prints an escape sequence.
func conflictCopies(vaultPath string) ([]string, error) {
	dir := filepath.Dir(vaultPath)
	entries, err := os.ReadDir(dir) // sorted by name
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	base := filepath.Base(vaultPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && isConflictName(e.Name(), stem, ext) && ValidateText(e.Name()) == nil {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out, nil
}

// newToBase reports whether raw, a vault file's content, is neither one this
// machine wrote nor the current merge base.
func newToBase(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	h := fileHash(raw)
	if ownWrites()[h] {
		return false
	}
	p, err := localFile(syncedName)
	if err != nil {
		return false
	}
	cur, err := os.ReadFile(p)
	return err != nil || fileHash(cur) != h
}

// refreshBase makes raw, the content of the vault file at vaultPath, the
// merge base when another machine wrote it and no conflict copy exists (with
// one, raw may be the other side of the conflict). Callers hold the write lock.
func refreshBase(raw []byte, vaultPath string) error {
	if !newToBase(raw) {
		return nil
	}
	copies, err := conflictCopies(vaultPath)
	if err != nil || len(copies) > 0 {
		return err
	}
	p, err := localFile(syncedName)
	if err != nil {
		return err
	}
	return replaceFile(p, raw, "")
}

// beforeVaultWrite runs before out replaces the vault file at p: a vault
// another machine wrote becomes the base first (best effort: a missed
// refresh only leaves an older base), then out is noted as an own write. An
// error aborts the save before anything changed.
func beforeVaultWrite(p string, out []byte) error {
	if cur, err := os.ReadFile(p); err == nil {
		_ = refreshBase(cur, p)
	}
	return noteOwnWrite(out)
}

// SyncCheck returns the conflict copies a sync tool left next to the vault
// (sorted absolute paths). When there are none and the vault file is not one
// this machine wrote, it records the file as the merge base
// (vault.synced.json). A missing vault yields nil, nil. It needs no session.
func SyncCheck() ([]string, error) {
	p, err := VaultPath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	copies, err := conflictCopies(p)
	if err != nil || len(copies) > 0 {
		return copies, err
	}
	if !newToBase(raw) {
		return nil, nil
	}
	release, err := lockVault()
	if err != nil {
		return nil, err
	}
	defer release()
	if raw, err = os.ReadFile(p); err != nil {
		return nil, err
	}
	return nil, refreshBase(raw, p)
}
