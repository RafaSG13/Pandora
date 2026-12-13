package cli

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/RafaSG13/Pandora/internal/store"
)

type keepassFile struct {
	XMLName xml.Name `xml:"KeePassFile"`
	Meta    struct {
		RecycleBinEnabled string `xml:"RecycleBinEnabled"`
		RecycleBinUUID    string `xml:"RecycleBinUUID"`
	} `xml:"Meta"`
	Root *struct {
		Groups []keepassGroup `xml:"Group"`
	} `xml:"Root"`
}

type keepassGroup struct {
	UUID    string         `xml:"UUID"`
	Name    string         `xml:"Name"`
	Entries []keepassEntry `xml:"Entry"`
	Groups  []keepassGroup `xml:"Group"`
}

type keepassEntry struct {
	Tags  string `xml:"Tags"`
	Times struct {
		CreationTime         string `xml:"CreationTime"`
		LastModificationTime string `xml:"LastModificationTime"`
		ExpiryTime           string `xml:"ExpiryTime"`
		Expires              string `xml:"Expires"`
	} `xml:"Times"`
	Strings []struct {
		Key   string `xml:"Key"`
		Value struct {
			Text      string `xml:",chardata"`
			Protected string `xml:"Protected,attr"`
		} `xml:"Value"`
	} `xml:"String"`
	Binaries []struct {
		Key string `xml:"Key"`
	} `xml:"Binary"`
	History struct {
		Entries []keepassEntry `xml:"Entry"`
	} `xml:"History"`
}

// parseKeePassXML reads a KeePass 2 (KeePass XML 2.x) or KeePassXC XML export.
// Each entry becomes a secret whose value is its password; the group path
// (without the top group) is the category. The Recycle Bin, TOTP seeds,
// custom fields, attachments and old versions are not imported.
func parseKeePassXML(data []byte, _ importOptions) (*importBatch, error) {
	var f keepassFile
	if err := xml.Unmarshal(data, &f); err != nil {
		var se *xml.SyntaxError
		if errors.As(err, &se) {
			return nil, fmt.Errorf("line %d: not valid XML", se.Line)
		}
		return nil, errors.New("not a KeePass XML export")
	}
	if f.Root == nil {
		return nil, errors.New("not a KeePass XML export")
	}
	if keepassProtected(f.Root.Groups) {
		return nil, errors.New("values are protected (encrypted); export again as XML from KeePass (File > Export > KeePass XML (2.x)) or KeePassXC (Database > Export > XML)")
	}
	w := &keepassWalk{
		batch: &importBatch{},
		used:  map[string]bool{},
		today: time.Now().Format(store.DateLayout),
	}
	if strings.EqualFold(strings.TrimSpace(f.Meta.RecycleBinEnabled), "true") {
		w.bin = strings.TrimSpace(f.Meta.RecycleBinUUID)
	}
	for i := range f.Root.Groups {
		w.group(&f.Root.Groups[i], "")
	}
	if w.binned > 0 {
		w.batch.notes = append(w.batch.notes, fmt.Sprintf("%d entries in the Recycle Bin not imported", w.binned))
	}
	return w.batch, nil
}

func keepassProtected(groups []keepassGroup) bool {
	for i := range groups {
		if keepassEntriesProtected(groups[i].Entries) || keepassProtected(groups[i].Groups) {
			return true
		}
	}
	return false
}

func keepassEntriesProtected(entries []keepassEntry) bool {
	for i := range entries {
		for _, s := range entries[i].Strings {
			if strings.EqualFold(strings.TrimSpace(s.Value.Protected), "true") {
				return true
			}
		}
		if keepassEntriesProtected(entries[i].History.Entries) {
			return true
		}
	}
	return false
}

func keepassCount(g *keepassGroup) int {
	n := len(g.Entries)
	for i := range g.Groups {
		n += keepassCount(&g.Groups[i])
	}
	return n
}

type keepassWalk struct {
	batch  *importBatch
	used   map[string]bool
	today  string
	bin    string
	binned int
	n      int
}

// group visits g's entries, then its subgroups. path is g's category.
func (w *keepassWalk) group(g *keepassGroup, path string) {
	if w.bin != "" && strings.TrimSpace(g.UUID) == w.bin {
		w.binned += keepassCount(g)
		return
	}
	for i := range g.Entries {
		w.entry(&g.Entries[i], path)
	}
	for i := range g.Groups {
		sub := &g.Groups[i]
		p := path
		if name := oneLine(sub.Name); name != "" {
			if p != "" {
				p += "/"
			}
			p += name
		}
		w.group(sub, p)
	}
}

func (w *keepassWalk) entry(e *keepassEntry, category string) {
	w.n++
	fields := map[string]string{}
	var otp bool
	custom := 0
	for _, s := range e.Strings {
		switch s.Key {
		case "Title", "UserName", "Password", "URL", "Notes":
			if _, seen := fields[s.Key]; !seen {
				fields[s.Key] = s.Value.Text
			}
		case "otp", "TOTP Seed", "TOTP Settings":
			otp = true
		default:
			if strings.HasPrefix(s.Key, "TimeOtp-") {
				otp = true
			} else {
				custom++
			}
		}
	}
	title := strings.TrimSpace(fields["Title"])
	label := fmt.Sprintf("%q", title)
	if title == "" {
		label = fmt.Sprintf("entry #%d", w.n)
	}
	password := fields["Password"]
	if password == "" {
		w.batch.skip(label, errors.New("entry without a password"))
		return
	}
	tags := w.batch.importTags(label, strings.FieldsFunc(e.Tags, func(r rune) bool { return r == ';' || r == ',' }))
	var what []string
	if otp {
		what = append(what, "TOTP seed")
	}
	if custom > 0 {
		what = append(what, fmt.Sprintf("%d custom fields", custom))
	}
	if len(e.Binaries) > 0 {
		what = append(what, fmt.Sprintf("%d attachments", len(e.Binaries)))
	}
	if len(e.History.Entries) > 0 {
		what = append(what, fmt.Sprintf("%d old versions", len(e.History.Entries)))
	}
	w.batch.dropped(label, what...)
	meta := store.SecretMeta{
		Title:    title,
		Category: category,
		Username: oneLine(fields["UserName"]),
		Notes:    loginNotes(fields["Notes"], fields["URL"]),
		Tags:     tags,
		Created:  keepassDate(e.Times.CreationTime),
		Updated:  keepassDate(e.Times.LastModificationTime),
	}
	if strings.EqualFold(strings.TrimSpace(e.Times.Expires), "true") {
		meta.Expires = keepassDate(e.Times.ExpiryTime)
	}
	w.batch.addUnique(label, exportSecret{SecretMeta: meta, Value: &password}, w.today, w.used)
}

// keepassDate converts a KeePass time to YYYY-MM-DD: either ISO 8601
// (KDBX3 and KeePassXC) or base64 of little-endian seconds since 0001-01-01
// (KDBX4). Anything else yields "".
func keepassDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		if _, err := store.ParseDate(s[:10]); err == nil {
			return s[:10]
		}
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 8 {
		return ""
	}
	secs := int64(binary.LittleEndian.Uint64(b))
	// Seconds from 0001-01-01 to the Unix epoch; the range check keeps the
	// subtraction and time.Unix far from overflow.
	if secs < 0 || secs > 253402300799 {
		return ""
	}
	t := time.Unix(secs-62135596800, 0).UTC()
	if t.Year() < 1970 || t.Year() > 9999 {
		return ""
	}
	return t.Format(store.DateLayout)
}
