package cli

import (
	"errors"
	"flag"
	"fmt"

	"github.com/RafaSG13/Pandora/internal/store"
)

// cmdDoctor checks vault.json and its backup with the master password. With
// --fix it restores a damaged vault.json from vault.json.bak.
func (a *app) cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	var fix, yes bool
	var from string
	fs.BoolVar(&fix, "fix", false, "repair: restore a damaged vault.json from vault.json.bak")
	fs.StringVar(&from, "from", "", "with --fix, restore this backup from the list instead of vault.json.bak")
	fs.BoolVar(&yes, "y", false, "with --fix, repair without asking")
	fs.BoolVar(&yes, "yes", false, "with --fix, repair without asking")
	if _, err := a.parse("doctor", "doctor [--fix [--from BACKUP]] [-y]", fs, args, 0, 0); err != nil {
		return err
	}
	if from != "" && !fix {
		return usageErrorf("doctor: --from needs --fix")
	}
	if err := a.checkVaultFiles(fix, yes, from); err != nil {
		return err
	}
	items, err := store.LoadMetadata()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "OK: the vault opens and holds %d secrets.\n", len(items))
	return nil
}

// checkVaultFiles verifies vault.json and vault.json.bak with the master
// password, prints what it found, restores the backup when fix allows it, and
// leaves the vault unlocked.
func (a *app) checkVaultFiles(fix, yes bool, from string) error {
	a.useVault()
	if err := store.CheckOldData(); err != nil {
		return err
	}
	p, err := store.VaultPath()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Vault file: %s\n", p)
	if !store.Exists() && !store.BackupExists() {
		return a.unlock() // no vault at all: like every other command
	}
	pw, rep, err := a.inspectWithPassword()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "vault.json: %s\n", describeFile(rep.Vault))
	fmt.Fprintf(a.out, "vault.json.bak: %s\n", describeFile(rep.Backup))
	backups, err := store.InspectBackups(pw)
	if err != nil {
		return err
	}
	if len(backups) > 0 {
		fmt.Fprintf(a.out, "Backups (%d, newest first):\n", len(backups))
		for _, b := range backups {
			fmt.Fprintf(a.out, "  %s: %s\n", b.Name, describeFile(b.FileReport))
		}
	}
	if from != "" {
		return a.restoreFromBackup(pw, from, backups, rep.Vault.Health, yes)
	}

	switch rep.Vault.Health {
	case store.FileOK:
		if rep.Backup.Health != store.FileOK && rep.Backup.Health != store.FileMissing {
			fmt.Fprintln(a.out, "The backup is not usable; the next change to the vault replaces it.")
		}
		return store.Unlock(pw)

	case store.FileNewer:
		return errors.New("vault.json was written by a newer Pandora; update Pandora (nothing was changed)")

	case store.FileOld:
		return store.ErrOldVault

	case store.FileWrongPassword:
		return errors.New("the master password does not open vault.json, so it is not restored from the backup (nothing was changed)")
	}

	// vault.json is missing or damaged.
	if rep.Backup.Health != store.FileOK {
		for _, b := range backups {
			if b.Health == store.FileOK {
				return &exitError{code: exitRuntime, msg: fmt.Sprintf("vault.json cannot be repaired from vault.json.bak, but %s is usable; run 'pandora doctor --fix --from %s'", b.Name, b.Name)}
			}
		}
		return &exitError{code: exitRuntime, msg: "vault.json cannot be repaired: there is no usable vault.json.bak. If you have a backup made with 'pandora export --values', import it into a new vault"}
	}
	if !fix {
		return &exitError{code: exitRuntime, msg: "vault.json is damaged but vault.json.bak is usable; run 'pandora doctor --fix' to restore it"}
	}
	question := fmt.Sprintf("Replace vault.json with vault.json.bak (%d secrets, saved %s)? Changes made after that are lost.", rep.Backup.Entries, rep.Backup.Modified.Format("2006-01-02 15:04"))
	if err := a.requireConfirmation(yes, question); err != nil {
		return err
	}
	if err := store.RestoreVaultBackup(pw); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Restored vault.json from vault.json.bak (%d secrets). A damaged file, if there was one, is kept as vault.json.corrupt.\n", rep.Backup.Entries)
	return store.Unlock(pw)
}

