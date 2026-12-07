package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"
)

// MergeKind is what a merge reports about one secret.
type MergeKind int

const (
	// MergeConflict: changed differently on both sides. The newer change is
	// kept; the other value is the newest previous value.
	MergeConflict MergeKind = iota + 1
	// MergeKeptEdited: deleted on one side, changed on the other; kept.
	MergeKeptEdited
	// MergeRenamed: added on both sides under one title; the merged-in one
	// is renamed.
	MergeRenamed
	// MergeMayHaveReturned: merged without a base and on one side only;
	// kept, so a deletion may be undone.
	MergeMayHaveReturned
)

// MergeNote reports one secret a merge had to decide about. It never holds a value.
type MergeNote struct {
	Kind  MergeKind
	Title string // title in the merged vault
	From  string // MergeRenamed: the title it had in the merged-in file
}

// MergeResult describes a merge. It never holds a value.
type MergeResult struct {
	Notes         []MergeNote
	Changed       bool // the target file was rewritten
	NoBase        bool // merged without a usable base (two-way)
	OtherPassword bool // the vault now uses the master password of a merged-in file
	KeptPassword  bool // no base and different master passwords: the target's was kept
	// Leftover lists what the merge could not clean up after the write: the
	// paths of conflict copies that could not be deleted, and
	// "vault.json.bak: <error>" when the backup still holds the previous
	// master password.
	Leftover []string
}

var (
	// ErrMergeKeyMismatch is returned (wrapped with the file) when a file to
	// merge uses another data key than the target.
	ErrMergeKeyMismatch = errors.New("the files use different data keys (passwd --rotate-key on one side); nothing was merged")
	// ErrMergeSettingsConflict is returned when the master password or the
	// sharing identity changed differently on both sides.
	ErrMergeSettingsConflict = errors.New("the master password or the sharing identity changed on both sides; nothing was merged")
)

// mergeNote is a MergeNote before the final titles are known.
type mergeNote struct {
	kind MergeKind
	id   string
	from string
}

func recordJSON(r record) []byte {
	b, _ := json.Marshal(r) // a record always marshals
	return b
}

func same(a, b record) bool { return bytes.Equal(recordJSON(a), recordJSON(b)) }

// recordDate is the day r last changed.
func recordDate(r record) string {
	if r.Updated != "" {
		return r.Updated
	}
	return r.Created
}

// newer reports whether a is the newer of two different versions of a
// record. It does not depend on which side is which, so two machines merging
// the same pair agree.
func newer(a, b record) bool {
	if a.Modified != 0 && b.Modified != 0 && a.Modified != b.Modified {
		return a.Modified > b.Modified
	}
	if da, db := recordDate(a), recordDate(b); da != db {
		return da > db
	}
	return bytes.Compare(recordJSON(a), recordJSON(b)) > 0
}

// resolve merges two versions of one record changed on both sides: the newer
// wins and the other's value, then its previous values, join the history
// unless already there. Nothing is pruned.
func resolve(a, b record, today string) record {
	w, l := a, b
	if !newer(a, b) {
		w, l = b, a
	}
	present := map[string]bool{w.Value: true}
	for _, v := range w.History {
		present[v.Value] = true
	}
	history := make([]version, 0, len(w.History)+1+len(l.History))
	if !present[l.Value] {
		history = append(history, version{Value: l.Value, Replaced: today})
		present[l.Value] = true
	}
	history = append(history, w.History...)
	for _, v := range l.History {
		if !present[v.Value] {
			history = append(history, v)
			present[v.Value] = true
		}
	}
	if len(history) == 0 {
		history = nil
	}
	w.History = history
	return w
}

func indexByID(recs []record) map[string]record {
	m := make(map[string]record, len(recs))
	for _, r := range recs {
		m[r.ID] = r
	}
	return m
}

