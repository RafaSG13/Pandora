package tui

import (
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// glyphSet is every non-letter symbol the UI draws, so a terminal without
// UTF-8 (or PANDORA_ASCII=1) can get a plain-ASCII look.
type glyphSet struct {
	ascii bool

	dot, mask, ellipsis, rule, sep string // list dot, masked-value char, "…", "─", "·"
	lock, unlock, clock            string
	marker, logo                   string // focused-field bar, header logo
	barFull, barEmpty              string // countdown bars
	thumb, track                   string // list scrollbar
	border                         lipgloss.Border
	spinner                        spinner.Spinner
}

// detectASCII reports whether the environment asks for ASCII output:
// PANDORA_ASCII=1, TERM=linux or TERM=dumb, or a locale that is set but not UTF-8.
func detectASCII(getenv func(string) string) bool {
	if getenv("PANDORA_ASCII") == "1" {
		return true
	}
	if t := getenv("TERM"); t == "linux" || t == "dumb" { // the Linux console font lacks most glyphs
		return true
	}
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := getenv(name); v != "" {
			l := strings.ToLower(v)
			return !strings.Contains(l, "utf-8") && !strings.Contains(l, "utf8")
		}
	}
	return false
}

func newGlyphs(ascii bool) glyphSet {
	if ascii {
		return glyphSet{
			ascii: true,
			dot:   "*", mask: "*", ellipsis: "...", rule: "-", sep: "-",
			lock: "[x]", unlock: "[ ]", clock: "~",
			marker: ">", logo: "#",
			barFull: "#", barEmpty: "-",
			thumb: "#", track: "|",
			border: lipgloss.Border{
				Top: "-", Bottom: "-", Left: "|", Right: "|",
				TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+",
			},
			spinner: spinner.Line,
		}
	}
	return glyphSet{
		dot: "●", mask: "•", ellipsis: "…", rule: "─", sep: "·",
		lock: "🔒", unlock: "🔓", clock: "◷",
		marker: "▌", logo: "◆",
		barFull: "█", barEmpty: "░",
		thumb: "┃", track: "┆",
		border:  lipgloss.RoundedBorder(),
		spinner: spinner.Dot,
	}
}

// g is the active glyph set.
var g = newGlyphs(detectASCII(os.Getenv))

// useGlyphs switches the active glyph set, including the borders baked into
// the shared pane styles.
func useGlyphs(ascii bool) {
	g = newGlyphs(ascii)
	paneStyle = paneStyle.Border(g.border)
	modalStyle = modalStyle.Border(g.border)
}

// detectNoColor reports whether the environment asks for output without
// colour: NO_COLOR set to anything non-empty (https://no-color.org), or a
// dumb terminal.
func detectNoColor(getenv func(string) string) bool {
	return getenv("NO_COLOR") != "" || getenv("TERM") == "dumb"
}

// noColor is true when the UI draws no colour at all; see applyColorMode.
var noColor = detectNoColor(os.Getenv)

// applyColorMode switches the whole UI to colourless output when off is
// true. lipgloss already picks the Ascii profile for NO_COLOR, but not for
// TERM=dumb together with COLORTERM, so it is forced here. The Ascii profile
// drops every escape code, bold and reverse video included, which is why the
// selected row also carries a marker (see rowDelegate.Render). The dark
// background is assumed so no terminal query is sent just to pick colours
// that are never drawn.
func applyColorMode(off bool) {
	noColor = off
	if off {
		lipgloss.SetColorProfile(termenv.Ascii)
		lipgloss.SetHasDarkBackground(true)
	}
}

// applyBackground fixes whether colours are chosen for a dark or light
// background. "auto" asks the terminal here, before Bubble Tea owns stdin:
// lipgloss caches the answer, and a query made later, during the first View,
// never sees the reply (Bubble Tea's reader takes it) and waits termenv's full
// 5 s timeout. "light" and "dark" skip the query, which is the way out on a
// terminal that answers nothing. No-op when colour is off (applyColorMode
// already fixed it).
func applyBackground(setting string) {
	if noColor {
		return
	}
	switch setting {
	case "light":
		lipgloss.SetHasDarkBackground(false)
	case "dark":
		lipgloss.SetHasDarkBackground(true)
	default:
		lipgloss.HasDarkBackground() // resolves and caches the answer
	}
}
