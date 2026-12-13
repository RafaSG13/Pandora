package cli

import (
	"encoding/base64"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// A synthetic KeePass 2 XML export; no real data.
const keepassFixture = `<?xml version="1.0" encoding="utf-8" standalone="yes"?>
<KeePassFile>
<Meta><RecycleBinEnabled>True</RecycleBinEnabled><RecycleBinUUID>BIN1</RecycleBinUUID></Meta>
<Root>
<Group><UUID>G0</UUID><Name>Database</Name>
<Entry><String><Key>Title</Key><Value>Root entry</Value></String><String><Key>Password</Key><Value>rootvalue</Value></String></Entry>
<Group><UUID>G1</UUID><Name>Internet</Name>
<Entry><Tags>Work Stuff;ci</Tags>
<Times><CreationTime>2024-02-03T10:00:00Z</CreationTime><LastModificationTime>2025-06-07T08:09:10Z</LastModificationTime><ExpiryTime>2030-01-02T00:00:00Z</ExpiryTime><Expires>True</Expires></Times>
<String><Key>Title</Key><Value>  Mail  </Value></String>
<String><Key>UserName</Key><Value>me@example.test</Value></String>
<String><Key>Password</Key><Value>p@ss
word</Value></String>
<String><Key>URL</Key><Value>https://mail.example.test</Value></String>
<String><Key>Notes</Key><Value>line one
line two</Value></String>
<String><Key>otp</Key><Value>otpauth://totp/x?secret=ABCSEED</Value></String>
<String><Key>Pin</Key><Value>1234pin</Value></String>
<Binary><Key>a.txt</Key><Value Ref="0"/></Binary>
<History><Entry><String><Key>Password</Key><Value>oldvalue</Value></String></Entry></History>
</Entry>
<Entry><String><Key>Title</Key><Value>Mail</Value></String><String><Key>Password</Key><Value>second</Value></String>
<Times><Expires>False</Expires><ExpiryTime>2031-01-01T00:00:00Z</ExpiryTime></Times></Entry>
<Entry><String><Key>Title</Key><Value>No password</Value></String></Entry>
<Group><UUID>G2</UUID><Name>Email</Name>
<Entry><String><Key>Title</Key><Value>Deep</Value></String><String><Key>Password</Key><Value>deepvalue</Value></String></Entry>
</Group>
</Group>
<Group><UUID>BIN1</UUID><Name>Recycle Bin</Name>
<Entry><String><Key>Title</Key><Value>Trashed</Value></String><String><Key>Password</Key><Value>trashvalue</Value></String></Entry>
</Group>
</Group>
</Root>
</KeePassFile>`

func TestParseKeePassXMLMapping(t *testing.T) {
	batch, err := parseKeePassXML([]byte(keepassFixture), importOptions{})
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
	today := batch.secrets[0].Created
	want := []row{
		{"Root entry", "", "", "", "rootvalue", nil, today, "", ""},
		{"Mail", "Internet", "me@example.test", "line one line two | url: https://mail.example.test", "p@ss\nword", []string{"ci", "work-stuff"}, "2024-02-03", "2025-06-07", "2030-01-02"},
		{"Mail (2)", "Internet", "", "", "second", nil, today, "", ""},
		{"Deep", "Internet/Email", "", "", "deepvalue", nil, today, "", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("secrets:\n got %q\nwant %q", got, want)
	}
	if len(batch.skipped) != 1 || !strings.HasPrefix(batch.skipped[0], `"No password": entry without a password`) {
		t.Errorf("skipped = %q", batch.skipped)
	}
	notes := strings.Join(batch.notes, "\n")
	for _, w := range []string{
		`"Mail": not imported: TOTP seed, 1 custom fields, 1 attachments, 1 old versions`,
		`imported as "Mail (2)"`,
		"1 entries in the Recycle Bin not imported",
	} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes lack %q: %q", w, batch.notes)
		}
	}
	for _, s := range append(append([]string{}, batch.skipped...), batch.notes...) {
		for _, secret := range []string{"p@ss", "rootvalue", "second", "deepvalue", "trashvalue", "ABCSEED", "1234pin", "oldvalue"} {
			if strings.Contains(s, secret) {
				t.Errorf("report line %q leaks %q", s, secret)
			}
		}
	}
}