// mergeRecords is the three-way merge by record ID of ours and theirs against
// base (haveBase false: no base, a union).
func mergeRecords(base []record, haveBase bool, ours, theirs []record, now time.Time) ([]record, []MergeNote) {
	bi, oi, ti := indexByID(base), indexByID(ours), indexByID(theirs)
	ids := make([]string, 0, len(ours)+len(theirs))
	for _, r := range ours {
		ids = append(ids, r.ID)
	}
	for _, r := range theirs {
		if _, ok := oi[r.ID]; !ok {
			ids = append(ids, r.ID)
		}
	}
	today := now.Format(DateLayout)
	out := make([]record, 0, len(ids))
	var notes []mergeNote
	for _, id := range ids {
		o, inO := oi[id]
		t, inT := ti[id]
		b, inB := bi[id]
		if inO && inT {
			switch {
			case same(o, t), inB && same(t, b):
				out = append(out, o)
			case inB && same(o, b):
				out = append(out, t)
			default:
				out = append(out, resolve(o, t, today))
				notes = append(notes, mergeNote{kind: MergeConflict, id: id})
			}
			continue
		}
		r := o
		if inT {
			r = t
		}
		switch {
		case inB && same(r, b): // deleted on the other side
		case inB:
			out = append(out, r)
			notes = append(notes, mergeNote{kind: MergeKeptEdited, id: id})
		case haveBase: // added on this side
			out = append(out, r)
		default:
			out = append(out, r)
			notes = append(notes, mergeNote{kind: MergeMayHaveReturned, id: id})
		}
	}
	notes = append(notes, renameDuplicates(out, oi, now)...)

	at := make(map[string]int, len(out))
	for i, r := range out {
		at[r.ID] = i
	}
	result := make([]MergeNote, len(notes))
	for i, n := range notes {
		result[i] = MergeNote{Kind: n.kind, Title: out[at[n.id]].Title, From: n.from}
	}
	sortNotes(result)
	return out, result
}

// sortNotes orders notes by kind, then title.
func sortNotes(notes []MergeNote) {
	sort.SliceStable(notes, func(i, j int) bool {
		if notes[i].Kind != notes[j].Kind {
			return notes[i].Kind < notes[j].Kind
		}
		return notes[i].Title < notes[j].Title
	})
}

// renameDuplicates gives every record whose title another record also has a
// free "Title (n)" title, except one: the record that has the title in ours,
// else the one added first.
func renameDuplicates(recs []record, ours map[string]record, now time.Time) []mergeNote {
	byTitle := map[string][]int{}
	for i, r := range recs {
		byTitle[r.Title] = append(byTitle[r.Title], i)
	}
	var dup []string
	for title, at := range byTitle {
		if len(at) > 1 {
			dup = append(dup, title)
		}
	}
	sort.Strings(dup)
	var notes []mergeNote
	for _, title := range dup {
		at := byTitle[title]
		sort.Slice(at, func(i, j int) bool {
			a, b := recs[at[i]], recs[at[j]]
			if a.Added != b.Added {
				return a.Added < b.Added
			}
			return a.ID < b.ID
		})
		keep := at[0]
		for _, i := range at {
			if o, ok := ours[recs[i].ID]; ok && o.Title == title {
				keep = i
				break
			}
		}
		for _, i := range at {
			if i == keep {
				continue
			}
			n := 2
			for len(byTitle[fmt.Sprintf("%s (%d)", title, n)]) > 0 {
				n++
			}
			renamed := fmt.Sprintf("%s (%d)", title, n)
			byTitle[renamed] = []int{i}
			recs[i].Title = renamed
			recs[i].Modified = now.UnixNano()
			notes = append(notes, mergeNote{kind: MergeRenamed, id: recs[i].ID, from: title})
		}
	}
	return notes
}

func sameCredentials(a, b vaultFile) bool {
	ka, kb := a.KDF, b.KDF
	return ka.Alg == kb.Alg && ka.Time == kb.Time && ka.MemoryKiB == kb.MemoryKiB &&
		ka.Threads == kb.Threads && bytes.Equal(ka.Salt, kb.Salt) && bytes.Equal(a.WrappedKey, b.WrappedKey)
}

// sharingPlain decrypts vf's sharing state; nil when it has none.
func sharingPlain(key []byte, vf vaultFile) ([]byte, error) {
	if len(vf.Sharing) == 0 {
		return nil, nil
	}
	plain, err := open(key, vf.Sharing, []byte(aadSharing))
	if err != nil {
		return nil, corruptSharing("the sharing data was modified or is damaged")
	}
	return plain, nil
}

// mergeHeader merges the master password (KDF and wrapped key) and the
// sharing state of ours and theirs. The records are left to the caller.
func mergeHeader(key []byte, base *vaultFile, ours, theirs vaultFile, res *MergeResult) (vaultFile, error) {
	out := vaultFile{Version: vaultVersion, KDF: ours.KDF, WrappedKey: ours.WrappedKey, Sharing: ours.Sharing}
	switch {
	case sameCredentials(ours, theirs):
	case base != nil && sameCredentials(ours, *base):
		out.KDF, out.WrappedKey = theirs.KDF, theirs.WrappedKey
		res.OtherPassword = true
	case base != nil && sameCredentials(theirs, *base):
	case base != nil:
		return vaultFile{}, ErrMergeSettingsConflict
	default:
		res.KeptPassword = true
	}

	o, err := sharingPlain(key, ours)
	if err != nil {
		return vaultFile{}, err
	}
	t, err := sharingPlain(key, theirs)
	if err != nil {
		return vaultFile{}, err
	}
	var b []byte
	if base != nil {
		if b, err = sharingPlain(key, *base); err != nil {
			return vaultFile{}, err
		}
	}
	switch {
	case bytes.Equal(o, t), t == nil:
	case o == nil:
		out.Sharing = theirs.Sharing
	case base != nil && bytes.Equal(o, b):
		out.Sharing = theirs.Sharing
	case base != nil && bytes.Equal(t, b):
	default:
		return vaultFile{}, ErrMergeSettingsConflict
	}
	return out, nil
}

