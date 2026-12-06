package store

import (
	"slices"
	"time"
)

// Restore is one secret to bring back with RestoreSecrets. A nil Value keeps
// the value of an existing secret; a new secret without one gets an empty value.
type Restore struct {
	Meta  SecretMeta
	Value *string
}

// RestoreSecrets records every entry's metadata exactly as given (replacing
// any entry with the same title and keeping its dates) and stores the values
// that are present; a replaced value becomes a previous version like with
// UpdateSecret. The vault is written once, so vault.json.bak holds the state
// from before the whole batch, and a failure changes nothing.
func RestoreSecrets(entries []Restore) error {
	entries = slices.Clone(entries) // prepareMeta normalises Tags in place
	for i := range entries {
		if err := prepareMeta(&entries[i].Meta); err != nil {
			return err
		}
		if v := entries[i].Value; v != nil {
			if err := checkValueSize(*v); err != nil {
				return err
			}
		}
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
	for _, e := range entries {
		if recordIndex(recs, e.Meta.Title) >= 0 {
			if err := autoBackupLocked(); err != nil {
				return err
			}
			break
		}
	}
	now := time.Now()
	today := now.Format(DateLayout)
	for k, e := range entries {
		i := recordIndex(recs, e.Meta.Title)
		if i < 0 {
			id, err := newID()
			if err != nil {
				return err
			}
			r := record{ID: id, Added: now.UnixNano() + int64(k), SecretMeta: e.Meta}
			r.Modified = r.Added
			if e.Value != nil {
				r.Value = *e.Value
			}
			recs = append(recs, r)
			continue
		}
		if e.Value != nil && *e.Value != recs[i].Value {
			recs[i].replaceValue(*e.Value, today)
		}
		recs[i].SecretMeta = e.Meta
		recs[i].Modified = now.UnixNano()
	}
	return saveRecordsTo(vf, recs)
}
