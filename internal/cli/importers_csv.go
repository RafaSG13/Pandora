package cli

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RafaSG13/Pandora/internal/store"
)

// csvTable is a parsed CSV file with a header row.
type csvTable struct {
	col     map[string]int // lower-cased, trimmed header -> index
	rows    [][]string
	line    []int    // line where each row starts
	unknown []string // non-empty header names not in required/known, as written
}

// readCSV parses data as a CSV file of the given kind. Errors never include
// file content, only line numbers and column names.
func readCSV(data []byte, kind string, required, known []string) (*csvTable, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("not a text file: invalid UTF-8")
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = 0
	fail := func(err error) (*csvTable, error) {
		var pe *csv.ParseError
		if errors.As(err, &pe) {
			return nil, fmt.Errorf("line %d: %v", pe.StartLine, pe.Err)
		}
		return nil, err
	}

	header, err := r.Read()
	if errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("not a %s: empty file", kind)
	}
	if err != nil {
		return fail(err)
	}
	t := &csvTable{col: make(map[string]int, len(header))}
	for i, h := range header {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		name := strings.ToLower(h)
		if _, dup := t.col[name]; dup {
			return nil, fmt.Errorf("not a %s: column %q appears twice", kind, name)
		}
		t.col[name] = i
		if !slices.Contains(required, name) && !slices.Contains(known, name) {
			t.unknown = append(t.unknown, h)
		}
	}
	for _, name := range required {
		if _, ok := t.col[name]; !ok {
			return nil, fmt.Errorf("not a %s: missing column %q", kind, name)
		}
	}
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return t, nil
		}
		if err != nil {
			return fail(err)
		}
		line, _ := r.FieldPos(0)
		t.rows = append(t.rows, row)
		t.line = append(t.line, line)
	}
}

// get returns the named column of row, or "" when the column is absent.
func (t *csvTable) get(row []string, name string) string {
	if i, ok := t.col[name]; ok && i < len(row) {
		return row[i]
	}
	return ""
}

// parseOnePasswordCSV reads a 1Password 8 CSV export. A login becomes a
// secret whose value is its password; the user name, notes and URL are kept,
// tags are normalised and archived items get the tag "archived". TOTP seeds
// are never imported.
func parseOnePasswordCSV(data []byte, _ importOptions) (*importBatch, error) {
	const kind = "1Password CSV export"
	t, err := readCSV(data, kind, []string{"title", "password"},
		[]string{"url", "username", "otpauth", "favorite", "archived", "tags", "notes"})
	if err != nil {
		return nil, err
	}
	today := time.Now().Format(store.DateLayout)
	batch := &importBatch{}
	for _, name := range t.unknown {
		batch.notes = append(batch.notes, fmt.Sprintf("column %q not imported", name))
	}
	used := map[string]bool{}
	for i, row := range t.rows {
		title := strings.TrimSpace(t.get(row, "title"))
		label := fmt.Sprintf("%q", title)
		if title == "" {
			label = fmt.Sprintf("line %d", t.line[i])
		}
		password := t.get(row, "password")
		if password == "" {
			batch.skip(label, errors.New("login without a password"))
			continue
		}
		raw := strings.FieldsFunc(t.get(row, "tags"), func(r rune) bool { return r == ',' || r == ';' })
		if strings.EqualFold(strings.TrimSpace(t.get(row, "archived")), "true") {
			raw = append(raw, archivedTag)
		}
		tags := batch.importTags(label, raw)
		if t.get(row, "otpauth") != "" {
			batch.dropped(label, "TOTP seed")
		}
		batch.addUnique(label, exportSecret{
			SecretMeta: store.SecretMeta{
				Title:    title,
				Username: oneLine(t.get(row, "username")),
				Notes:    loginNotes(t.get(row, "notes"), t.get(row, "url")),
				Tags:     tags,
			},
			Value: &password,
		}, today, used)
	}
	return batch, nil
}

// parseChromeCSV reads a Chrome (or Edge) password CSV export. A login
// becomes a secret whose value is its password; the user name, note and URL
// are kept. A login without a name is titled with the host of its URL.
func parseChromeCSV(data []byte, _ importOptions) (*importBatch, error) {
	const kind = "Chrome password CSV"
	t, err := readCSV(data, kind, []string{"name", "url", "username", "password"}, []string{"note"})
	if err != nil {
		return nil, err
	}
	today := time.Now().Format(store.DateLayout)
	batch := &importBatch{}
	for _, name := range t.unknown {
		batch.notes = append(batch.notes, fmt.Sprintf("column %q not imported", name))
	}
	used := map[string]bool{}
	for i, row := range t.rows {
		rawURL := t.get(row, "url")
		title := strings.TrimSpace(t.get(row, "name"))
		if title == "" {
			if u, err := url.Parse(strings.TrimSpace(rawURL)); err == nil {
				title = u.Hostname()
			}
		}
		label := fmt.Sprintf("%q", title)
		if title == "" {
			label = fmt.Sprintf("line %d", t.line[i])
		}
		password := t.get(row, "password")
		if password == "" {
			batch.skip(label, errors.New("login without a password"))
			continue
		}
		batch.addUnique(label, exportSecret{
			SecretMeta: store.SecretMeta{
				Title:    title,
				Username: oneLine(t.get(row, "username")),
				Notes:    loginNotes(t.get(row, "note"), rawURL),
			},
			Value: &password,
		}, today, used)
	}
	return batch, nil
}
