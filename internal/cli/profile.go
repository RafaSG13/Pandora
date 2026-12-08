package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"text/tabwriter"

	"github.com/RafaSG13/Pandora/internal/store"
)

// profileRow is one `profile list --json` entry.
type profileRow struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Active bool   `json:"active"`
}

// cmdProfile lists the profiles of config.json. It never unlocks the vault.
func (a *app) cmdProfile(args []string) error {
	const usage = "profile list [--json]"
	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON instead of a table")
	pos, err := a.parse("profile", usage, fs, args, 1, 1)
	if err != nil {
		return err
	}
	if pos[0] != "list" {
		return usageErrorf("profile: unknown action %q: use list", pos[0])
	}
	a.useVault()
	cfg := a.loadConfig()
	current, _ := store.VaultPath()

	rows := make([]profileRow, 0, len(cfg.Profiles))
	for _, name := range cfg.ProfileNames() {
		p := cfg.Profiles[name]
		resolved, err := store.ResolvePath(p)
		if err != nil {
			resolved = p
		}
		rows = append(rows, profileRow{Name: name, Path: p, Active: resolved == current})
	}
	if *asJSON {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(a.err, `No profiles. Add a "profiles" object to config.json, e.g. {"profiles": {"work": "~/Sync/work.json"}}; 'pandora config path' prints where it lives.`)
		return nil
	}
	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PROFILE\tVAULT\tIN USE")
	for _, r := range rows {
		use := ""
		if r.Active {
			use = "*"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Name, r.Path, use)
	}
	return tw.Flush()
}
