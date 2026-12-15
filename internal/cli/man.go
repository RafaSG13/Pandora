package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

// ManPages renders the manual pages from the command table, the same source as
// `pandora help` and the shell completions: "pandora.1" and one
// "pandora-COMMAND.1" per visible command. The output is deterministic (no
// date, no version) so the committed copies can be compared in a test.
func ManPages() map[string]string {
	cmds := visibleCommands()
	pages := map[string]string{"pandora.1": manMain(cmds)}
	for _, c := range cmds {
		pages["pandora-"+c.name+".1"] = manCommand(c)
	}
	return pages
}

// manName is the page file name for a command.
func manName(c command) string { return "pandora-" + c.name + ".1" }

// roff escapes text for a roff body line: backslashes and hyphens are
// literal, and a leading . or ' would start a request.
func roff(s string) string {
	s = strings.ReplaceAll(s, `\`, `\e`)
	s = strings.ReplaceAll(s, "-", `\-`)
	if strings.HasPrefix(s, ".") || strings.HasPrefix(s, "'") {
		s = `\&` + s
	}
	return s
}

func manHeader(name, summary string) string {
	return fmt.Sprintf(".TH %s 1 \"\" \"Pandora\" \"Pandora manual\"\n.SH NAME\n%s \\- %s\n", strings.ToUpper(name), roff(name), roff(summary))
}

// manArg names what a flag value or positional argument stands for.
func manArg(a argSpec, flagName string) string {
	switch a.kind {
	case argTitle:
		return "TITLE"
	case argCategory:
		return "CATEGORY"
	case argFile:
		return "FILE"
	case argChoice:
		return strings.Join(a.choices, "|")
	case argText:
		if flagName != "" {
			return strings.ToUpper(flagName)
		}
		return "ARG"
	}
	return ""
}

func manFlag(f flagSpec) string {
	var parts []string
	for _, n := range f.names {
		t := `\fB` + roff(flagToken(n)) + `\fR`
		if v := manArg(f.arg, f.names[len(f.names)-1]); v != "" {
			t += ` \fI` + roff(v) + `\fR`
		}
		parts = append(parts, t)
	}
	s := ".TP\n" + strings.Join(parts, ", ") + "\n" + roff(f.help)
	if f.repeat {
		s += " May be repeated."
	}
	return s + "\n"
}

func manSynopsis(c command) string {
	s := `\fBpandora\fR \fB` + roff(c.name) + `\fR`
	if len(c.flags) > 0 {
		s += " [\\fIOPTIONS\\fR]"
	}
	switch c.args.kind {
	case argNone:
	case argCommand:
		s += ` \fB\-\-\fR \fICOMMAND\fR [\fIARGS\fR...]`
	default:
		s += ` [\fI` + roff(manArg(c.args, "")) + `\fR`
		if c.variadic {
			s += "..."
		}
		s += "]"
	}
	return s + "\n"
}

func manCommand(c command) string {
	var b strings.Builder
	b.WriteString(manHeader("pandora-"+c.name, c.summary))
	b.WriteString(".SH SYNOPSIS\n" + manSynopsis(c))
	b.WriteString(".SH DESCRIPTION\n" + roff(c.summary) + ".\n")
	if len(c.aliases) > 0 {
		b.WriteString(".PP\nAlso accepted as: " + roff(strings.Join(c.aliases, ", ")) + ".\n")
	}
	if len(c.flags) > 0 {
		b.WriteString(".SH OPTIONS\n")
		for _, f := range c.flags {
			b.WriteString(manFlag(f))
		}
	}
	b.WriteString(".SH EXIT STATUS\n" + manExitStatus)
	b.WriteString(".SH SEE ALSO\n\\fBpandora\\fR(1)\n")
	return b.String()
}

const manExitStatus = `.TP
.B 0
Success.
.TP
.B 1
Runtime error, including a refused or cancelled confirmation.
.TP
.B 2
Usage error.
.TP
.B 3
Only from \fBpandora expiring\fR: something is expired or expiring.
`

func manMain(cmds []command) string {
	var b strings.Builder
	b.WriteString(manHeader("pandora", "terminal vault for secrets, kept in one encrypted file"))
	b.WriteString(`.SH SYNOPSIS
\fBpandora\fR [\fB\-\-vault\fR \fIFILE|PROFILE\fR]
.br
\fBpandora\fR [\fB\-\-vault\fR \fIFILE|PROFILE\fR] \fICOMMAND\fR [\fIOPTIONS\fR] [\fIARGS\fR]
.SH DESCRIPTION
Pandora keeps secrets in one vault file, encrypted with a master password. Without a command it opens the interactive interface; with a command it runs non\-interactively, which suits scripts and CI. Data goes to standard output; messages and errors go to standard error.
.PP
\fB\-\-vault\fR picks the vault for this run: a profile name from \fIconfig.json\fR or a vault file. It beats \fBPANDORA_VAULT\fR and the \fIvault_path\fR setting.
.SH COMMANDS
`)
	for _, c := range cmds {
		b.WriteString(".TP\n\\fBpandora\\-" + roff(c.name) + "\\fR(1)\n")
		b.WriteString(roff(c.summary) + ".\n")
	}
	b.WriteString(".SH EXIT STATUS\n" + manExitStatus)
	b.WriteString(`.SH ENVIRONMENT
.TP
.B PANDORA_MASTER_PASSWORD
Master password for commands run without a terminal. Other processes of your user may be able to read it.
.TP
.B PANDORA_PASSPHRASE
Passphrase for age exports and imports run without a terminal.
.TP
.B PANDORA_VAULT
Vault file to use (same as the \fIvault_path\fR setting).
.TP
.B PANDORA_LOCK_MINUTES
Idle lock of the interface in minutes; 0 disables it.
.TP
.B PANDORA_ASCII
Set to 1 to draw the interface with ASCII characters.
.TP
.B NO_COLOR
Disables colour.
.SH FILES
.TP
.I vault.json
The encrypted vault, in the \fIpandora\fR folder of the user configuration directory unless \fIvault_path\fR says otherwise.
.TP
.I config.json
Settings, in the same folder. See \fBpandora config path\fR.
.SH SEE ALSO
https://rafasg13.github.io/Pandora/
`)
	return b.String()
}

// cmdMan prints a manual page to stdout, for `pandora man | man -l -`.
func (a *app) cmdMan(args []string) error {
	fs := flag.NewFlagSet("man", flag.ContinueOnError)
	pos, err := a.parse("man", "man [COMMAND]", fs, args, 0, 1)
	if err != nil {
		return err
	}
	pages := ManPages()
	name := "pandora.1"
	if len(pos) == 1 {
		c, ok := lookup(pos[0])
		if !ok || c.hidden {
			return usageErrorf("man: unknown command %q", pos[0])
		}
		name = manName(c)
	}
	_, err = io.WriteString(a.out, pages[name])
	return err
}
