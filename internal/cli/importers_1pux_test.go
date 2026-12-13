package cli

import (
	"archive/zip"
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// onePUXFixture is a synthetic export.data.
const onePUXFixture = `{"accounts":[{"vaults":[
{"attrs":{"name":"Personal"},"items":[
{"createdAt":1700000000,"updatedAt":1710000000,"state":"archived","categoryUuid":"001",
 "overview":{"title":"Site","url":"https://site.example.test","tags":["Work Stuff","xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"]},
 "details":{"loginFields":[{"value":"alice","designation":"username","fieldType":"T"},
   {"value":"pw-one\nline2","designation":"password","fieldType":"P"},
   {"value":"extra-field-value","designation":"","fieldType":"T"},
   {"value":"hidden-ignored","designation":"","fieldType":"C"}],
  "notesPlain":"first\nsecond",
  "sections":[{"fields":[{"value":{"totp":"TOTPSEED123"}},{"value":{"string":"custom-value"}},{"value":{"file":{"fileName":"a.txt"}}}]}],
  "passwordHistory":[{"value":"old-1"},{"value":"old-2"}]}},
{"createdAt":0,"updatedAt":-5,"state":"active","categoryUuid":"005",
 "overview":{"title":"API key","tags":[]},"details":{"password":"tok-123","notesPlain":"for ci"}},
{"state":"active","categoryUuid":"003","overview":{"title":"Recovery"},"details":{"notesPlain":"code-1\ncode-2\n"}},
{"state":"active","categoryUuid":"002","overview":{"title":"Visa"},"details":{"notesPlain":"4111-secret"}},
{"state":"active","categoryUuid":"001","overview":{"title":"No password"},"details":{"loginFields":[{"value":"bob","designation":"username"}]}},
{"state":"active","categoryUuid":"005","overview":{"title":"Empty pw"},"details":{}},
{"state":"active","categoryUuid":"003","overview":{"title":"Blank note"},"details":{"notesPlain":" \n"}},
{"state":"active","categoryUuid":"001","overview":{"title":""},"details":{"loginFields":[{"value":"x","designation":"password"}]}}
]},
{"attrs":{"name":"Work"},"items":[
{"createdAt":1700000000,"state":"active","categoryUuid":"001","overview":{"title":"Site"},
 "details":{"loginFields":[{"value":"pw-two","designation":"password"}]}}
]}]}]}`

var onePUXSecrets = []string{"pw-one", "line2", "alice", "extra-field-value", "TOTPSEED123", "custom-value", "old-1", "old-2", "tok-123", "code-1", "code-2", "4111-secret", "pw-two"}

func onePUXZip(t testing.TB, exportData string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"export.attributes": `{"version":3}`, "export.data": exportData} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseOnePUXMapping(t *testing.T) {
	batch, err := parseOnePUX(onePUXZip(t, onePUXFixture), importOptions{})
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		title, category, username, notes, value string
		tags                                    []string
		created, updated, expires               string
	}
	var got []row
	for _, s := range batch.secrets {
		got = append(got, row{s.Title, s.Category, s.Username, s.Notes, *s.Value, s.Tags, s.Created, s.Updated, s.Expires})
	}
	today := batch.secrets[1].Created // missing dates fall back to today
	want := []row{
		{"Site", "Personal", "alice", "first second | url: https://site.example.test", "pw-one\nline2", []string{"archived", "work-stuff"}, "2023-11-14", "2024-03-09", ""},
		{"API key", "Personal", "", "for ci", "tok-123", nil, today, "", ""},
		{"Recovery", "Personal", "", "", "code-1\ncode-2\n", nil, today, "", ""},
		{"Site (2)", "Work", "", "", "pw-two", nil, "2023-11-14", "", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("secrets:\n got %q\nwant %q", got, want)
	}

	wantSkipped := []string{`"Visa": unsupported 1Password category "002"`, `"No password": login without a password`, `"Empty pw": empty password`, `"Blank note": empty secure note`, "item #8: empty title"}
	if len(batch.skipped) != len(wantSkipped) {
		t.Fatalf("skipped %q, want %d entries", batch.skipped, len(wantSkipped))
	}
	for i, w := range wantSkipped {
		if !strings.Contains(batch.skipped[i], w) {
			t.Errorf("skipped[%d] = %q, want it to contain %q", i, batch.skipped[i], w)
		}
	}
	notes := strings.Join(batch.notes, "\n")
	for _, w := range []string{
		`"Site": 1 tags not imported`,
		`"Site": not imported: TOTP seed, 2 custom fields, 1 attachments, 2 old passwords`,
		`"Site": duplicate name, imported as "Site (2)"`,
	} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes lack %q:\n%s", w, notes)
		}
	}
	for _, s := range append(append([]string{}, batch.skipped...), batch.notes...) {
		for _, secret := range onePUXSecrets {
			if strings.Contains(s, secret) {
				t.Errorf("report line %q leaks %q", s, secret)
			}
		}
	}
}

