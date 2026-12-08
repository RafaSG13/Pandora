// Package config reads Pandora's optional settings file (config.json, in the
// local config directory) and merges it with the environment. Precedence is environment,
// then file, then built-in default. A broken file never stops Pandora: every
// problem becomes a warning and the default stays in force.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/RafaSG13/Pandora/internal/gen"
)

// Built-in defaults.
const (
	DefaultLockMinutes      = 5
	DefaultClipboardSeconds = 15
	DefaultRevealSeconds    = 10
	DefaultExpiryWarnDays   = 14
	DefaultGenLength        = 24
	DefaultGenCharset       = "alnum"
	DefaultSort             = "created"
	DefaultHistoryDepth     = 3
	DefaultBackground       = "auto"
	DefaultBackupsKeep      = 10
	DefaultBackupsAuto      = true
)

// Upper bounds of the numeric settings.
const (
	maxLockMinutes = 7 * 24 * 60
	// MaxSeconds is the upper bound of the *_seconds settings.
	MaxSeconds = 3600
	// MaxExpiryWarnDays is the largest expiry_warn_days; `expiring --within` shares it.
	MaxExpiryWarnDays = 3650
	// MaxHistoryDepth is the largest history_depth.
	MaxHistoryDepth = 20
	// MaxBackupsKeep is the largest backups_keep.
	MaxBackupsKeep = 100
)

// maxFileBytes caps what is read from the file.
const maxFileBytes = 64 << 10

// Keys lists the settings in display order.
var Keys = []string{
	"lock_minutes", "ascii", "clipboard_seconds", "reveal_seconds",
	"expiry_warn_days", "gen_length", "gen_charset", "sort", "compact", "history_depth", "audit_log",
	"backups_keep", "backups_auto",
	"vault_path", "profiles", "background", "keys",
}

var sortNames = []string{"created", "name", "category"}

var backgroundNames = []string{"auto", "light", "dark"}

// KeyActions lists the rebindable browse-mode actions in display order.
var KeyActions = []string{
	"copy", "copy_username", "reveal", "view", "new", "edit", "delete", "reload", "sort", "tag", "filters",
	"compact", "history", "profile", "clear_clipboard", "lock", "help", "quit",
}

// reservedKeys can never be rebound: digits pick categories, "/" filters and
// j k g G navigate the list.
const reservedKeys = "0123456789/jkgG"

// Settings are the effective values after merging default, file and environment.
type Settings struct {
	LockAfter      time.Duration // idle lock; 0 disables it
	ClipboardTTL   time.Duration
	RevealTTL      time.Duration
	ASCII          *bool // nil: decided by the locale
	ExpiryWarnDays int
	GenLength      int
	GenCharset     string
	Sort           string // one of created, name, category
	Compact        bool
	HistoryDepth   int    // previous values kept per secret; 0 disables history
	AuditLog       bool   // record actions in the encrypted audit log; off by default
	BackupsKeep    int    // timestamped vault backups kept
	BackupsAuto    bool   // back up before an import that replaces secrets, a merge
	Background     string // auto, light or dark; auto asks the terminal
	VaultPath      string // absolute vault file; "" = vault.json in the config directory
	// Profiles maps a profile name to an absolute vault file. Profile is the
	// name of the profile VaultPath came from (UseVault), or "".
	Profiles map[string]string
	Profile  string
	// KeyBindings maps each action in KeyActions to its browse-mode keys
	// (tea.KeyMsg.String() form). Always fully populated.
	KeyBindings map[string][]string
}

func defaults() Settings {
	return Settings{
		LockAfter:      DefaultLockMinutes * time.Minute,
		ClipboardTTL:   DefaultClipboardSeconds * time.Second,
		RevealTTL:      DefaultRevealSeconds * time.Second,
		ExpiryWarnDays: DefaultExpiryWarnDays,
		GenLength:      DefaultGenLength,
		GenCharset:     DefaultGenCharset,
		Sort:           DefaultSort,
		HistoryDepth:   DefaultHistoryDepth,
		BackupsKeep:    DefaultBackupsKeep,
		BackupsAuto:    DefaultBackupsAuto,
		Background:     DefaultBackground,
		KeyBindings:    DefaultKeyBindings(),
	}
}

// Path returns where the config file lives. It does not create anything.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pandora", "config.json"), nil
}

// DefaultKeyBindings returns a fresh copy of the browse-mode key bindings.
func DefaultKeyBindings() map[string][]string {
	return map[string][]string{
		"copy":            {"enter", "c"},
		"copy_username":   {"u"},
		"reveal":          {"v"},
		"view":            {"V"},
		"new":             {"n"},
		"edit":            {"e"},
		"delete":          {"d"},
		"reload":          {"r"},
		"sort":            {"s"},
		"tag":             {"T"},
		"filters":         {"f"},
		"compact":         {"t"},
		"history":         {"H"},
		"profile":         {"P"},
		"clear_clipboard": {"x"},
		"lock":            {"L"},
		"help":            {"?"},
		"quit":            {"q"},
	}
}

