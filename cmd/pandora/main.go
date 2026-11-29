// Command pandora is a terminal vault for secrets, kept in one encrypted file.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RafaSG13/Pandora/internal/cli"
	"github.com/RafaSG13/Pandora/internal/harden"
	"github.com/RafaSG13/Pandora/internal/store"
	"github.com/RafaSG13/Pandora/internal/tui"
)

func main() {
	harden.Process()
	if len(os.Args) > 1 {
		os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	cli.ScrubSecretEnv()
	if err := store.CheckOldData(); err != nil {
		fmt.Fprintf(os.Stderr, "pandora: %v\n", err)
		os.Exit(1)
	}
	if _, err := tea.NewProgram(tui.New(), tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
