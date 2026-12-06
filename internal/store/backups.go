package store

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync/atomic"
	"time"
)

// Timestamped backups: byte copies of vault.json, already encrypted, kept in
// the "backups" folder of the local config directory (never next to a synced
// vault). vault.json.bak stays the one-step undo of the last save; these are
// the longer history. Every backup is sealed under the keys in force when it
// was made, so a password change or key rotation deletes them all
// (purgeBackupsLocked): otherwise they would keep the old password working.

const (
	backupsDirName = "backups"
	// DefaultBackupsKeep is how many timestamped backups are kept unless
	// SetBackups says otherwise.
	DefaultBackupsKeep = 10
	// MaxBackupsKeep is the largest number SetBackups accepts.
	MaxBackupsKeep = 100
	backupStamp    = "20060102T150405.000Z"
)

var backupNameRE = regexp.MustCompile(`^vault-\d{8}T\d{6}\.\d{3}Z\.json$`)

var (
	backupsKeep atomic.Int32
	backupsAuto atomic.Bool
)

func init() { backupsKeep.Store(DefaultBackupsKeep) }

// SetBackups sets how many timestamped backups to keep (at least 1) and
// whether the store makes one by itself before a change that is hard to undo:
// an import that replaces secrets and a merge. Callers set it once from the
// config file. The defaults are DefaultBackupsKeep and off.
func SetBackups(keep int, auto bool) {
	backupsKeep.Store(int32(min(max(keep, 1), MaxBackupsKeep)))
	backupsAuto.Store(auto)
}

// ErrBackupNotFound means no backup has the requested name.
var ErrBackupNotFound = errors.New("backup not found")

// BackupInfo describes one backup file.
type BackupInfo struct {
	Name     string // file name, as listed and accepted by RestoreBackup
	Path     string // absolute path
	Modified time.Time
}

// BackupReport is a backup together with what opening it with a password found.
type BackupReport struct {
	BackupInfo
	FileReport
}

func backupsDir() (string, error) { return localFile(backupsDirName) }

// listBackupsIn returns the backups in dir, newest first. A missing folder
// holds none.
func listBackupsIn(dir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out []BackupInfo
	for _, e := range entries {
		if !e.Type().IsRegular() || !backupNameRE.MatchString(e.Name()) {
			continue
		}
		info := BackupInfo{Name: e.Name(), Path: filepath.Join(dir, e.Name())}
		if fi, err := e.Info(); err == nil {
			info.Modified = fi.ModTime()
		}
		out = append(out, info)
	}
	// The stamp in the name sorts chronologically.
	slices.SortFunc(out, func(a, b BackupInfo) int { return cmp.Compare(b.Name, a.Name) })
	return out, nil
}

// ListBackups returns the timestamped backups, newest first. It needs no
// session.
func ListBackups() ([]BackupInfo, error) {
	dir, err := backupsDir()
	if err != nil {
		return nil, err
	}
	return listBackupsIn(dir)
}

// InspectBackups opens every timestamped backup with password and reports
// what it found, newest first, without changing anything. Argon2 runs once
// per backup that parses.
func InspectBackups(password string) ([]BackupReport, error) {
	list, err := ListBackups()
	if err != nil {
		return nil, err
	}
	out := make([]BackupReport, 0, len(list))
	for _, b := range list {
		raw, err := os.ReadFile(b.Path)
		if err != nil {
			return nil, err
		}
		rep := inspectBytes(raw, password)
		rep.Modified = b.Modified
		out = append(out, BackupReport{BackupInfo: b, FileReport: rep})
	}
	return out, nil
}

// CreateBackup copies the vault file, after checking that it opens with the
// session key, to a new timestamped file. dir "" means the backups folder next
// to the local config files: an identical copy of the newest backup is not
// repeated, and the oldest ones beyond the number SetBackups keeps are deleted.
// Another dir receives the copy as it is, with no rotation.
func CreateBackup(dir string) (BackupInfo, error) {
	release, err := lockVault()
	if err != nil {
		return BackupInfo{}, err
	}
	defer release()
	if _, err := loadRecords(); err != nil {
		return BackupInfo{}, err
	}
	if dir == "" {
		return snapshotLocked("")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return BackupInfo{}, err
	}
	return writeBackup(abs, nil)
}

// autoBackupLocked makes a backup when SetBackups turned them on. Callers hold
// the write lock and have already opened the vault.
func autoBackupLocked() error {
	if !backupsAuto.Load() {
		return nil
	}
	if _, err := snapshotLocked(""); err != nil {
		return fmt.Errorf("making a backup before the change: %w", err)
	}
	return nil
}

