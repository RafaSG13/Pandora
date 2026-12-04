package cli

import (
	"flag"
	"fmt"
	"math"

	"github.com/RafaSG13/Pandora/internal/store"
)

// cmdMerge merges vault files into the vault (by default the conflict copies
// a sync tool left next to it) or, with --into, into another vault file, which
// makes it usable as a git merge driver. A refusal changes nothing.
func (a *app) cmdMerge(args []string) error {
	const usage = "merge [--base FILE] [--into FILE] [OTHER...]"
	fs := flag.NewFlagSet("merge", flag.ContinueOnError)
	base := fs.String("base", "", "common ancestor file (default: the last synced vault; none with --into)")
	into := fs.String("into", "", "vault file to merge into and rewrite (default: the vault)")
	pos, err := a.parse("merge", usage, fs, args, 0, math.MaxInt)
	if err != nil {
		return err
	}
	a.useVault()
	var res store.MergeResult
	target := *into
	if *into == "" {
		if target, err = store.VaultPath(); err != nil {
			return err
		}
		if !store.Exists() {
			return fmt.Errorf("no vault at %s to merge into", target)
		}
		a.skipSyncWarning = true
		if err := a.unlock(); err != nil {
			return err
		}
		if len(pos) == 0 {
			copies, err := store.SyncCheck()
			if err != nil {
				return err
			}
			if len(copies) == 0 {
				fmt.Fprintln(a.out, "No sync conflict copies next to the vault.")
				return nil
			}
			pos = copies
		}
		if res, err = store.MergeIntoVault(*base, pos); err != nil {
			return err
		}
		if res.Changed {
			a.audit("merge", "")
		}
	} else {
		if len(pos) == 0 {
			return usageErrorf("merge: --into needs at least one OTHER file")
		}
		err := a.withPassword(func(pw string) error {
			var err error
			res, err = store.MergeFile(pw, *into, *base, pos)
			return err
		})
		if err != nil {
			return err
		}
	}
	a.printMerge(res, len(pos), target)
	return nil
}

// printMerge reports a merge on stdout (titles only, never values) and what
// it could not clean up on stderr.
func (a *app) printMerge(res store.MergeResult, files int, target string) {
	if res.Changed {
		what := "files"
		if files == 1 {
			what = "file"
		}
		fmt.Fprintf(a.out, "Merged %d %s into %s.\n", files, what, target)
	} else {
		fmt.Fprintf(a.out, "Nothing to change in %s.\n", target)
	}
	for _, n := range res.Notes {
		switch n.Kind {
		case store.MergeConflict:
			fmt.Fprintf(a.out, "  conflict: %q changed on both sides; kept the newer change, the other value is its newest previous value\n", n.Title)
		case store.MergeKeptEdited:
			fmt.Fprintf(a.out, "  kept: %q was deleted on one side and changed on the other\n", n.Title)
		case store.MergeRenamed:
			fmt.Fprintf(a.out, "  renamed: %q was added on both sides; the merged-in one is now %q\n", n.From, n.Title)
		case store.MergeMayHaveReturned:
			fmt.Fprintf(a.out, "  kept: %q is only on one side (no merge base: it may be a deleted secret coming back)\n", n.Title)
		}
	}
	if res.NoBase {
		fmt.Fprintln(a.out, "  no merge base: deletions since the last sync could not be detected")
	}
	if res.OtherPassword {
		fmt.Fprintln(a.out, "  the vault now uses the master password of the merged-in file")
	}
	if res.KeptPassword {
		fmt.Fprintln(a.out, "  the files had different master passwords; the vault keeps the one you entered")
	}
	for _, l := range res.Leftover {
		fmt.Fprintf(a.err, "pandora: warning: could not delete %s; delete it by hand\n", l)
	}
}
