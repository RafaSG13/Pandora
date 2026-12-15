package cli

import (
	"strings"
	"testing"
)

func TestManPagesCoverEveryCommandAndFlag(t *testing.T) {
	pages := ManPages()
	main := pages["pandora.1"]
	for _, c := range visibleCommands() {
		page, ok := pages[manName(c)]
		if !ok {
			t.Errorf("no page for %q", c.name)
			continue
		}
		if !strings.Contains(main, `pandora\-`+roff(c.name)+`\fR(1)`) {
			t.Errorf("pandora.1 does not list %q", c.name)
		}
		for _, f := range c.flags {
			for _, n := range f.names {
				if !strings.Contains(page, `\fB`+roff(flagToken(n))+`\fR`) {
					t.Errorf("page for %q lacks flag %s", c.name, flagToken(n))
				}
			}
		}
	}
	if len(pages) != len(visibleCommands())+1 {
		t.Errorf("%d pages for %d commands", len(pages), len(visibleCommands()))
	}
}

func TestManCommandPrintsOnePageAndRejectsUnknownOrHidden(t *testing.T) {
	isolate(t)
	code, out, _ := harness{}.run(t, "man", "get")
	if code != 0 || !strings.HasPrefix(out, ".TH PANDORA-GET 1") {
		t.Errorf("man get = %d %.40q", code, out)
	}
	if code, out, _ := (harness{}).run(t, "man"); code != 0 || !strings.HasPrefix(out, ".TH PANDORA 1") {
		t.Errorf("man = %d %.40q", code, out)
	}
	for _, name := range []string{"nope", "__complete"} {
		if code, out, _ := (harness{}).run(t, "man", name); code != 2 || out != "" {
			t.Errorf("man %s = %d %q, want usage error", name, code, out)
		}
	}
}

func TestRoffEscapesRequestsAndHyphens(t *testing.T) {
	if got := roff(`.x a-b \`); got != `\&.x a\-b \e` {
		t.Errorf("roff = %q", got)
	}
}