// Load returns the effective settings and one warning per problem found in
// the file (each prefixed "config.json: ") or in PANDORA_VAULT (prefixed
// "PANDORA_VAULT: "). A missing file is not a problem.
func Load(getenv func(string) string) (Settings, []string) {
	s := defaults()
	var warns []string
	warn := func(format string, args ...any) {
		warns = append(warns, "config.json: "+fmt.Sprintf(format, args...))
	}

	raw, tooBig, err := readFile()
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		warn("%v", err)
	case tooBig:
		warn("file larger than %d KB, ignored", maxFileBytes>>10)
	default:
		applyFile(&s, raw, warn)
	}

	warns = append(warns, applyEnv(&s, getenv)...)
	return s, warns
}

// readFile returns the file's bytes, or tooBig when it exceeds maxFileBytes.
func readFile() (data []byte, tooBig bool, err error) {
	path, err := Path()
	if err != nil {
		return nil, false, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, false, err
	}
	return b, len(b) > maxFileBytes, nil
}

func applyFile(s *Settings, raw []byte, warn func(string, ...any)) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		warn("not a valid JSON object")
		return
	}
	names := make([]string, 0, len(fields))
	for k := range fields {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if err := set(s, k, fields[k]); err != nil {
			if errors.Is(err, errUnknownKey) {
				warn("unknown key %q ignored", k)
			} else {
				warn("%s: %v", k, err)
			}
		}
	}
}

var errUnknownKey = errors.New("unknown key")

// set applies one file value to s. On error s is unchanged.
func set(s *Settings, key string, raw json.RawMessage) error {
	switch key {
	case "lock_minutes":
		n, err := intIn(raw, 0, maxLockMinutes)
		if err != nil {
			return err
		}
		s.LockAfter = time.Duration(n) * time.Minute
	case "ascii":
		var b bool
		if err := decode(raw, &b, "a boolean"); err != nil {
			return err
		}
		s.ASCII = &b
	case "clipboard_seconds":
		n, err := intIn(raw, 1, MaxSeconds)
		if err != nil {
			return err
		}
		s.ClipboardTTL = time.Duration(n) * time.Second
	case "reveal_seconds":
		n, err := intIn(raw, 1, MaxSeconds)
		if err != nil {
			return err
		}
		s.RevealTTL = time.Duration(n) * time.Second
	case "expiry_warn_days":
		n, err := intIn(raw, 0, MaxExpiryWarnDays)
		if err != nil {
			return err
		}
		s.ExpiryWarnDays = n
	case "gen_length":
		n, err := intIn(raw, gen.MinLength, gen.MaxLength)
		if err != nil {
			return err
		}
		s.GenLength = n
	case "gen_charset":
		var v string
		if err := decode(raw, &v, "a string"); err != nil {
			return err
		}
		if _, ok := gen.Lookup(v); !ok {
			return fmt.Errorf("must be one of %s", charsetKeys())
		}
		s.GenCharset = v
	case "sort":
		var v string
		if err := decode(raw, &v, "a string"); err != nil {
			return err
		}
		if !contains(sortNames, v) {
			return fmt.Errorf("must be one of %s", strings.Join(sortNames, ", "))
		}
		s.Sort = v
	case "compact":
		var b bool
		if err := decode(raw, &b, "a boolean"); err != nil {
			return err
		}
		s.Compact = b
	case "history_depth":
		n, err := intIn(raw, 0, MaxHistoryDepth)
		if err != nil {
			return err
		}
		s.HistoryDepth = n
	case "audit_log":
		var b bool
		if err := decode(raw, &b, "a boolean"); err != nil {
			return err
		}
		s.AuditLog = b
	case "backups_keep":
		n, err := intIn(raw, 1, MaxBackupsKeep)
		if err != nil {
			return err
		}
		s.BackupsKeep = n
	case "backups_auto":
		var b bool
		if err := decode(raw, &b, "a boolean"); err != nil {
			return err
		}
		s.BackupsAuto = b
	case "background":
		var v string
		if err := decode(raw, &v, "a string"); err != nil {
			return err
		}
		if !contains(backgroundNames, v) {
			return fmt.Errorf("must be one of %s", strings.Join(backgroundNames, ", "))
		}
		s.Background = v
	case "vault_path":
		var v string
		if err := decode(raw, &v, "a string"); err != nil {
			return err
		}
		p, err := expandVaultPath(v)
		if err != nil {
			return err
		}
		s.VaultPath = p
	case "profiles":
		profiles, err := parseProfiles(raw)
		if err != nil {
			return err
		}
		s.Profiles = profiles
	case "keys":
		merged, err := mergeKeyBindings(raw)
		if err != nil {
			return err
		}
		s.KeyBindings = merged
	default:
		return errUnknownKey
	}
	return nil
}

