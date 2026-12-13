package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// Fuzz targets for the files `import` reads. Seeds are the fixtures in
// testdata/. A crasher that fuzzing finds is kept by go under
// testdata/fuzz/<Target> and runs with every `go test`.
//
//	go test -run '^$' -fuzz '^FuzzParseExport$' -fuzztime 30s ./internal/cli

// allocBudget bounds what parsing n bytes may allocate: linear in the input
// plus a constant, never proportional to a size the input claims.
func allocBudget(n int) uint64 { return uint64(64*n) + 4<<20 }

func allocated() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.TotalAlloc
}

func seedFiles(f *testing.F, paths ...string) {
	f.Helper()
	for _, p := range paths {
		raw, err := os.ReadFile(filepath.FromSlash(p))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(raw)
	}
}

// checkBatch holds for everything a parser hands to store.RestoreSecrets:
// each secret is valid, titles are unique, values fit, nothing is skipped
// without a reason.
func checkBatch(t *testing.T, secrets []exportSecret) {
	t.Helper()
	seen := map[string]bool{}
	for _, s := range secrets {
		if strings.TrimSpace(s.Title) == "" || seen[s.Title] {
			t.Fatalf("empty or repeated title %q", s.Title)
		}
		seen[s.Title] = true
		for _, text := range []string{s.Title, s.Category, s.Username, s.Notes} {
			if err := store.ValidateText(text); err != nil {
				t.Fatalf("%q: accepted text that ValidateText refuses: %v", s.Title, err)
			}
		}
		if s.Value != nil && len(*s.Value) > store.MaxValueBytes {
			t.Fatalf("%q: a value of %d bytes was accepted", s.Title, len(*s.Value))
		}
	}
}

func FuzzParseExport(f *testing.F) {
	seedFiles(f, "testdata/export-v1-plain.json", "../store/testdata/share-v1.payload.json")
	f.Add([]byte(`{"format":"pandora-export","version":1,"secrets":[{"title":"a"},{"title":"a"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		doc, err := parseExport(data)
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		if doc.Format != exportFormat || doc.Version != exportVersion {
			t.Fatalf("accepted format %q version %d", doc.Format, doc.Version)
		}
		checkBatch(t, doc.Secrets)
	})
}

func FuzzParseDotenv(f *testing.F) {
	f.Add([]byte("A=1\nexport B=\"two words\"\n# comment\nC='lit'\n"))
	f.Add([]byte("A=\"multi\nline\" # c\nB=bare # c\n"))
	f.Add([]byte("A=\"unterminated\n"))
	f.Add([]byte("=novalue\n\x1b[31m=x\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		batch, err := parseDotenv(data, importOptions{category: "ci"})
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		checkBatch(t, batch.secrets)
	})
}

func FuzzParseBitwardenJSON(f *testing.F) {
	f.Add([]byte(`{"encrypted":false,"folders":[{"id":"f1","name":"Work"}],"items":[` +
		`{"type":1,"name":"site","folderId":"f1","notes":"n","login":{"username":"u","password":"p","uris":[{"uri":"https://example.com"}],"totp":"SEED"}},` +
		`{"type":1,"name":"site","login":{"password":"p2"}},` +
		`{"type":2,"name":"note","notes":"body"},{"type":3,"name":"card"}]}`))
	f.Add([]byte(`{"encrypted":true,"items":[]}`))
	f.Add([]byte(`{"items":null}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		batch, err := parseBitwardenJSON(data, importOptions{})
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		checkBatch(t, batch.secrets)
	})
}

func FuzzParseOnePasswordCSV(f *testing.F) {
	f.Add([]byte(onePasswordFixture))
	f.Add([]byte("Title,Password\na,b\na,c\n"))
	f.Add([]byte("Title,Password\na,\"unclosed\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		batch, err := parseOnePasswordCSV(data, importOptions{})
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		checkBatch(t, batch.secrets)
	})
}

func FuzzParseOnePUX(f *testing.F) {
	f.Add(onePUXZip(f, onePUXFixture))
	f.Add(onePUXZip(f, `{"accounts":[]}`))
	f.Add(onePUXZip(f, `{"accounts":null}`))
	f.Add([]byte("PK\x03\x04"))
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		batch, err := parseOnePUX(data, importOptions{})
		// A small ZIP can legitimately expand up to the 64 MiB limit, and
		// decoding that JSON may need several times that in memory.
		if used := allocated() - before; used > allocBudget(len(data))+4*onePUXMaxData {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		checkBatch(t, batch.secrets)
	})
}

func FuzzParseChromeCSV(f *testing.F) {
	f.Add([]byte(chromeFixture))
	f.Add([]byte("name,url,username,password\na,b,c,d\na,b,c,e\n"))
	f.Add([]byte("name,url,username,password\na,\"unclosed\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		batch, err := parseChromeCSV(data, importOptions{})
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		checkBatch(t, batch.secrets)
	})
}

func FuzzParseKeePassXML(f *testing.F) {
	f.Add([]byte(keepassFixture))
	f.Add([]byte(`<KeePassFile><Root><Group><Entry><String><Key>Password</Key><Value Protected="True">x</Value></String></Entry></Group></Root></KeePassFile>`))
	f.Add([]byte(`<KeePassFile><Root>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		before := allocated()
		batch, err := parseKeePassXML(data, importOptions{})
		if used := allocated() - before; used > allocBudget(len(data)) {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		checkBatch(t, batch.secrets)
	})
}
