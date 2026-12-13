package cli

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/RafaSG13/Pandora/internal/store"
)

// onePUXMaxData bounds export.data, the only member of the archive that is read.
const onePUXMaxData = 64 << 20

type onePUXExport struct {
	Accounts []struct {
		Vaults []struct {
			Attrs struct {
				Name string `json:"name"`
			} `json:"attrs"`
			Items []onePUXItem `json:"items"`
		} `json:"vaults"`
	} `json:"accounts"`
}

type onePUXItem struct {
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
	State        string `json:"state"`
	CategoryUUID string `json:"categoryUuid"`
	Overview     struct {
		Title string   `json:"title"`
		URL   string   `json:"url"`
		Tags  []string `json:"tags"`
	} `json:"overview"`
	Details struct {
		LoginFields []struct {
			Value       string `json:"value"`
			Designation string `json:"designation"`
			FieldType   string `json:"fieldType"`
		} `json:"loginFields"`
		NotesPlain string `json:"notesPlain"`
		Password   string `json:"password"`
		Sections   []struct {
			Fields []struct {
				Value map[string]json.RawMessage `json:"value"`
			} `json:"fields"`
		} `json:"sections"`
		PasswordHistory []json.RawMessage `json:"passwordHistory"`
	} `json:"details"`
}

// onePUXDate formats epoch seconds as a Pandora date; "" when unusable.
func onePUXDate(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).UTC().Format(store.DateLayout)
}

// parseOnePUX reads a 1Password 1PUX export (a ZIP holding export.data). It
// works in memory only. Logins and passwords become secrets whose value is the
// password, secure notes become secrets whose value is the note; the vault
// name is the category. Everything else is skipped or reported.
func parseOnePUX(data []byte, _ importOptions) (*importBatch, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("not a 1PUX export: not a ZIP archive")
	}
	var file *zip.File
	for _, f := range zr.File {
		if f.Name == "export.data" {
			file = f
			break
		}
	}
	if file == nil {
		return nil, errors.New("not a 1PUX export: no export.data")
	}
	tooBig := errors.New("not a 1PUX export: export.data is larger than 64 MiB")
	if file.UncompressedSize64 > onePUXMaxData {
		return nil, tooBig
	}
	rc, err := file.Open()
	if err != nil {
		return nil, errors.New("not a 1PUX export: export.data cannot be read")
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, onePUXMaxData+1))
	if err != nil {
		return nil, errors.New("not a 1PUX export: export.data cannot be read")
	}
	if len(raw) > onePUXMaxData {
		return nil, tooBig
	}
	var doc onePUXExport
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, errors.New("not a 1PUX export: export.data is not valid JSON")
	}
	if doc.Accounts == nil {
		return nil, errors.New("not a 1PUX export: no accounts list")
	}

	today := time.Now().Format(store.DateLayout)
	batch := &importBatch{}
	used := map[string]bool{}
	n := 0
	for _, acc := range doc.Accounts {
		for _, vault := range acc.Vaults {
			category := oneLine(vault.Attrs.Name)
			for _, it := range vault.Items {
				n++
				title := strings.TrimSpace(it.Overview.Title)
				label := fmt.Sprintf("%q", title)
				if title == "" {
					label = fmt.Sprintf("item #%d", n)
				}
				d := it.Details
				var value, username, notes string
				switch it.CategoryUUID {
				case "001":
					seen := false
					for _, f := range d.LoginFields {
						switch f.Designation {
						case "password":
							if !seen {
								value, seen = f.Value, true
							}
						case "username":
							if username == "" {
								username = oneLine(f.Value)
							}
						}
					}
					if value == "" {
						batch.skip(label, errors.New("login without a password"))
						continue
					}
					notes = loginNotes(d.NotesPlain, it.Overview.URL)
				case "005":
					if d.Password == "" {
						batch.skip(label, errors.New("empty password"))
						continue
					}
					value = d.Password
					notes = loginNotes(d.NotesPlain, it.Overview.URL)
				case "003":
					if strings.TrimSpace(d.NotesPlain) == "" {
						batch.skip(label, errors.New("empty secure note"))
						continue
					}
					value = d.NotesPlain
				default:
					batch.skip(label, fmt.Errorf("unsupported 1Password category %q", it.CategoryUUID))
					continue
				}

				raw := it.Overview.Tags
				if it.State == "archived" {
					raw = append(append([]string{}, raw...), archivedTag)
				}
				tags := batch.importTags(label, raw)

				var what []string
				totp, custom, files := false, 0, 0
				for _, sec := range d.Sections {
					for _, f := range sec.Fields {
						_, isTOTP := f.Value["totp"]
						_, isFile := f.Value["file"]
						switch {
						case isTOTP:
							totp = true
						case isFile:
							files++
						default:
							custom++
						}
					}
				}
				for _, f := range d.LoginFields {
					if f.Designation == "" && f.FieldType != "C" && f.Value != "" {
						custom++
					}
				}
				if totp {
					what = append(what, "TOTP seed")
				}
				if custom > 0 {
					what = append(what, fmt.Sprintf("%d custom fields", custom))
				}
				if files > 0 {
					what = append(what, fmt.Sprintf("%d attachments", files))
				}
				if len(d.PasswordHistory) > 0 {
					what = append(what, fmt.Sprintf("%d old passwords", len(d.PasswordHistory)))
				}
				batch.dropped(label, what...)

				batch.addUnique(label, exportSecret{
					SecretMeta: store.SecretMeta{
						Title:    title,
						Category: category,
						Username: username,
						Notes:    notes,
						Tags:     tags,
						Created:  onePUXDate(it.CreatedAt),
						Updated:  onePUXDate(it.UpdatedAt),
					},
					Value: &value,
				}, today, used)
			}
		}
	}
	return batch, nil
}
