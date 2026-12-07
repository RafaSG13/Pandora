package cli

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/RafaSG13/Pandora/internal/store"
)

// maxPasswordAttempts is how many times a password prompt is repeated.
const maxPasswordAttempts = 3

var errPasswordMismatch = errors.New("passwords do not match")

// warnEnv prints, once per process, that a secret was taken from the
// environment, where other processes of the same user may read it.
func (a *app) warnEnv(name string) {
	if a.warnedEnv[name] {
		return
	}
	if a.warnedEnv == nil {
		a.warnedEnv = map[string]bool{}
	}
	a.warnedEnv[name] = true
	what := "passphrase"
	if name == masterEnv {
		what = "master password"
	}
	fmt.Fprintf(a.err, "pandora: warning: %s read from %s; other processes of your user may be able to read it\n", what, name)
}

// unlock makes the vault usable: it points the store at the configured vault
// file (vault_path), asks for the master password (or reads it
// from PANDORA_MASTER_PASSWORD when there is no terminal) and, on the very
// first run, creates the vault. Data from Pandora 0.7 or earlier is refused
// with the steps to carry it over. It is a no-op when the vault is already
// unlocked. Once the vault is open it applies the settings that store
// behaviour depends on (history depth, audit log) from config.json.
func (a *app) unlock() error {
	a.useVault()
	if !store.IsUnlocked() {
		if err := store.CheckOldData(); err != nil {
			return err
		}
		var err error
		if store.Exists() {
			err = a.withPassword(store.Unlock)
		} else {
			err = a.createVault()
		}
		if err != nil {
			return err
		}
		if !a.skipSyncWarning {
			a.warnConflictCopies()
		}
	}
	cfg := a.loadConfig()
	store.SetHistoryDepth(cfg.HistoryDepth)
	store.SetAuditEnabled(cfg.AuditLog)
	store.SetBackups(cfg.BackupsKeep, cfg.BackupsAuto)
	return nil
}

// warnConflictCopies tells on stderr about conflict copies a sync tool left
// next to the vault (store.SyncCheck, which also records the merge base).
func (a *app) warnConflictCopies() {
	copies, err := store.SyncCheck()
	if err != nil {
		fmt.Fprintf(a.err, "pandora: warning: could not check for sync conflict copies: %v\n", err)
		return
	}
	if len(copies) == 0 {
		return
	}
	names := make([]string, len(copies))
	for i, c := range copies {
		names[i] = filepath.Base(c)
	}
	what := "copies"
	if len(copies) == 1 {
		what = "copy"
	}
	fmt.Fprintf(a.err, "pandora: warning: a sync tool left %d conflict %s of the vault (%s); run 'pandora merge' to merge them\n", len(copies), what, strings.Join(names, ", "))
}

// withPassword runs try with the master password from PANDORA_MASTER_PASSWORD
// or, on a terminal, with up to maxPasswordAttempts typed ones while try
// returns store.ErrWrongPassword.
func (a *app) withPassword(try func(pw string) error) error {
	if pw := a.getenv(masterEnv); pw != "" {
		a.warnEnv(masterEnv)
		if err := try(pw); errors.Is(err, store.ErrWrongPassword) {
			return fmt.Errorf("wrong master password in %s", masterEnv)
		} else if err != nil {
			return err
		}
		return nil
	}
	if !a.isTTY() {
		return fmt.Errorf("no master password: set %s or run in a terminal", masterEnv)
	}
	for attempt := 1; attempt <= maxPasswordAttempts; attempt++ {
		pw, err := a.readHidden("Master password: ")
		if err != nil {
			return err
		}
		err = try(pw)
		if err == nil {
			return nil
		}
		if !errors.Is(err, store.ErrWrongPassword) {
			return err
		}
		if attempt < maxPasswordAttempts {
			fmt.Fprintln(a.err, "Wrong password, try again.")
		}
	}
	return errors.New("wrong master password")
}

// newPassword asks for a new password twice on the terminal.
func (a *app) newPassword(prompt string) (string, error) {
	pw, err := a.readHidden(prompt)
	if err != nil {
		return "", err
	}
	again, err := a.readHidden("Confirm: ")
	if err != nil {
		return "", err
	}
	if pw != again {
		return "", errPasswordMismatch
	}
	return pw, nil
}

func (a *app) createVault() error {
	if !a.isTTY() {
		return errors.New("no vault yet: run pandora in a terminal to create one")
	}
	fmt.Fprintln(a.err, "Choose a password you will remember: it cannot be recovered. 'pandora export --values' makes a backup.")
	for attempt := 1; attempt <= maxPasswordAttempts; attempt++ {
		pw, err := a.newPassword("New master password: ")
		if err == nil {
			err = store.Create(pw)
		}
		switch {
		case err == nil:
			return nil
		case errors.Is(err, store.ErrPasswordTooShort), errors.Is(err, errPasswordMismatch):
			fmt.Fprintf(a.err, "%v\n", err)
		default:
			return err
		}
	}
	return errors.New("too many invalid attempts")
}

// cmdPasswd changes the master password. By default the data key stays the
// same and only its wrapping changes; with --rotate-key a fresh data key
// replaces it and every secret is sealed again, which also locks out anyone
// holding an old copy of vault.json and its old password.
func (a *app) cmdPasswd(args []string) error {
	fs := flag.NewFlagSet("passwd", flag.ContinueOnError)
	rotate := fs.Bool("rotate-key", false, "also replace the data key and re-encrypt every value")
	if _, err := a.parse("passwd", "passwd [--rotate-key]", fs, args, 0, 0); err != nil {
		return err
	}
	if !a.isTTY() {
		return errors.New("passwd needs a terminal")
	}
	a.useVault()
	if !store.Exists() {
		return errors.New("no vault yet: run pandora once to create one")
	}
	cfg := a.loadConfig()
	store.SetBackups(cfg.BackupsKeep, cfg.BackupsAuto)
	old, err := a.readHidden("Current master password: ")
	if err != nil {
		return err
	}
	pw, err := a.newPassword("New master password: ")
	if err != nil {
		return err
	}
	var shareKey string
	if *rotate {
		shareKey, err = store.RotateKey(old, pw)
	} else {
		err = store.ChangePassword(old, pw)
	}
	var cleanup *store.PasswordCleanupError
	if errors.As(err, &cleanup) {
		fmt.Fprintf(a.err, "pandora: warning: %v\n", cleanup)
	} else if err != nil {
		return err
	}
	if *rotate {
		fmt.Fprintln(a.err, "Master password changed and data key rotated.")
	} else {
		fmt.Fprintln(a.err, "Master password changed.")
	}
	if shareKey != "" {
		fmt.Fprintf(a.err, "Share key replaced. New fingerprint: %s\nPeers must remove this vault and add it again: run 'pandora id' and send them the new key.\n", store.Fingerprint(shareKey))
	}
	return nil
}
