package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/RafaSG13/Pandora/internal/store"
)

// A synthetic export that follows 1Password 8's CSV header; no real data.
const onePasswordFixture = "\ufeffTITLE,url,Username,PASSWORD,OTPAuth,Favorite,Archived,Tags,Notes,Vault\r\n" +
	"\"  Prod DB  \",https://db.example.test,admin,\"p@ss\nword\",otpauth://totp/x?secret=ABCSEED,true,false,\"Work Stuff,ci\",\"line one\nline two\",Private\r\n" +
	"Prod DB,,,second,,,true,,,\r\n" +
	"No password,https://x.example.test,u,,,,,,,\r\n" +
	",,u,nameless,,,,,,\r\n" +
	"Many tags,,,manyvalue,,,,\"t1,t2,t3,t4,t5,t6,t7,t8,t9,t10,t11,t12\",,\r\n"

func TestParseOnePasswordCSVMapping(t *testing.T) {
	batch, err := parseOnePasswordCSV([]byte(onePasswordFixture), importOptions{})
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
		{"Prod DB", "", "admin", "line one line two | url: https://db.example.test", "p@ss\nword", []string{"ci", "work-stuff"}, today, "", ""},
		{"Prod DB (2)", "", "", "", "second", []string{"archived"}, today, "", ""},
		{"Many tags", "", "", "", "manyvalue", []string{"archived"}[:0:0], today, "", ""},
	}
	// The 12 tags are cut to 10 (sorted order).
	want[2].tags = []string{"t1", "t10", "t11", "t12", "t2", "t3", "t4", "t5", "t6", "t7"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("secrets:\n got %q\nwant %q", got, want)
	}

	if len(batch.skipped) != 2 || !strings.HasPrefix(batch.skipped[0], `"No password": login without a password`) || !strings.HasPrefix(batch.skipped[1], "line 7: empty title") {
		t.Errorf("skipped = %q", batch.skipped)
	}
	notes := strings.Join(batch.notes, "\n")
	for _, w := range []string{`column "Vault" not imported`, `"Prod DB": not imported: TOTP seed`, `imported as "Prod DB (2)"`, `"Many tags": 2 tags not imported (invalid or over the limit of 10)`} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes lack %q: %q", w, batch.notes)
		}
	}
	for _, s := range append(append([]string{}, batch.skipped...), batch.notes...) {
		for _, secret := range []string{"p@ss", "second", "nameless", "ABCSEED", "manyvalue"} {
			if strings.Contains(s, secret) {
				t.Errorf("report line %q leaks %q", s, secret)
			}
		}
	}
}

func TestParseOnePasswordCSVArchivedAndTags(t *testing.T) {
	batch, err := parseOnePasswordCSV([]byte("Title,Password,Archived,Tags\na,x,TRUE,\"b;C d\"\n"), importOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"archived", "b", "c-d"}; !reflect.DeepEqual(batch.secrets[0].Tags, want) {
		t.Errorf("tags = %q, want %q", batch.secrets[0].Tags, want)
	}
}