func TestParseKeePassXMLUnnamedEntryAndRecycleBinOff(t *testing.T) {
	src := `<KeePassFile><Meta><RecycleBinEnabled>False</RecycleBinEnabled><RecycleBinUUID>B</RecycleBinUUID></Meta><Root><Group><Name>R</Name>` +
		`<Entry><String><Key>UserName</Key><Value>u</Value></String></Entry>` +
		`<Group><UUID>B</UUID><Name>Bin</Name><Entry><String><Key>Title</Key><Value>kept</Value></String><String><Key>Password</Key><Value>v</Value></String></Entry></Group>` +
		`</Group></Root></KeePassFile>`
	batch, err := parseKeePassXML([]byte(src), importOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.secrets) != 1 || batch.secrets[0].Category != "Bin" {
		t.Errorf("secrets = %+v", batch.secrets)
	}
	if len(batch.skipped) != 1 || !strings.HasPrefix(batch.skipped[0], "entry #1: entry without a password") {
		t.Errorf("skipped = %q", batch.skipped)
	}
}

func TestKeepassDate(t *testing.T) {
	kdbx4 := func(secs uint64) string {
		b := make([]byte, 8)
		binary.LittleEndian.PutUint64(b, secs)
		return base64.StdEncoding.EncodeToString(b)
	}
	// 2024-02-03T00:00:00Z is 63842... seconds after 0001-01-01.
	const unix2024 = 1706918400
	tests := []struct{ in, want string }{
		{"2024-02-03T10:00:00Z", "2024-02-03"},
		{"2024-02-03", "2024-02-03"},
		{kdbx4(unix2024 + 62135596800), "2024-02-03"},
		{kdbx4(0), ""}, // year 1
		{kdbx4(^uint64(0)), ""},
		{kdbx4(1 << 62), ""},
		{"", ""},
		{"garbage", ""},
		{"0000-00-00T00:00:00Z", ""},
		{base64.StdEncoding.EncodeToString([]byte("short")), ""},
	}
	for _, tc := range tests {
		if got := keepassDate(tc.in); got != tc.want {
			t.Errorf("keepassDate(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseKeePassXMLRejectsWrongFiles(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"protected", `<KeePassFile><Root><Group><Entry><String><Key>Password</Key><Value Protected="true">x</Value></String></Entry></Group></Root></KeePassFile>`, "protected"},
		{"protected in history", `<KeePassFile><Root><Group><Entry><History><Entry><String><Key>Password</Key><Value Protected="True">x</Value></String></Entry></History></Entry></Group></Root></KeePassFile>`, "protected"},
		{"broken xml", "<KeePassFile>\n<Root>\n<Group></Root>", "line 3"},
		{"other xml", `<html><body/></html>`, "not a KeePass XML export"},
		{"no root", `<KeePassFile><Meta/></KeePassFile>`, "not a KeePass XML export"},
		{"json", `{"items":[]}`, "not a KeePass XML export"},
	}
	for _, tc := range tests {
		_, err := parseKeePassXML([]byte(tc.src), importOptions{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestImportKeePassXMLEndToEnd(t *testing.T) {
	isolate(t)
	if err := store.SaveSecret(store.SecretMeta{Title: "Root entry", Created: "2026-01-01"}, "mine"); err != nil {
		t.Fatal(err)
	}
	before, _ := store.LoadMetadata()
	file := tempFile(t, keepassFixture)

	code, stdout, stderr := harness{}.run(t, "import", file, "--format", "keepass-xml", "--dry-run")
	if code != 0 || !strings.Contains(stdout, "Dry run, nothing written") {
		t.Fatalf("dry run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if after, _ := store.LoadMetadata(); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed the vault: %v", after)
	}

	code, stdout, stderr = harness{}.run(t, "import", file, "--format", "keepass-xml")
	if code != 0 || !strings.Contains(stdout, "Imported 3, replaced 0, skipped 1") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, want := range []string{"Not imported (1)", "not imported:", "plain text"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	if v, _ := store.GetSecretValue("Mail"); v != "p@ss\nword" {
		t.Errorf("Mail = %q", v)
	}
	if v, _ := store.GetSecretValue("Root entry"); v != "mine" {
		t.Errorf("existing secret changed: %q", v)
	}
	assertNoPlaintextUnder(t, "p@ss\nword", "deepvalue", "mine")
}
