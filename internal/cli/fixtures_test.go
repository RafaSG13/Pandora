package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// The files in testdata/ were written once by gen_fixtures_test.go (and, for
// export-0.7.0.age, by Pandora 0.7.0 itself) and are never regenerated.

var exportFixtureMeta = []store.SecretMeta{
	{Title: "github-token", Category: "Tokens", Username: "octo", Created: "2026-01-02", Updated: "2026-01-03", Expires: "2031-03-04", Notes: "synthetic note", Tags: []string{"ci", "prod"}},
	{Title: "ssh-key", Category: "Keys", Created: "2026-01-03"},
	{Title: "ünïcode-ñandú-🔑", Created: "2026-01-05"},
}

var exportFixtureValues = []string{
	"ghp_synthetic_0001",
	"-----BEGIN FAKE KEY-----\nline one\n\nline three\n-----END FAKE KEY-----\n",
	"pässwörd-日本語",
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestExportV1FixturesParseWithTheCurrentCode(t *testing.T) {
	plain, err := parseExport(readTestdata(t, "export-v1-plain.json"))
	if err != nil {
		t.Fatal(err)
	}
	if plain.ValuesIncluded || len(plain.Secrets) != len(exportFixtureMeta) {
		t.Fatalf("plain export: values_included %v, %d secrets", plain.ValuesIncluded, len(plain.Secrets))
	}
	for i, s := range plain.Secrets {
		if !reflect.DeepEqual(s.SecretMeta, exportFixtureMeta[i]) || s.Value != nil {
			t.Errorf("plain secret %d = %+v, want %+v without a value", i, s, exportFixtureMeta[i])
		}
	}

	sealed := readTestdata(t, "export-v1-values.age")
	if !isEncrypted(sealed) {
		t.Fatal("the values export is not recognised as encrypted")
	}
	opened, err := decrypt(sealed, "fixture export passphrase")
	if err != nil {
		t.Fatal(err)
	}
	withValues, err := parseExport(opened)
	if err != nil {
		t.Fatal(err)
	}
	if !withValues.ValuesIncluded || len(withValues.Secrets) != len(exportFixtureMeta) {
		t.Fatalf("values export: values_included %v, %d secrets", withValues.ValuesIncluded, len(withValues.Secrets))
	}
	for i, s := range withValues.Secrets {
		if !reflect.DeepEqual(s.SecretMeta, exportFixtureMeta[i]) || s.Value == nil || *s.Value != exportFixtureValues[i] {
			t.Errorf("values secret %d does not match the fixture", i)
		}
	}
}

func TestImportsTheExportV1Fixtures(t *testing.T) {
	isolate(t)
	code, stdout, stderr := withPass("fixture export passphrase").run(t, "import", filepath.Join("testdata", "export-v1-values.age"), "--values")
	if code != 0 || !strings.Contains(stdout, "Imported 3") {
		t.Fatalf("import: %d %q %q", code, stdout, stderr)
	}
	items, err := store.LoadMetadata()
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range items {
		m.Updated = "" // an import sets it itself
		want := exportFixtureMeta[i]
		want.Updated = ""
		if !reflect.DeepEqual(m, want) {
			t.Errorf("imported %d = %+v, want %+v", i, m, want)
		}
		if got, err := store.GetSecretValue(m.Title); err != nil || got != exportFixtureValues[i] {
			t.Errorf("%q: value %q, %v", m.Title, got, err)
		}
	}

	// The metadata-only file brings the titles but no values.
	isolate(t)
	if code, stdout, stderr := (harness{}).run(t, "import", filepath.Join("testdata", "export-v1-plain.json")); code != 0 || !strings.Contains(stdout, "Imported 3") {
		t.Fatalf("plain import: %d %q %q", code, stdout, stderr)
	}
	if got := titlesInStore(t); len(got) != 3 {
		t.Errorf("titles = %v, want the 3 fixture titles", got)
	}
}

// The share fixture was sealed for the vault in the store's testdata; that
// vault trusts its sender.
func TestImportsTheShareV1Fixture(t *testing.T) {
	isolate(t)
	vault := filepath.Join(t.TempDir(), "vault.json")
	raw, err := os.ReadFile(filepath.Join("..", "store", "testdata", "vault-v3-sharing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vault, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	h := harness{env: map[string]string{"PANDORA_VAULT": vault, masterEnv: "fixture correct horse"}}
	code, stdout, stderr := h.run(t, "import", filepath.Join("..", "store", "testdata", "share-v1.age"), "--values")
	if code != 0 || !strings.Contains(stdout, "Imported 1") || !strings.Contains(stderr, `Shared by peer "sender"`) {
		t.Fatalf("import: %d %q %q", code, stdout, stderr)
	}
	if _, v, _ := h.run(t, "get", "shared-token", "-n"); v != "synthetic-shared" {
		t.Errorf("shared-token = %q, want synthetic-shared", v)
	}
}