func TestParseOnePasswordCSVRejectsWrongFiles(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"missing password", "Title,Url\na,b\n", `missing column "password"`},
		{"repeated column", "Title,Password,title\na,b,c\n", `column "title" appears twice`},
		{"unclosed quote", "Title,Password\na,b\nc,\"d\n", "line 3"},
		{"invalid utf-8", "Title,Password\na,\xff\n", "invalid UTF-8"},
		{"bitwarden json", `{"items":[]}`, "line 1"},
		{"empty", "", "empty file"},
	}
	for _, tc := range tests {
		_, err := parseOnePasswordCSV([]byte(tc.src), importOptions{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// assertNoPlaintextUnder fails if any file under the config and home
// directories contains one of values.
func assertNoPlaintextUnder(t *testing.T, values ...string) {
	t.Helper()
	seen := map[string]bool{}
	for _, env := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		dir := os.Getenv(env)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, v := range values {
				if v != "" && strings.Contains(string(data), v) {
					t.Errorf("%s holds a plain-text value", path)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportOnePasswordCSVEndToEnd(t *testing.T) {
	isolate(t)
	if err := store.SaveSecret(store.SecretMeta{Title: "Many tags", Created: "2026-01-01"}, "mine"); err != nil {
		t.Fatal(err)
	}
	before, _ := store.LoadMetadata()
	file := tempFile(t, onePasswordFixture)

	code, stdout, stderr := harness{}.run(t, "import", file, "--format", "1password-csv", "--dry-run")
	if code != 0 || !strings.Contains(stdout, "Dry run, nothing written") {
		t.Fatalf("dry run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if after, _ := store.LoadMetadata(); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed the vault: %v", after)
	}

	code, stdout, stderr = harness{}.run(t, "import", file, "--format", "1password-csv")
	if code != 0 || !strings.Contains(stdout, "Imported 2, replaced 0, skipped 1") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, want := range []string{"Not imported (2)", "not imported:", "plain text"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	if v, _ := store.GetSecretValue("Prod DB"); v != "p@ss\nword" {
		t.Errorf("Prod DB = %q", v)
	}
	if v, _ := store.GetSecretValue("Prod DB (2)"); v != "second" {
		t.Errorf("Prod DB (2) = %q", v)
	}
	if v, _ := store.GetSecretValue("Many tags"); v != "mine" {
		t.Errorf("existing secret changed: %q", v)
	}
	assertNoPlaintextUnder(t, "p@ss\nword", "manyvalue", "mine")
}

// A synthetic export that follows Chrome's CSV header; no real data.
const chromeFixture = "name,url,username,password,note,extra\r\n" +
	"My Site,https://site.example.test/login,me,\"chrome\nvalue\",\"a note\nhere\",x\r\n" +
	",https://news.example.test/path,reader,newsvalue,,\r\n" +
	"github.com,https://github.com/login,one,ghone,,\r\n" +
	"github.com,https://github.com/login,two,ghtwo,,\r\n" +
	"No password,https://x.example.test,u,,,\r\n"

func TestParseChromeCSVMapping(t *testing.T) {
	batch, err := parseChromeCSV([]byte(chromeFixture), importOptions{})
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ title, username, notes, value string }
	var got []row
	for _, s := range batch.secrets {
		if s.Category != "" || len(s.Tags) != 0 || s.Updated != "" || s.Expires != "" {
			t.Errorf("%q has category, tags or dates: %+v", s.Title, s.SecretMeta)
		}
		got = append(got, row{s.Title, s.Username, s.Notes, *s.Value})
	}
	want := []row{
		{"My Site", "me", "a note here | url: https://site.example.test/login", "chrome\nvalue"},
		{"news.example.test", "reader", "url: https://news.example.test/path", "newsvalue"},
		{"github.com", "one", "url: https://github.com/login", "ghone"},
		{"github.com (2)", "two", "url: https://github.com/login", "ghtwo"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if len(batch.skipped) != 1 || !strings.HasPrefix(batch.skipped[0], `"No password": `) {
		t.Errorf("skipped = %q", batch.skipped)
	}
	var notes []string
	notes = append(notes, batch.notes...)
	for _, p := range []string{`column "extra" not imported`, `"github.com": duplicate name, imported as "github.com (2)"`} {
		if !slices.Contains(notes, p) {
			t.Errorf("notes lack %q: %q", p, notes)
		}
	}
	for _, line := range append(notes, batch.skipped...) {
		for _, v := range []string{"chrome", "newsvalue", "ghone", "ghtwo"} {
			if strings.Contains(line, v) {
				t.Errorf("%q leaks a value", line)
			}
		}
	}
}

func TestParseChromeCSVWithoutNoteColumn(t *testing.T) {
	batch, err := parseChromeCSV([]byte("Name,URL,Username,Password\na,https://a.example.test,u,p\n,,u,q\n"), importOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.secrets) != 1 || batch.secrets[0].Notes != "url: https://a.example.test" {
		t.Errorf("secrets = %+v", batch.secrets)
	}
	if len(batch.skipped) != 1 || !strings.HasPrefix(batch.skipped[0], "line 3: ") || !strings.Contains(batch.skipped[0], "empty title") {
		t.Errorf("skipped = %q", batch.skipped)
	}
}

func TestParseChromeCSVRejectsWrongFiles(t *testing.T) {
	for _, src := range []string{"name,username,password\na,b,c\n", "", "name,url,username,password\na,\"x\n"} {
		if _, err := parseChromeCSV([]byte(src), importOptions{}); err == nil {
			t.Errorf("%q: no error", src)
		}
	}
	_, err := parseChromeCSV([]byte("name,username,password\na,b,c\n"), importOptions{})
	if err == nil || !strings.Contains(err.Error(), `missing column "url"`) {
		t.Errorf("err = %v", err)
	}
}

func TestImportChromeCSVEndToEnd(t *testing.T) {
	isolate(t)
	if err := store.SaveSecret(store.SecretMeta{Title: "My Site", Created: "2026-01-01"}, "mine"); err != nil {
		t.Fatal(err)
	}
	before, _ := store.LoadMetadata()
	file := tempFile(t, chromeFixture)

	code, stdout, stderr := harness{}.run(t, "import", file, "--format", "chrome-csv", "--dry-run")
	if code != 0 || !strings.Contains(stdout, "Dry run, nothing written") {
		t.Fatalf("dry run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if after, _ := store.LoadMetadata(); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed the vault: %v", after)
	}

	code, stdout, stderr = harness{}.run(t, "import", file, "--format", "chrome-csv")
	if code != 0 || !strings.Contains(stdout, "Imported 3, replaced 0, skipped 1") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, want := range []string{"Not imported (1)", `column "extra" not imported`, "plain text"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	if v, _ := store.GetSecretValue("github.com (2)"); v != "ghtwo" {
		t.Errorf("github.com (2) = %q", v)
	}
	if v, _ := store.GetSecretValue("My Site"); v != "mine" {
		t.Errorf("existing secret changed: %q", v)
	}
	assertNoPlaintextUnder(t, "chrome\nvalue", "newsvalue", "ghone", "mine")
}
