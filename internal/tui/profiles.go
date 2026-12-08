package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RafaSG13/Pandora/internal/store"
)

// The profile switcher (modeProfiles) lists the profiles of config.json.
// Choosing one locks everything, points the store at that vault and asks for
// its master password; nothing of the previous vault stays in the model.

type profileState struct {
	names  []string
	cursor int
}

// openProfiles shows the switcher, or says how to add profiles.
func (m *model) openProfiles() {
	names := m.cfg.ProfileNames()
	if len(names) == 0 {
		m.notify(`No profiles: add a "profiles" object to config.json`, false)
		return
	}
	m.profiles, m.mode = profileState{names: names, cursor: max(0, slices.Index(names, m.profile))}, modeProfiles
}

// switchProfile locks the vault in use and makes name's vault the one to
// unlock (or to create, when the file does not exist yet).
func (m *model) switchProfile(name string) {
	m.lock()
	m.cfg.VaultPath, m.cfg.Profile = m.cfg.Profiles[name], name
	store.SetVaultPath(m.cfg.VaultPath)
	store.SetProfile(name)
	m.profile = name
	switch {
	case store.CheckOldData() != nil:
		m.unlockErr = store.CheckOldData().Error()
	case !store.Exists():
		m.mode = modeSetup
	}
	m.focusPassword(0)
}

func (m model) updateProfiles(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if key == "esc" || key == "q" || m.keys.action(key) == "profile" {
		m.profiles, m.mode = profileState{}, modeBrowse
		return m, nil
	}
	p := &m.profiles
	last := len(p.names) - 1
	switch key {
	case "up", "k":
		p.cursor--
	case "down", "j":
		p.cursor++
	case "home", "g":
		p.cursor = 0
	case "end", "G":
		p.cursor = last
	case "enter":
		if p.cursor < 0 || p.cursor > last {
			return m, nil
		}
		name := p.names[p.cursor]
		m.profiles = profileState{}
		if name == m.profile {
			m.mode = modeBrowse
			return m, nil
		}
		m.switchProfile(name)
		return m, nil
	}
	p.cursor = max(0, min(p.cursor, last))
	return m, nil
}

func (m model) renderProfiles() string {
	inner := m.modalWidth() - 8
	title := lipgloss.NewStyle().Bold(true).Foreground(accent).Render("Switch vault")
	lines := []string{title, subtleStyle.Render(truncate("Locks this vault and asks for the password of the next.", inner)), ""}
	rows := min(len(m.profiles.names), max(1, m.height-11))
	top := max(0, min(m.profiles.cursor-rows/2, len(m.profiles.names)-rows))
	for i := top; i < top+rows; i++ {
		name := m.profiles.names[i]
		prefix := "  "
		style := textStyle
		if i == m.profiles.cursor {
			prefix = lipgloss.NewStyle().Bold(true).Foreground(accent).Render(g.marker) + " "
			style = style.Bold(true).Foreground(accent)
		}
		suffix := ""
		if name == m.profile {
			suffix = "  " + lipgloss.NewStyle().Foreground(accent).Render("(in use)")
		}
		room := max(1, inner-lipgloss.Width(prefix)-lipgloss.Width(suffix))
		lines = append(lines, prefix+style.Render(truncate(name, room))+suffix)
	}
	if len(m.profiles.names) > rows {
		lines = append(lines, subtleStyle.Render(truncate(fmt.Sprintf("%d–%d of %d", top+1, top+rows, len(m.profiles.names)), inner)))
	}
	return modalStyle.Width(m.modalWidth()).Render(strings.Join(lines, "\n"))
}
