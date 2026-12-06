package store

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// version is a previous value of a secret.
type version struct {
	Value    string `json:"value"`
	Replaced string `json:"replaced,omitempty"` // YYYY-MM-DD the value stopped being current
}

// ErrNoSuchVersion is returned when a secret has fewer previous values than asked for.
var ErrNoSuchVersion = errors.New("no such version")

var historyDepth atomic.Int32

// SetHistoryDepth sets how many previous values each secret keeps when its
// value is replaced; 0 keeps none. Callers set it once from the config file.
// Lowering it prunes a secret's history the next time that secret's value
// changes. The default is 0 (no history).
func SetHistoryDepth(n int) { historyDepth.Store(int32(max(0, n))) }

// replaceValue makes value current. The old value becomes the newest previous
// version when history is enabled; versions beyond the depth are dropped.
func (r *record) replaceValue(value, today string) {
	depth := int(historyDepth.Load())
	history := make([]version, 0, len(r.History)+1)
	if depth > 0 {
		history = append(history, version{Value: r.Value, Replaced: today})
	}
	history = append(history, r.History...)
	if len(history) > depth {
		history = history[:depth]
	}
	if len(history) == 0 {
		history = nil
	}
	r.Value, r.History = value, history
}

// VersionInfo describes one previous value. The value itself is never part of it.
type VersionInfo struct {
	Replaced string // YYYY-MM-DD the value stopped being current
}

// Versions lists the previous values of the secret titled title, newest
// first: element 0 is the one a restore of "back 1" brings back.
func Versions(title string) ([]VersionInfo, error) {
	recs, err := loadRecords()
	if err != nil {
		return nil, err
	}
	i := recordIndex(recs, title)
	if i < 0 {
		return nil, ErrNotFound
	}
	out := make([]VersionInfo, len(recs[i].History))
	for k, v := range recs[i].History {
		out[k] = VersionInfo{Replaced: v.Replaced}
	}
	return out, nil
}

// VersionCounts returns how many previous values each titled secret has;
// secrets without history are absent.
func VersionCounts() (map[string]int, error) {
	recs, err := loadRecords()
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, r := range recs {
		if len(r.History) > 0 {
			counts[r.Title] = len(r.History)
		}
	}
	return counts, nil
}

// versionRecord finds the record and checks that back (1 = newest previous
// value) exists.
func versionRecord(recs []record, title string, back int) (int, error) {
	i := recordIndex(recs, title)
	if i < 0 {
		return 0, ErrNotFound
	}
	if back < 1 || back > len(recs[i].History) {
		return 0, fmt.Errorf("%w: %q has %d previous values, asked for %d", ErrNoSuchVersion, title, len(recs[i].History), back)
	}
	return i, nil
}

// GetVersion returns the value that was current before the back-th most
// recent replacement (back 1 is the previous value).
func GetVersion(title string, back int) (string, error) {
	recs, err := loadRecords()
	if err != nil {
		return "", err
	}
	i, err := versionRecord(recs, title, back)
	if err != nil {
		return "", err
	}
	return recs[i].History[back-1].Value, nil
}

// RestoreVersion makes a previous value current again. The value it replaces
// becomes the newest previous version, so the restore can itself be undone.
func RestoreVersion(title string, back int) error {
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	recs, vf, err := loadForUpdate()
	if err != nil {
		return err
	}
	i, err := versionRecord(recs, title, back)
	if err != nil {
		return err
	}
	r := &recs[i]
	chosen := r.History[back-1]
	today := time.Now().Format(DateLayout)
	history := make([]version, 0, len(r.History))
	history = append(history, version{Value: r.Value, Replaced: today})
	history = append(history, r.History[:back-1]...)
	history = append(history, r.History[back:]...)
	r.Value, r.History, r.Updated = chosen.Value, history, today
	r.Modified = time.Now().UnixNano()
	return saveRecordsTo(vf, recs)
}