// restoreFromBackup replaces the vault with the timestamped backup name. A
// healthy vault is kept as a new backup first, a damaged one as
// vault.json.corrupt, so no current data is lost.
func (a *app) restoreFromBackup(pw, name string, backups []store.BackupReport, vault store.FileHealth, yes bool) error {
	var chosen *store.BackupReport
	for i := range backups {
		if backups[i].Name == name {
			chosen = &backups[i]
		}
	}
	if chosen == nil {
		return fmt.Errorf("%w: %s (doctor lists the backups)", store.ErrBackupNotFound, name)
	}
	if chosen.Health != store.FileOK {
		return fmt.Errorf("%s cannot be restored: %s", name, describeFile(chosen.FileReport))
	}
	question := fmt.Sprintf("Replace vault.json with %s (%d secrets, saved %s)? Changes made after that are lost", name, chosen.Entries, chosen.FileReport.Modified.Format("2006-01-02 15:04"))
	if vault == store.FileOK {
		question += "; the current vault is kept as a new backup."
	} else {
		question += "."
	}
	if err := a.requireConfirmation(yes, question); err != nil {
		return err
	}
	if err := store.RestoreBackup(pw, name); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Restored vault.json from %s (%d secrets).\n", name, chosen.Entries)
	return store.Unlock(pw)
}

// describeFile words a FileReport for the doctor output.
func describeFile(r store.FileReport) string {
	switch r.Health {
	case store.FileOK:
		return fmt.Sprintf("OK (%d secrets, saved %s)", r.Entries, r.Modified.Format("2006-01-02 15:04"))
	case store.FileMissing:
		return "missing"
	case store.FileNewer:
		return fmt.Sprintf("written by a newer Pandora (%v)", r.Err)
	case store.FileWrongPassword:
		return "does not open with this password"
	case store.FileOld:
		return "made by Pandora 0.7 or earlier (not readable by this version)"
	default:
		return fmt.Sprintf("DAMAGED (%v)", r.Err)
	}
}

// inspectWithPassword asks for the master password like unlock does (the
// environment variable, or up to three prompts on a terminal) but checks it
// against both vault files, so it also works when vault.json is damaged. A
// password is accepted when either file opens with it.
func (a *app) inspectWithPassword() (string, store.VaultReport, error) {
	accepted := func(r store.VaultReport) bool {
		return r.Vault.Health == store.FileOK || r.Backup.Health == store.FileOK
	}
	// Wrong only when some file could have tested the password and none opened.
	wrong := func(r store.VaultReport) bool {
		return !accepted(r) && (r.Vault.Health == store.FileWrongPassword || r.Backup.Health == store.FileWrongPassword)
	}

	if pw := a.getenv(masterEnv); pw != "" {
		a.warnEnv(masterEnv)
		rep, err := store.InspectVault(pw)
		switch {
		case err != nil:
			return "", rep, err
		case wrong(rep):
			return "", rep, fmt.Errorf("wrong master password in %s", masterEnv)
		}
		return pw, rep, nil
	}
	if !a.isTTY() {
		return "", store.VaultReport{}, fmt.Errorf("no master password: set %s or run in a terminal", masterEnv)
	}
	for attempt := 1; attempt <= maxPasswordAttempts; attempt++ {
		pw, err := a.readHidden("Master password: ")
		if err != nil {
			return "", store.VaultReport{}, err
		}
		rep, err := store.InspectVault(pw)
		if err != nil {
			return "", rep, err
		}
		if !wrong(rep) {
			return pw, rep, nil
		}
		if attempt < maxPasswordAttempts {
			fmt.Fprintln(a.err, "Wrong password, try again.")
		}
	}
	return "", store.VaultReport{}, errors.New("wrong master password")
}
