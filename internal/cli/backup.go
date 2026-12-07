package cli

import (
	"flag"
	"fmt"

	"github.com/RafaSG13/Pandora/internal/store"
)

// cmdBackup copies the vault file, already encrypted, to a timestamped file.
func (a *app) cmdBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	var dir string
	fs.StringVar(&dir, "o", "", "write to this `DIR` instead of the backups folder (no rotation there)")
	fs.StringVar(&dir, "output", "", "same as -o")
	if _, err := a.parse("backup", "backup [-o DIR]", fs, args, 0, 0); err != nil {
		return err
	}
	if err := a.unlock(); err != nil {
		return err
	}
	info, err := store.CreateBackup(dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Backup written: %s\n", info.Path)
	return nil
}
