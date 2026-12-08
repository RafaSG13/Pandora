package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RafaSG13/Pandora/internal/store"
)

func profilesConfig(t *testing.T, dir string) string {
	t.Helper()
	data, _ := json.Marshal(map[string]any{"profiles": map[string]string{
		"home": filepath.Join(dir, "home.json"),
		"work": filepath.Join(dir, "work.json"),
	}})
	return string(data)
}

func TestProfileSwitcherLocksAndOpensTheOtherVault(t *testing.T) {
	dir := t.TempDir()
	seed := func(m tea.Model) tea.Model { return add(m, "default-secret", "X", "v") }
	m := withConfig(t, profilesConfig(t, dir), 100, 30, seed)
	if len(titles(m)) != 1 {
		t.Fatalf("titles = %v", titles(m))
	}
	if strings.Contains(m.View(), "profile ") {
		t.Error("the footer names a profile although none is in use")
	}

	m = press(m, "P")
	if m.(model).mode != modeProfiles || !strings.Contains(m.View(), "Switch vault") {
		t.Fatalf("mode = %v, view:\n%s", m.(model).mode, m.View())
	}
	m = press(m, "j", "enter") // home, work: choose work
	mm := m.(model)
	if mm.mode != modeSetup || mm.profile != "work" {
		t.Fatalf("mode = %v, profile %q; want the setup screen of the new work vault", mm.mode, mm.profile)
	}
	if store.IsUnlocked() || len(mm.list.Items()) != 0 {
		t.Error("the previous vault is still unlocked or listed after the switch")
	}
	if v := m.View(); strings.Contains(v, "default-secret") || !strings.Contains(v, "profile work") {
		t.Errorf("auth screen should name the profile and show no secret:\n%s", v)
	}

	// Creating the vault writes it at the profile's file, with its side files in profiles/work.
	m = press(m, testPassword, "tab", testPassword)
	m = enterAndRun(t, m)
	if _, err := os.Stat(filepath.Join(dir, "work.json")); err != nil {
		t.Errorf("work vault not created: %v", err)
	}
	if got := titles(m); len(got) != 0 {
		t.Errorf("new vault lists %v", got)
	}
	m = add(m, "work-secret", "X", "w")
	cfgDir, _ := os.UserConfigDir()
	if _, err := os.Stat(filepath.Join(cfgDir, "pandora", "profiles", "work", "vault.lock")); err != nil {
		t.Errorf("profile lock file missing: %v", err)
	}
}

func TestProfileSwitcherWithoutProfilesOnlySaysSo(t *testing.T) {
	m := newTestModel(t)
	m = press(m, "P")
	mm := m.(model)
	if mm.mode != modeBrowse || !strings.Contains(mm.statusMsg, "No profiles") {
		t.Errorf("mode = %v, toast %q", mm.mode, mm.statusMsg)
	}
}

func TestProfileSwitcherEscapeAndIdleLockClearIt(t *testing.T) {
	dir := t.TempDir()
	m := withConfig(t, profilesConfig(t, dir), 100, 30, nil)
	m = press(m, "P", "esc")
	if m.(model).mode != modeBrowse {
		t.Errorf("mode after esc = %v", m.(model).mode)
	}
	m = press(m, "P")
	mm := m.(model)
	mm.lock()
	if len(mm.profiles.names) != 0 || mm.mode != modeUnlock {
		t.Errorf("lock left the switcher open: %+v, mode %v", mm.profiles, mm.mode)
	}
}

func TestWithVaultStartsOnTheProfile(t *testing.T) {
	dir := t.TempDir()
	newModelFor(t, true, 100, 30)
	writeConfig(t, profilesConfig(t, dir))
	store.Lock() // a real start has no session
	m, _ := New(WithVault("home")).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	mm := m.(model)
	if mm.profile != "home" || mm.mode != modeSetup {
		t.Errorf("profile %q, mode %v; want home on the setup screen (its vault does not exist)", mm.profile, mm.mode)
	}
}
