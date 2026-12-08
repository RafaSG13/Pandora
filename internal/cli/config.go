package cli

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/RafaSG13/Pandora/internal/config"
	"github.com/RafaSG13/Pandora/internal/store"
)

// loadConfig reads config.json merged with the environment, once per process.
// Problems in the file are reported on stderr and never change the exit code.
func (a *app) loadConfig() config.Settings {
	if a.cfg == nil {
		s, warns := config.Load(a.getenv)
		for _, w := range warns {
			fmt.Fprintf(a.err, "pandora: warning: %s\n", w)
		}
		if a.vaultArg != "" { // --vault beats the environment and the file
			a.vaultErr = s.UseVault(a.vaultArg)
		}
		a.cfg = &s
	}
	return *a.cfg
}

// useVault points the store at the vault chosen by --vault, PANDORA_VAULT or
// vault_path (in that order), and at the side files of its profile, if any.
// Every command reaches the vault through unlock, checkVaultFiles, cmdPasswd or
// cmdComplete, and each calls it first.
func (a *app) useVault() {
	cfg := a.loadConfig()
	store.SetVaultPath(cfg.VaultPath)
	store.SetProfile(cfg.Profile)
}

// VaultFlag splits a leading global --vault VALUE (or --vault=VALUE) off args.
// It returns the value ("" when absent) and the rest, which starts with the
// command, if any.
func VaultFlag(args []string) (vault string, rest []string, err error) {
	for len(args) > 0 {
		switch a := args[0]; {
		case a == "--vault":
			if len(args) < 2 {
				return "", nil, errors.New("--vault needs a profile name or a vault file")
			}
			vault, args = args[1], args[2:]
		case strings.HasPrefix(a, "--vault="):
			vault, args = strings.TrimPrefix(a, "--vault="), args[1:]
		default:
			return vault, args, nil
		}
		if vault == "" {
			return "", nil, errors.New("--vault needs a profile name or a vault file")
		}
	}
	return vault, args, nil
}

// cmdConfig shows where the config file lives or what is in effect. It is
// read-only: the file is edited by hand. It does not unlock the vault.
func (a *app) cmdConfig(args []string) error {
	const usage = "config path | config get [KEY]"
	pos, err := a.parse("config", usage, flag.NewFlagSet("config", flag.ContinueOnError), args, 1, 2)
	if err != nil {
		return err
	}

	switch pos[0] {
	case "path":
		if len(pos) != 1 {
			return usageErrorf("config: path takes no argument")
		}
		path, err := config.Path()
		if err != nil {
			return fmt.Errorf("locating the config file: %w", err)
		}
		_, err = fmt.Fprintln(a.out, path)
		return err

	case "get":
		s := a.loadConfig()
		if len(pos) == 2 {
			v, ok := s.Get(pos[1])
			if !ok {
				return usageErrorf("config: unknown key %q (valid: %s)", pos[1], strings.Join(config.Keys, ", "))
			}
			_, err := fmt.Fprintln(a.out, v)
			return err
		}
		var b strings.Builder
		for _, k := range config.Keys {
			v, _ := s.Get(k)
			fmt.Fprintf(&b, "%s = %s\n", k, v)
		}
		_, err := fmt.Fprint(a.out, b.String())
		return err
	}
	return usageErrorf("config: unknown subcommand %q (valid: path, get)", pos[0])
}
