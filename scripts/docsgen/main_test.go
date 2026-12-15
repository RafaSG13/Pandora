package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/cli"
	"github.com/RafaSG13/Pandora/internal/config"
)

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatal(err)
	}
	// Windows checkouts may convert line endings; the page is compared as text.
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func TestCommittedFlagReferenceIsUpToDate(t *testing.T) {
	if got := repoFile(t, output); got != render() {
		t.Fatalf("%s is stale: run `go run ./scripts/docsgen` and commit the result", output)
	}
}

func TestFlagReferenceCoversEveryCommand(t *testing.T) {
	page := render()
	names := commandNames(run("help"))
	if len(names) < 10 {
		t.Fatalf("parsed only %d commands from `pandora help`: %v", len(names), names)
	}
	for _, n := range names {
		if !strings.Contains(page, "## `pandora "+n+"`") {
			t.Errorf("no section for %q", n)
		}
	}
}

func TestConfigurationPageDocumentsEveryKeyAndAction(t *testing.T) {
	page := repoFile(t, "docs/reference/configuration.md")
	for _, k := range config.Keys {
		if !strings.Contains(page, "`"+k+"`") {
			t.Errorf("docs/reference/configuration.md does not mention setting %q", k)
		}
	}
	for _, a := range config.KeyActions {
		if !strings.Contains(page, "`"+a+"`") {
			t.Errorf("docs/reference/configuration.md does not mention key action %q", a)
		}
	}
}

func TestStabilityPageCoversEveryCommandAndFlag(t *testing.T) {
	page := repoFile(t, "docs/STABILITY.md")
	flagLine := regexp.MustCompile(`(?m)^  -(\S+)`)
	for _, name := range commandNames(run("help")) {
		prefix := "| `" + name + "` |"
		var row string
		for _, line := range strings.Split(page, "\n") {
			if strings.HasPrefix(line, prefix) {
				row = line
				break
			}
		}
		if row == "" {
			t.Errorf("docs/STABILITY.md has no row for command %q", name)
			continue
		}
		for _, m := range flagLine.FindAllStringSubmatch(run(name, "-h"), -1) {
			token := "--" + m[1]
			if len(m[1]) == 1 {
				token = "-" + m[1]
			}
			if !strings.Contains(row, "`"+token+"`") {
				t.Errorf("docs/STABILITY.md row for %q does not mention %s", name, token)
			}
		}
	}
}

func TestCommittedManPagesAreUpToDate(t *testing.T) {
	pages := cli.ManPages()
	for name, want := range pages {
		if got := repoFile(t, manDir+"/"+name); got != want {
			t.Errorf("%s/%s is stale: run `go run ./scripts/docsgen` and commit the result", manDir, name)
		}
	}
	entries, err := os.ReadDir(filepath.Join("..", "..", manDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, ok := pages[e.Name()]; !ok {
			t.Errorf("%s/%s is not generated any more: delete it", manDir, e.Name())
		}
	}
}
