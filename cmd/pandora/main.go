// Command pandora is a terminal vault for secrets, kept in one encrypted file.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RafaSG13/Pandora/internal/cli"
	"github.com/RafaSG13/Pandora/internal/config"
	"github.com/RafaSG13/Pandora/internal/harden"
	"github.com/RafaSG13/Pandora/internal/store"
	"github.com/RafaSG13/Pandora/internal/tui"
)

func main() {
	harden.Process()
	if cli.IsAskpassProgram(os.Args[0]) {
		// "--" keeps a prompt that starts with "-" positional.
		os.Exit(cli.Run(append([]string{"askpass", "--"}, os.Args[1:]...), os.Stdin, os.Stdout, os.Stderr))
	}
	vault, rest, err := cli.VaultFlag(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "pandora: %v\n", err)
		os.Exit(2)
	}
	if len(rest) > 0 {
		os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	var opts []tui.Option
	if vault != "" { // refuse a typo here: the TUI would otherwise offer to create a vault in the default place
		s, _ := config.Load(os.Getenv)
		if err := s.UseVault(vault); err != nil {
			fmt.Fprintf(os.Stderr, "pandora: %v\n", err)
			os.Exit(2)
		}
		opts = append(opts, tui.WithVault(vault))
	}
	cli.ScrubSecretEnv()
	m := tui.New(opts...) // applies the vault; reads nothing but config and store.Exists
	if err := store.CheckOldData(); err != nil {
		fmt.Fprintf(os.Stderr, "pandora: %v\n", err)
		os.Exit(1)
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