// snapshotLocked copies the vault file into the backups folder and prunes it.
// protect names a backup that pruning must keep.
func snapshotLocked(protect string) (BackupInfo, error) {
	dir, err := backupsDir()
	if err != nil {
		return BackupInfo{}, err
	}
	p, err := VaultPath()
	if err != nil {
		return BackupInfo{}, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return BackupInfo{}, err
	}
	existing, err := listBackupsIn(dir)
	if err != nil {
		return BackupInfo{}, err
	}
	if len(existing) > 0 {
		if last, err := os.ReadFile(existing[0].Path); err == nil && bytes.Equal(last, raw) {
			return existing[0], nil
		}
	}
	info, err := writeBackup(dir, raw)
	if err != nil {
		return BackupInfo{}, err
	}
	return info, pruneBackups(dir, int(backupsKeep.Load()), protect)
}

// writeBackup writes a vault copy as a new timestamped file in dir. raw nil
// reads the vault file.
func writeBackup(dir string, raw []byte) (BackupInfo, error) {
	if raw == nil {
		p, err := VaultPath()
		if err != nil {
			return BackupInfo{}, err
		}
		if raw, err = os.ReadFile(p); err != nil {
			return BackupInfo{}, err
		}
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	for {
		name := "vault-" + at.Format(backupStamp) + ".json"
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if err := replaceFile(path, raw, ""); err != nil {
				return BackupInfo{}, err
			}
			return BackupInfo{Name: name, Path: path, Modified: at}, nil
		} else if err != nil {
			return BackupInfo{}, err
		}
		at = at.Add(time.Millisecond)
	}
}

// pruneBackups deletes the oldest backups in dir beyond keep, never protect.
func pruneBackups(dir string, keep int, protect string) error {
	list, err := listBackupsIn(dir)
	if err != nil {
		return err
	}
	var errs []error
	for i := len(list) - 1; i >= keep; i-- {
		if list[i].Name == protect {
			continue
		}
		if err := os.Remove(list[i].Path); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// purgeBackupsLocked deletes every timestamped backup. A password change or
// key rotation calls it: the backups are sealed under the old wrapping.
func purgeBackupsLocked() error {
	dir, err := backupsDir()
	if err != nil {
		return err
	}
	return pruneBackups(dir, 0, "")
}

// refreshBackupsLocked runs after the keys or the password changed: it deletes
// the timestamped backups, which still hold the old ones, and makes a first
// one of the new vault when SetBackups turned backups on. It returns what it
// could not do.
func refreshBackupsLocked() []string {
	var problems []string
	if err := purgeBackupsLocked(); err != nil {
		problems = append(problems, "old backups in the backups folder: "+err.Error())
	}
	if err := autoBackupLocked(); err != nil {
		problems = append(problems, err.Error())
	}
	return problems
}

// RestoreBackup makes the timestamped backup name the vault. It only acts
// when password opens the backup and the backup is fully readable. The vault
// being replaced is first copied to a new backup when it is healthy, or kept
// as vault.json.corrupt when it is damaged, so nothing is lost; a vault that a
// newer version wrote, or that password does not open, is refused. The
// backup restored stays, however many are kept. Changes made after the backup
// was taken are lost.
func RestoreBackup(password, name string) error {
	if !backupNameRE.MatchString(name) {
		return fmt.Errorf("%w: %q is not a backup name", ErrBackupNotFound, name)
	}
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	dir, err := backupsDir()
	if err != nil {
		return err
	}
	p, err := VaultPath()
	if err != nil {
		return err
	}
	corrupt, err := localFile(corruptName)
	if err != nil {
		return err
	}
	bak, err := os.ReadFile(filepath.Join(dir, name))
	if os.IsNotExist(err) {
		return fmt.Errorf("%w: %s", ErrBackupNotFound, name)
	} else if err != nil {
		return err
	}
	cur, err := os.ReadFile(p)
	hasCurrent := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	switch b := inspectBytes(bak, password); b.Health {
	case FileOK:
	case FileWrongPassword:
		return ErrWrongPassword
	default:
		return fmt.Errorf("%w: %v", ErrNoUsableBackup, b.Err)
	}
	if hasCurrent {
		switch v := inspectBytes(cur, password); v.Health {
		case FileOK:
			if _, err := snapshotLocked(name); err != nil {
				return fmt.Errorf("keeping the current vault: %w", err)
			}
		case FileCorrupt:
			if err := replaceFile(corrupt, cur, ""); err != nil {
				return fmt.Errorf("keeping the damaged file: %w", err)
			}
		default:
			return fmt.Errorf("%w: %v", ErrRestoreRefused, v.Err)
		}
	}
	if err := noteOwnWrite(bak); err != nil {
		return err
	}
	return replaceFile(p, bak, "")
}