func decode(raw json.RawMessage, into any, want string) error {
	// null would decode silently to the zero value (0 minutes disables the lock).
	if string(raw) == "null" || json.Unmarshal(raw, into) != nil {
		return fmt.Errorf("must be %s", want)
	}
	return nil
}

var errVaultPathRelative = errors.New("must be an absolute path or start with ~/")

// expandVaultPath accepts "" (the default), an absolute path, or ~/... (~\... on
// Windows) under the home directory, and returns it cleaned.
func expandVaultPath(v string) (string, error) {
	switch {
	case v == "":
		return "", nil
	case len(v) >= 2 && v[0] == '~' && os.IsPathSeparator(v[1]):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand ~: %v", err)
		}
		return filepath.Join(home, v[2:]), nil
	case filepath.IsAbs(v):
		return filepath.Clean(v), nil
	}
	return "", errVaultPathRelative
}

// mergeKeyBindings overlays the file's keys object on the defaults. The whole
// object is accepted or rejected as one unit; collisions are judged after the
// merge, so a key can move from one action to another in a single edit.
func mergeKeyBindings(raw json.RawMessage) (map[string][]string, error) {
	var in map[string][]string
	if err := decode(raw, &in, "an object of action to list of keys"); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(in))
	for name := range in {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !contains(KeyActions, name) {
			return nil, fmt.Errorf("unknown action %q (valid: %s)", name, strings.Join(KeyActions, ", "))
		}
	}
	merged := DefaultKeyBindings()
	for _, action := range KeyActions {
		keys, ok := in[action]
		if !ok {
			continue
		}
		if len(keys) == 0 {
			return nil, fmt.Errorf("%s: needs at least one key", action)
		}
		for _, k := range keys {
			if !validKey(k) {
				return nil, fmt.Errorf("%s: %q is not a usable key", action, k)
			}
		}
		merged[action] = keys
	}
	owner := map[string]string{}
	for _, action := range KeyActions {
		for _, k := range merged[action] {
			if first, dup := owner[k]; dup {
				return nil, fmt.Errorf("%q is bound to both %s and %s", k, first, action)
			}
			owner[k] = action
		}
	}
	return merged, nil
}

// validKey reports whether k can be bound to a browse action: enter, one
// printable rune, or ctrl+letter. Digits (category pick), "/" (filter) and
// j k g G (list navigation) stay reserved, as does ctrl+c (always quits).
func validKey(k string) bool {
	if k == "enter" {
		return true
	}
	if rest, ok := strings.CutPrefix(k, "ctrl+"); ok {
		return len(rest) == 1 && rest[0] >= 'a' && rest[0] <= 'z' && rest != "c"
	}
	r, size := utf8.DecodeRuneInString(k)
	if size != len(k) || r == utf8.RuneError {
		return false
	}
	return unicode.IsPrint(r) && !unicode.IsSpace(r) && !strings.ContainsRune(reservedKeys, r)
}

func intIn(raw json.RawMessage, lo, hi int) (int, error) {
	var n int
	if err := decode(raw, &n, "an integer"); err != nil {
		return 0, err
	}
	if n < lo || n > hi {
		return 0, fmt.Errorf("must be between %d and %d", lo, hi)
	}
	return n, nil
}

