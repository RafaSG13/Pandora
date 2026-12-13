package config

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProfilesAreReadAndExpanded(t *testing.T) {
	isolate(t)
	abs := filepath.Join(t.TempDir(), "w.json")
	writeFile(t, `{"profiles": {"work": `+quote(abs)+`, "home": "~/h.json"}}`)
	s, warns := Load(func(string) string { return "" })
	if len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	if got := s.ProfileNames(); !reflect.DeepEqual(got, []string{"home", "work"}) {
		t.Errorf("names = %v", got)
	}
	if s.Profiles["work"] != abs || strings.HasPrefix(s.Profiles["home"], "~") {
		t.Errorf("profiles = %v", s.Profiles)
	}
}

func TestProfilesAreRejectedAsAWhole(t *testing.T) {
	isolate(t)
	good := quote(filepath.Join(t.TempDir(), "w.json"))
	for name, file := range map[string]string{
		"bad name":      `{"a/b": ` + good + `, "ok": ` + good + `}`,
		"relative path": `{"ok": ` + good + `, "rel": "x.json"}`,
		"empty path":    `{"ok": ""}`,
		"not an object": `["a"]`,
		"not a string":  `{"ok": 5}`,
		"long name":     `{"` + strings.Repeat("a", 33) + `": ` + good + `}`,
	} {
		writeFile(t, `{"profiles": `+file+`}`)
		s, warns := Load(func(string) string { return "" })
		if len(warns) != 1 || !strings.HasPrefix(warns[0], "config.json: profiles:") || len(s.Profiles) != 0 {
			t.Errorf("%s: warnings %v, profiles %v; want one warning and none kept", name, warns, s.Profiles)
		}
	}
}

func TestUseVaultResolvesProfilesAndPaths(t *testing.T) {
	dir := t.TempDir()
	work := filepath.Join(dir, "w.json")
	s := Settings{Profiles: map[string]string{"work": work}, VaultPath: "/from/env.json"}

	if err := s.UseVault("work"); err != nil || s.VaultPath != work || s.Profile != "work" {
		t.Fatalf("profile: %v, %+v", err, s)
	}
	if err := s.UseVault(filepath.Join(dir, "x.json")); err != nil || s.VaultPath != filepath.Join(dir, "x.json") || s.Profile != "" {
		t.Errorf("absolute path: %v, %+v", err, s)
	}
	if err := s.UseVault("./rel.json"); err != nil || !filepath.IsAbs(s.VaultPath) || filepath.Base(s.VaultPath) != "rel.json" {
		t.Errorf("relative path: %v, %q", err, s.VaultPath)
	}
	for _, bad := range []string{"", "nope"} {
		if err := s.UseVault(bad); err == nil {
			t.Errorf("UseVault(%q) succeeded", bad)
		}
	}
	if err := s.UseVault("nope"); err == nil || !strings.Contains(err.Error(), "work") {
		t.Errorf("unknown profile error %v should list the profiles", err)
	}
}

func TestValidProfileName(t *testing.T) {
	for name, want := range map[string]bool{
		"work": true, "a.b_c-d": true, "9x": true,
		"": false, ".x": false, "-x": false, "a b": false, "a/b": false, "..": false, "é": false,
	} {
		if got := ValidProfileName(name); got != want {
			t.Errorf("ValidProfileName(%q) = %v, want %v", name, got, want)
		}
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
