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
	recs, err := loadRecords()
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
	return saveRecords(append(recs, record{ID: id, Value: value, Added: now, Modified: now, SecretMeta: meta}))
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
	if err := prepareMeta(&meta); err != nil {
		return err
	}
	if newValue != nil {
		if err := checkValueSize(*newValue); err != nil {
			return err
		}
	}
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	recs, err := loadRecords()
	if err != nil {
		return err
	}
	idx := recordIndex(recs, oldTitle)
	if idx < 0 {
		return ErrNotFound
	}
	if meta.Title != oldTitle && recordIndex(recs, meta.Title) >= 0 {
		return ErrExists
	}
	today := time.Now().Format(DateLayout)
	if newValue != nil && *newValue != recs[idx].Value {
		recs[idx].replaceValue(*newValue, today)
	}
	meta.Created = recs[idx].Created
	meta.Updated = today
	recs[idx].SecretMeta = meta
	recs[idx].Modified = time.Now().UnixNano()
	return saveRecords(recs)
}

// DeleteSecret removes the secret titled title, with its previous values.
func DeleteSecret(title string) error {
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	recs, err := loadRecords()
	if err != nil {
		return err
	}
	idx := recordIndex(recs, title)
	if idx < 0 {
		return ErrNotFound
	}
	return saveRecords(slices.Delete(recs, idx, idx+1))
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
	for _, r := range recs {
		if i := indexOf(items, r.Title); i >= 0 {
			items[i] = r.SecretMeta
		} else {
			items = append(items, r.SecretMeta)
		}
	}
	return items, nil
}

func indexOf(items []SecretMeta, title string) int {
	for i, m := range items {
		if m.Title == title {
			return i
		}
	}
	return -1
}