func charsetKeys() string {
	keys := make([]string, len(gen.Charsets))
	for i, cs := range gen.Charsets {
		keys[i] = cs.Key
	}
	return strings.Join(keys, ", ")
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// applyEnv lets the environment override the file. Invalid values are ignored
// silently, as they always were, except PANDORA_VAULT: a wrong vault location
// must not go unnoticed, so it returns a warning for it.
func applyEnv(s *Settings, getenv func(string) string) []string {
	var warns []string
	if v := strings.TrimSpace(getenv("PANDORA_LOCK_MINUTES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= maxLockMinutes {
			s.LockAfter = time.Duration(n) * time.Minute
		}
	}
	if getenv("PANDORA_ASCII") == "1" {
		t := true
		s.ASCII = &t
	}
	if v := getenv("PANDORA_VAULT"); v != "" {
		if p, err := expandVaultPath(v); err != nil {
			warns = append(warns, "PANDORA_VAULT: "+err.Error()+"; ignored")
		} else {
			s.VaultPath = p
		}
	}
	return warns
}

// Get returns the effective value of key as text, as shown by `pandora config get`.
func (s Settings) Get(key string) (string, bool) {
	switch key {
	case "lock_minutes":
		return strconv.Itoa(int(s.LockAfter / time.Minute)), true
	case "ascii":
		if s.ASCII == nil {
			return "auto", true
		}
		return strconv.FormatBool(*s.ASCII), true
	case "clipboard_seconds":
		return strconv.Itoa(int(s.ClipboardTTL / time.Second)), true
	case "reveal_seconds":
		return strconv.Itoa(int(s.RevealTTL / time.Second)), true
	case "expiry_warn_days":
		return strconv.Itoa(s.ExpiryWarnDays), true
	case "gen_length":
		return strconv.Itoa(s.GenLength), true
	case "gen_charset":
		return s.GenCharset, true
	case "sort":
		return s.Sort, true
	case "compact":
		return strconv.FormatBool(s.Compact), true
	case "history_depth":
		return strconv.Itoa(s.HistoryDepth), true
	case "audit_log":
		return strconv.FormatBool(s.AuditLog), true
	case "backups_keep":
		return strconv.Itoa(s.BackupsKeep), true
	case "backups_auto":
		return strconv.FormatBool(s.BackupsAuto), true
	case "vault_path":
		if s.VaultPath != "" {
			return s.VaultPath, true
		}
		p, err := Path()
		if err != nil {
			return "", true
		}
		return filepath.Join(filepath.Dir(p), "vault.json"), true
	case "profiles":
		names := s.ProfileNames()
		parts := make([]string, len(names))
		for i, n := range names {
			parts[i] = n + "=" + s.Profiles[n]
		}
		return strings.Join(parts, " "), true
	case "background":
		return s.Background, true
	case "keys":
		parts := make([]string, len(KeyActions))
		for i, a := range KeyActions {
			parts[i] = a + "=" + strings.Join(s.KeyBindings[a], ",")
		}
		return strings.Join(parts, " "), true
	}
	return "", false
}

// MaxProfileNameLen bounds a profile name; it names a folder for the profile's
// side files.
const MaxProfileNameLen = 32

// ValidProfileName reports whether name can be a profile: ASCII letters,
// digits, "." "_" "-", starting with a letter or digit.
func ValidProfileName(name string) bool {
	if name == "" || len(name) > MaxProfileNameLen {
		return false
	}
	for i, r := range name {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || r != '.' && r != '_' && r != '-') {
			return false
		}
	}
	return true
}

// parseProfiles reads the profiles object: names to vault paths (absolute or
// ~/). The whole object is accepted or rejected as one unit.
func parseProfiles(raw json.RawMessage) (map[string]string, error) {
	var in map[string]string
	if string(raw) == "null" || json.Unmarshal(raw, &in) != nil || in == nil {
		return nil, errors.New("must be an object of profile names to vault paths")
	}
	out := make(map[string]string, len(in))
	names := make([]string, 0, len(in))
	for n := range in {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !ValidProfileName(n) {
			return nil, fmt.Errorf("profile name %q: use letters, digits, . _ - (up to %d, starting with a letter or digit)", n, MaxProfileNameLen)
		}
		if in[n] == "" {
			return nil, fmt.Errorf("profile %q: path must not be empty", n)
		}
		p, err := expandVaultPath(in[n])
		if err != nil {
			return nil, fmt.Errorf("profile %q: %v", n, err)
		}
		out[n] = p
	}
	return out, nil
}

// ProfileNames lists the profiles in alphabetical order.
func (s Settings) ProfileNames() []string {
	names := make([]string, 0, len(s.Profiles))
	for n := range s.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// UseVault makes arg the vault in effect, over the environment and the file:
// a profile name, or a path (absolute, ~/..., or relative to the current
// directory) when it contains a path separator or starts with "." or "~".
// A profile name beats a file of the same name.
func (s *Settings) UseVault(arg string) error {
	if p, ok := s.Profiles[arg]; ok {
		s.VaultPath, s.Profile = p, arg
		return nil
	}
	if arg == "" {
		return errors.New("--vault needs a profile name or a vault file")
	}
	if !strings.ContainsAny(arg, `/\`) && arg[0] != '.' && arg[0] != '~' {
		if len(s.Profiles) == 0 {
			return fmt.Errorf("unknown profile %q (no profiles in config.json; for a file, write a path such as ./%s)", arg, arg)
		}
		return fmt.Errorf("unknown profile %q (profiles: %s)", arg, strings.Join(s.ProfileNames(), ", "))
	}
	p, err := expandVaultPath(arg)
	if errors.Is(err, errVaultPathRelative) {
		p, err = filepath.Abs(arg)
	}
	if err != nil {
		return fmt.Errorf("--vault %q: %v", arg, err)
	}
	s.VaultPath, s.Profile = p, ""
	return nil
}