// mergeSide is one parsed and decrypted vault file taking part in a merge.
type mergeSide struct {
	vf   vaultFile
	recs map[string]record
}

// loadBase reads the merge base at path; ok false means none. A missing,
// empty or foreign-key file is no base; other problems are errors only for a
// base the user named.
func loadBase(key []byte, path string, explicit bool) (vf vaultFile, recs []record, ok bool, err error) {
	if path == "" {
		return vaultFile{}, nil, false, nil
	}
	fail := func(err error) (vaultFile, []record, bool, error) {
		if explicit {
			return vaultFile{}, nil, false, fmt.Errorf("base %s: %w", path, err)
		}
		return vaultFile{}, nil, false, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fail(err)
	}
	if len(raw) == 0 { // git's %O for a file added on both branches
		return vaultFile{}, nil, false, nil
	}
	if vf, err = parseVault(raw); err != nil {
		return fail(err)
	}
	if _, err := open(key, vf.Manifest, []byte(aadManifest)); err != nil {
		return vaultFile{}, nil, false, nil
	}
	if recs, err = vf.records(key); err != nil {
		return fail(err)
	}
	return vf, recs, true, nil
}

// loadOther reads a file to merge in; it must use the data key.
func loadOther(key []byte, path string) (vaultFile, []record, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return vaultFile{}, nil, nil, err
	}
	vf, err := parseVault(raw)
	if err != nil {
		return vaultFile{}, nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := open(key, vf.Manifest, []byte(aadManifest)); err != nil {
		return vaultFile{}, nil, nil, fmt.Errorf("%s: %w", path, ErrMergeKeyMismatch)
	}
	recs, err := vf.records(key)
	if err != nil {
		return vaultFile{}, nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return vf, recs, raw, nil
}

// mergeFiles merges others, one after the other, into ours with the same
// base and builds the merged file. Nothing is written.
func mergeFiles(key []byte, ours vaultFile, oursRecs []record, basePath string, baseExplicit bool, others []string, now time.Time) (merged vaultFile, lastTheirsRaw []byte, res MergeResult, err error) {
	bvf, baseRecs, haveBase, err := loadBase(key, basePath, baseExplicit)
	if err != nil {
		return vaultFile{}, nil, res, err
	}
	var base *vaultFile
	if haveBase {
		base = &bvf
	}
	res.NoBase = !haveBase

	sides := []mergeSide{{vf: ours, recs: indexByID(oursRecs)}}
	header, recs := ours, oursRecs
	for _, path := range others {
		vf, theirs, raw, err := loadOther(key, path)
		if err != nil {
			return vaultFile{}, nil, res, err
		}
		if header, err = mergeHeader(key, base, header, vf, &res); err != nil {
			return vaultFile{}, nil, res, fmt.Errorf("%s: %w", path, err)
		}
		var notes []MergeNote
		recs, notes = mergeRecords(baseRecs, haveBase, recs, theirs, now)
		res.Notes = append(res.Notes, notes...)
		sides = append(sides, mergeSide{vf: vf, recs: indexByID(theirs)})
		lastTheirsRaw = raw
	}
	if len(others) > 1 {
		sortNotes(res.Notes)
	}

	// Seed every record with the ciphertext of a side that has it unchanged,
	// so setRecords keeps those bytes instead of sealing again.
	merged = header
	merged.Records = make(map[string][]byte, len(recs))
	for _, r := range recs {
		plain := recordJSON(r)
		for _, s := range sides {
			if sr, ok := s.recs[r.ID]; ok && bytes.Equal(recordJSON(sr), plain) {
				merged.Records[r.ID] = s.vf.Records[r.ID]
				break
			}
		}
	}
	if err := merged.setRecords(key, recs); err != nil {
		return vaultFile{}, nil, res, err
	}

	res.Changed = !sameCredentials(merged, ours) || !bytes.Equal(merged.Sharing, ours.Sharing) ||
		len(merged.Records) != len(ours.Records)
	for id, blob := range merged.Records {
		if !bytes.Equal(blob, ours.Records[id]) {
			res.Changed = true
			break
		}
	}
	return merged, lastTheirsRaw, res, nil
}

// MergeIntoVault merges the vault files others into the unlocked vault. base ""
// means vault.synced.json (missing: merge without base).
//
// Every file must use the vault's data key (else ErrMergeKeyMismatch), and
// anything that does not open fails the whole merge before a write. After the
// write, the others that are conflict copies next to the vault are deleted;
// after a merge of exactly one file, that file becomes the merge base.
func MergeIntoVault(base string, others []string) (MergeResult, error) {
	key, err := currentKey()
	if err != nil {
		return MergeResult{}, err
	}
	defer zero(key)
	return mergeVault(key, base, others, true)
}

// MergeFile merges others into the vault file into, opened with password; no
// session is needed or changed. base "" means no base. When into is the vault
// itself it behaves like MergeIntoVault.
func MergeFile(password, into, base string, others []string) (MergeResult, error) {
	abs, err := filepath.Abs(into)
	if err != nil {
		return MergeResult{}, err
	}
	target, err := resolveLinks(abs)
	if err != nil {
		return MergeResult{}, err
	}
	vault, err := VaultPath()
	if err != nil {
		return MergeResult{}, err
	}
	if target == vault {
		vf, err := readVault()
		if err != nil {
			return MergeResult{}, err
		}
		key, err := vf.unwrap(password)
		if err != nil {
			return MergeResult{}, err
		}
		defer zero(key)
		return mergeVault(key, base, others, false)
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		return MergeResult{}, err
	}
	ours, err := parseVault(raw)
	if err != nil {
		return MergeResult{}, fmt.Errorf("%s: %w", into, err)
	}
	key, err := ours.unwrap(password)
	if err != nil {
		return MergeResult{}, err
	}
	defer zero(key)
	recs, err := ours.records(key)
	if err != nil {
		return MergeResult{}, fmt.Errorf("%s: %w", into, err)
	}
	merged, _, res, err := mergeFiles(key, ours, recs, base, base != "", others, time.Now())
	if err != nil || !res.Changed {
		return res, err
	}
	out, err := marshalVault(merged)
	if err != nil {
		return MergeResult{}, err
	}
	if err := replaceFile(target, out, ""); err != nil {
		return MergeResult{}, err
	}
	return res, nil
}

// mergeVault merges others into the vault under the write lock. inSession:
// key is the session's, so a rotated key on disk locks it (ErrKeyChanged).
func mergeVault(key []byte, basePath string, others []string, inSession bool) (MergeResult, error) {
	release, err := lockVault()
	if err != nil {
		return MergeResult{}, err
	}
	defer release()
	p, err := VaultPath()
	if err != nil {
		return MergeResult{}, err
	}
	ours, err := readVault()
	if err != nil {
		return MergeResult{}, err
	}
	var recs []record
	if inSession {
		recs, err = openRecords(ours, key)
	} else {
		recs, err = ours.records(key)
	}
	if err != nil {
		return MergeResult{}, err
	}
	explicit := basePath != ""
	if !explicit {
		if basePath, err = localFile(syncedName); err != nil {
			return MergeResult{}, err
		}
	}
	merged, lastTheirsRaw, res, err := mergeFiles(key, ours, recs, basePath, explicit, others, time.Now())
	if err != nil {
		return MergeResult{}, err
	}

	if res.Changed {
		if sameCredentials(merged, ours) {
			if err = autoBackupLocked(); err == nil {
				err = writeVault(merged)
			}
		} else {
			var backupErr error
			if backupErr, err = commitVault(merged); err == nil {
				if backupErr != nil {
					res.Leftover = append(res.Leftover, backupName+": "+backupErr.Error())
				}
				if IsUnlocked() {
					setSession(key, merged.WrappedKey)
				}
				res.Leftover = append(res.Leftover, refreshBackupsLocked()...)
			}
		}
		if err != nil {
			return MergeResult{}, err
		}
	}

	// The merged-in file is what the other machine has; the merged vault may
	// hold changes it lacks, so it must not become the base.
	if len(others) == 1 {
		if bp, err := localFile(syncedName); err == nil {
			_ = replaceFile(bp, lastTheirsRaw, "")
		}
	}

	copies, _ := conflictCopies(p)
	for _, o := range others {
		abs, err := filepath.Abs(o)
		if err != nil {
			continue
		}
		if real, err := resolveLinks(abs); err == nil && slices.Contains(copies, real) {
			if err := os.Remove(real); err != nil && !os.IsNotExist(err) {
				res.Leftover = append(res.Leftover, real)
			}
		}
	}
	return res, nil
}
