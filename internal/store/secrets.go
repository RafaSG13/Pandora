// Package store persists secrets in one encrypted vault file in the user's
// config directory: every secret (metadata, value and previous values) is
// sealed on its own under a data key that the master password unlocks. Nothing
// is stored elsewhere and nothing works before Unlock.
package store

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

var (
	// ErrExists is returned when a secret with the requested name already exists.
	ErrExists = errors.New("a secret with that name already exists")
	// ErrNotFound is returned when no secret has the requested name.
	ErrNotFound = errors.New("secret not found")
)

// MaxValueBytes is the largest secret value Pandora stores.
const MaxValueBytes = 32 * 1024

// ErrValueTooLarge is returned when a value exceeds MaxValueBytes.
var ErrValueTooLarge = fmt.Errorf("value is larger than %d KB", MaxValueBytes/1024)

func checkValueSize(value string) error {
	if len(value) > MaxValueBytes {
		return ErrValueTooLarge
	}
	return nil
}

// SecretMeta is the non-sensitive description of a secret. It is persisted as JSON (encrypted); never put values here.
// Dates are YYYY-MM-DD. Updated, Notes, Expires and Tags are optional; writers
// store Tags in the form NormalizeTags returns.
type SecretMeta struct {
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Username string   `json:"username,omitempty"`
	Created  string   `json:"created"`
	Updated  string   `json:"updated,omitempty"`
	Expires  string   `json:"expires,omitempty"`
	Notes    string   `json:"notes,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

// SaveSecret records a new secret with its value. It returns ErrExists if a
// secret with the same title is already recorded and ErrValueTooLarge above
// MaxValueBytes.
func SaveSecret(meta SecretMeta, value string) error {
	if err := prepareMeta(&meta); err != nil {
		return err
	}
	if err := checkValueSize(value); err != nil {
		return err
	}
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	recs, vf, err := loadForUpdate()
	if err != nil {
		return err
	}
	if recordIndex(recs, meta.Title) >= 0 {
		return ErrExists
	}
	id, err := newID()
	if err != nil {
		return err
	}
	now := time.Now().UnixNano()
	return saveRecordsTo(vf, append(recs, record{ID: id, Value: value, Added: now, Modified: now, SecretMeta: meta}))
}

// GetSecretValue returns the value of the secret titled title, or ErrNotFound.
func GetSecretValue(title string) (string, error) {
	recs, err := loadRecords()
	if err != nil {
		return "", err
	}
	i := recordIndex(recs, title)
	if i < 0 {
		return "", ErrNotFound
	}
	return recs[i].Value, nil
}

// UpdateSecret changes the secret recorded as oldTitle. meta.Title,
// meta.Category, meta.Username, meta.Expires, meta.Notes and meta.Tags replace the stored fields;
// meta.Created is ignored and the original date is kept, and Updated is set to
// today. A non-nil newValue replaces the stored value; nil keeps it. Renaming
// to a title that is already in use returns ErrExists. The replaced value is
// kept as a previous version when SetHistoryDepth enables history (and is
// dropped past that depth); setting the value it already has changes nothing
// but the metadata.
func UpdateSecret(oldTitle string, meta SecretMeta, newValue *string) error {
	_, err := updateRecord(oldTitle, newValue, true, func(m *SecretMeta) { *m = meta })
	return err
}

// EditSecret changes the secret titled title in place: edit receives a copy of
// its current metadata and changes the fields it wants; Created is kept and
// Updated set to today. A non-nil newValue replaces the value as in
// UpdateSecret. Nothing is written, and changed is false, when neither the
// metadata nor the value changes. Errors: ErrNotFound, ErrExists (rename onto
// a used title), ErrValueTooLarge, and the validation errors of SaveSecret.
func EditSecret(title string, newValue *string, edit func(*SecretMeta)) (changed bool, err error) {
	return updateRecord(title, newValue, false, edit)
}

// updateRecord loads the vault under the lock, applies apply to a copy of the
// metadata of the secret titled title, validates it and saves. A non-nil
// newValue replaces the value (the old one goes to history). With always false,
// nothing is written when neither the metadata nor the value changed.
func updateRecord(title string, newValue *string, always bool, apply func(*SecretMeta)) (changed bool, err error) {
	if newValue != nil {
		if err := checkValueSize(*newValue); err != nil {
			return false, err
		}
	}
	release, err := lockVault()
	if err != nil {
		return false, err
	}
	defer release()
	recs, vf, err := loadForUpdate()
	if err != nil {
		return false, err
	}
	idx := recordIndex(recs, title)
	if idx < 0 {
		return false, ErrNotFound
	}
	cur := recs[idx].SecretMeta
	meta := cur
	meta.Tags = slices.Clone(cur.Tags)
	apply(&meta)
	if err := prepareMeta(&meta); err != nil {
		return false, err
	}
	meta.Created = cur.Created
	valueChanged := newValue != nil && *newValue != recs[idx].Value
	if !always && !valueChanged && sameMeta(meta, cur) {
		return false, nil
	}
	if meta.Title != title && recordIndex(recs, meta.Title) >= 0 {
		return false, ErrExists
	}
	today := time.Now().Format(DateLayout)
	if valueChanged {
		recs[idx].replaceValue(*newValue, today)
	}
	meta.Updated = today
	recs[idx].SecretMeta = meta
	recs[idx].Modified = time.Now().UnixNano()
	return true, saveRecordsTo(vf, recs)
}

// sameMeta reports whether a and b describe the same secret, ignoring Updated
// and Created; nil and empty tags are equal.
func sameMeta(a, b SecretMeta) bool {
	return a.Title == b.Title && a.Category == b.Category && a.Username == b.Username &&
		a.Expires == b.Expires && a.Notes == b.Notes && slices.Equal(a.Tags, b.Tags)
}

// DeleteSecret removes the secret titled title, with its previous values.
func DeleteSecret(title string) error {
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	recs, vf, err := loadForUpdate()
	if err != nil {
		return err
	}
	idx := recordIndex(recs, title)
	if idx < 0 {
		return ErrNotFound
	}
	return saveRecordsTo(vf, slices.Delete(recs, idx, idx+1))
}

// LoadMetadata reads all secret metadata, ordered by creation date and then
// title. An empty vault yields an empty slice; a locked one ErrLocked.
// Entries sharing a title are collapsed to the last one.
func LoadMetadata() ([]SecretMeta, error) {
	recs, err := loadRecords()
	if err != nil {
		return nil, err
	}
	items := make([]SecretMeta, 0, len(recs))
	at := make(map[string]int, len(recs))
	for _, r := range recs {
		if i, dup := at[r.Title]; dup {
			items[i] = r.SecretMeta
		} else {
			at[r.Title] = len(items)
			items = append(items, r.SecretMeta)
		}
	}
	return items, nil
}