func TestParseOnePUXRejectsWrongFiles(t *testing.T) {
	var noData bytes.Buffer
	zw := zip.NewWriter(&noData)
	w, _ := zw.Create("export.attributes")
	w.Write([]byte("{}"))
	zw.Close()

	var big bytes.Buffer
	zw = zip.NewWriter(&big)
	w, _ = zw.Create("export.data")
	w.Write([]byte(`{"accounts":[],"pad":"` + strings.Repeat("a", onePUXMaxData) + `"}`))
	zw.Close()

	var faked bytes.Buffer
	zw = zip.NewWriter(&faked)
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "export.data", Method: zip.Store, CompressedSize64: 2, UncompressedSize64: onePUXMaxData + 1, CRC32: 0})
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("{}"))
	zw.Close()

	tests := map[string]struct {
		data []byte
		want string
	}{
		"not a zip":    {[]byte(`{"accounts":[]}`), "not a ZIP archive"},
		"no data":      {noData.Bytes(), "no export.data"},
		"not json":     {onePUXZip(t, `A=1`), "not valid JSON"},
		"no accounts":  {onePUXZip(t, `{"x":1}`), "no accounts list"},
		"declared big": {faked.Bytes(), "larger than 64 MiB"},
		"really big":   {big.Bytes(), "larger than 64 MiB"},
	}
	for name, tc := range tests {
		_, err := parseOnePUX(tc.data, importOptions{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	if b, err := parseOnePUX(onePUXZip(t, `{"accounts":[]}`), importOptions{}); err != nil || len(b.secrets) != 0 {
		t.Errorf("empty export: %v, %v", b, err)
	}
}

func TestImportOnePUXFromStdinNoReminder(t *testing.T) {
	isolate(t)
	code, stdout, stderr := harness{stdin: string(onePUXZip(t, onePUXFixture))}.run(t, "import", "-", "--format", "1password-1pux")
	if code != 0 || !strings.Contains(stdout, "Imported 4, replaced 0, skipped 0") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "plain text") {
		t.Errorf("stdin import printed the reminder:\n%s", stderr)
	}
}

func TestImportOnePUXEndToEnd(t *testing.T) {
	isolate(t)
	if err := store.SaveSecret(store.SecretMeta{Title: "Recovery", Created: "2026-01-01"}, "mine"); err != nil {
		t.Fatal(err)
	}
	before, _ := store.LoadMetadata()
	file := tempFile(t, string(onePUXZip(t, onePUXFixture)))

	code, stdout, stderr := harness{}.run(t, "import", file, "--format", "1password-1pux", "--dry-run")
	if code != 0 || !strings.Contains(stdout, "Dry run, nothing written") {
		t.Fatalf("dry run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if after, _ := store.LoadMetadata(); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed the vault: %+v", after)
	}

	code, stdout, stderr = harness{}.run(t, "import", file, "--format", "1password-1pux")
	if code != 0 || !strings.Contains(stdout, "Imported 3, replaced 0, skipped 1") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, want := range []string{"Not imported (", "not imported:", "plain text"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	if v, _ := store.GetSecretValue("Site"); v != "pw-one\nline2" {
		t.Errorf("Site = %q", v)
	}
	if v, _ := store.GetSecretValue("Recovery"); v != "mine" {
		t.Errorf("existing secret was replaced without --overwrite: %q", v)
	}
	assertNoPlaintextUnder(t, "pw-one", "tok-123", "pw-two", "TOTPSEED123", "code-1")
}
