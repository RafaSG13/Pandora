//go:build fixturegen

package cli

// Fixture generator for the export files. Run once, commit the result, never
// run it again for an existing fixture: it refuses to overwrite one. See
// ../store/testdata/README.md.
//
//	go test -tags fixturegen -run TestGenerateExportFixtures ./internal/cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const genExportPassphrase = "fixture export passphrase"

const genExportValues = `{
  "format": "pandora-export",
  "version": 1,
  "exported": "2026-01-02T03:04:05Z",
  "values_included": true,
  "secrets": [
    {"title": "github-token", "category": "Tokens", "username": "octo", "created": "2026-01-02", "updated": "2026-01-03", "expires": "2031-03-04", "notes": "synthetic note", "tags": ["ci", "prod"], "value": "ghp_synthetic_0001"},
    {"title": "ssh-key", "category": "Keys", "created": "2026-01-03", "value": "-----BEGIN FAKE KEY-----\nline one\n\nline three\n-----END FAKE KEY-----\n"},
    {"title": "ünïcode-ñandú-🔑", "category": "", "created": "2026-01-05", "value": "pässwörd-日本語"}
  ]
}
`

func writeNewFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join("testdata", name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
}

const genExportPlain = `{
  "format": "pandora-export",
  "version": 1,
  "exported": "2026-01-02T03:04:05Z",
  "values_included": false,
  "secrets": [
    {"title": "github-token", "category": "Tokens", "username": "octo", "created": "2026-01-02", "updated": "2026-01-03", "expires": "2031-03-04", "notes": "synthetic note", "tags": ["ci", "prod"]},
    {"title": "ssh-key", "category": "Keys", "created": "2026-01-03"},
    {"title": "ünïcode-ñandú-🔑", "category": "", "created": "2026-01-05"}
  ]
}
`

func TestGenerateExportFixtures(t *testing.T) {
	isolate(t)
	writeNewFixture(t, "export-v1-plain.json", []byte(genExportPlain))
	a := newApp(strings.NewReader(""), os.Stdout, os.Stderr)
	sealed, err := a.encrypt([]byte(genExportValues), genExportPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	writeNewFixture(t, "export-v1-values.age", sealed)
}
