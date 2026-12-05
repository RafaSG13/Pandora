package cli

import (
	"flag"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/config"
)

var updateSurface = flag.Bool("update-surface", false, "rewrite testdata/surface.txt from the code")

// jsonKeys lists the JSON keys of a struct in order, flattening embedded
// structs. A trailing "?" marks a key that may be absent (omitempty).
func jsonKeys(t reflect.Type) []string {
	var keys []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous {
			keys = append(keys, jsonKeys(f.Type)...)
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		if strings.Contains(","+opts+",", ",omitempty,") {
			name += "?"
		}
		keys = append(keys, name)
	}
	return keys
}

func surfaceArg(a argSpec) string {
	switch a.kind {
	case argNone:
		return "none"
	case argChoice:
		return "choice(" + strings.Join(a.choices, "|") + ")"
	}
	return string(a.kind)
}

// renderSurface describes everything scripts depend on: exit codes, command
// and flag names, JSON keys. Help wording is left out on purpose.
func renderSurface() string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("exit ok=%d runtime=%d usage=%d expiring=%d\n", exitOK, exitRuntime, exitUsage, exitExpiring)
	w("env %s %s\n", masterEnv, passphraseEnv)
	w("config keys %s\n", strings.Join(config.Keys, " "))
	w("config key actions %s\n", strings.Join(config.KeyActions, " "))
	w("import formats %s\n", strings.Join(importFormats, " "))
	w("export format %s %d\n", exportFormat, exportVersion)
	for _, c := range visibleCommands() {
		w("\ncommand %s\n", c.name)
		if len(c.aliases) > 0 {
			w(" aliases %s\n", strings.Join(c.aliases, ","))
		}
		w(" args=%s", surfaceArg(c.args))
		if c.variadic {
			w(" variadic")
		}
		w("\n")
		for _, f := range c.flags {
			w("  flag %s %s", strings.Join(flagTokens(f), " "), surfaceArg(f.arg))
			if f.repeat {
				w(" repeat")
			}
			w("\n")
		}
	}
	w("\n")
	for _, j := range []struct {
		name string
		v    any
	}{
		{"list", listEntry{}},
		{"expiring", expiringEntry{}},
		{"history", versionEntry{}},
		{"log", logEntry{}},
		{"peer list", peerEntry{}},
		{"export", exportFile{}},
		{"export secret", exportSecret{}},
	} {
		w("json %s: %s\n", j.name, strings.Join(jsonKeys(reflect.TypeOf(j.v)), " "))
	}
	return b.String()
}

func TestPublicSurfaceIsUnchanged(t *testing.T) {
	got := renderSurface()
	const path = "testdata/surface.txt"
	if *updateSurface {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if got != want {
		t.Fatalf("the public CLI surface changed. After 1.0 only additions are allowed: update docs/STABILITY.md, then run go test ./internal/cli -run TestPublicSurfaceIsUnchanged -update-surface\n\ngot:\n%s", got)
	}
}
