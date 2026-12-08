package store

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// MinPasswordLen is the minimum length, in runes, of the master password.
// There are no composition rules.
const MinPasswordLen = 10

var (
	// ErrLocked is returned by every store function that needs the vault while
	// no master password has been entered (or after Lock).
	ErrLocked = errors.New("vault is locked")
	// ErrWrongPassword is returned when the master password does not unlock the vault.
	ErrWrongPassword = errors.New("wrong master password")
	// ErrPasswordTooShort is returned when a new master password is shorter than MinPasswordLen.
	ErrPasswordTooShort = fmt.Errorf("master password must be at least %d characters", MinPasswordLen)
	// ErrInvalidText is returned for a title, category or note containing control or invisible formatting characters.
	ErrInvalidText = errors.New("text must not contain control characters or invisible formatting characters")
	// ErrVaultExists is returned by Create when a vault is already present.
	ErrVaultExists = errors.New("a vault already exists")
	// ErrKeyChanged is returned when another process replaced the data key since
	// this one unlocked; the session is locked and the master password is needed again.
	ErrKeyChanged = errors.New("the vault key was changed by another Pandora process; unlock again")
	// ErrVaultCorrupt is returned (wrapped) when vault.json cannot be parsed,
	// has invalid parameters, or its data does not decrypt or parse. Callers
	// never overwrite such a file; `pandora doctor --fix` restores the backup.
	ErrVaultCorrupt = errors.New("vault file is corrupt")
	// errNewerVault marks a vault written by a newer Pandora: never "repaired".
	errNewerVault = errors.New("unsupported vault version")
	// ErrOldVault is returned for a vault written by Pandora 0.7 or earlier,
	// which kept the values in the OS keyring. This version neither reads nor
	// changes it; CheckOldData words the way across.
	ErrOldVault = errors.New("the vault was made by Pandora 0.7 or earlier, which this version cannot read (nothing was changed)")
)

const (
	vaultVersion = 3
	vaultKDF     = "argon2id"
	aadKey       = "pandora-v2-key"
	aadManifest  = "pandora-v3-manifest"
	// aadRecordPrefix plus the record ID is the AAD of a sealed record, so a
	// ciphertext cannot be moved to another ID.
	aadRecordPrefix = "pandora-v3-record\x00"
	// recordPad is the block a record's JSON is padded to before sealing, so
	// the ciphertext size only bounds the length of the value.
	recordPad = 256
	keyLen    = chacha20poly1305.KeySize
	saltLen   = 16
)

// kdfParams are the Argon2id settings stored in vault.json. They are read from
// the file, which is untrusted input, so checkKDF bounds them.
type kdfParams struct {
	Alg       string `json:"alg"`
	Salt      []byte `json:"salt"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
}

// defaultKDF holds the parameters used for new vaults and password changes.
var defaultKDF = kdfParams{Alg: vaultKDF, Time: 3, MemoryKiB: 64 * 1024, Threads: 4}

// FastKDFForTests makes new vaults use trivially cheap Argon2 parameters.
// Tests only: never call it from production code.
func FastKDFForTests() { defaultKDF = kdfParams{Alg: vaultKDF, Time: 1, MemoryKiB: 8, Threads: 1} }

// vaultFile is the on-disk form of vault.json. WrappedKey, every record and
// the manifest are nonce(24) || ciphertext. Records maps each record ID to its
// sealed record; json writes the map sorted, one record per line, so a change
// to one secret changes one line (and the manifest).
type vaultFile struct {
	Version    int               `json:"version"`
	KDF        kdfParams         `json:"kdf"`
	WrappedKey []byte            `json:"wrapped_key"`
	Records    map[string][]byte `json:"records"`
	// Manifest is the sealed list of record IDs and the SHA-256 of each sealed
	// record: without it a record could be deleted, or an older copy of it put
	// back, without the AEAD noticing.
	Manifest []byte `json:"manifest"`
	// Sharing is the encrypted share identity and trusted peers (share.go);
	// absent until first needed.
	Sharing []byte `json:"sharing,omitempty"`
}

// record is one secret: its metadata, current value and previous values. ID
// is its key in vaultFile.Records; it never changes.
type record struct {
	ID    string `json:"-"`
	Value string `json:"value"`
	// Added is when the record was created (Unix nanoseconds): it keeps the
	// order secrets were added in among those with the same Created date.
	Added int64 `json:"added,omitempty"`
	// Modified is when the record last changed (Unix nanoseconds); a merge
	// keeps the newer side. 0 in records written before 0.9.
	Modified int64 `json:"modified,omitempty"`
	// History holds the previous values, newest first (see history.go).
	History []version `json:"history,omitempty"`
	SecretMeta
}

var session struct {
	mu  sync.Mutex
	key []byte
	// wrapped is the wrapped_key of the vault file the session was unlocked
	// from; a different one later means another process rotated the data key.
	wrapped []byte
}

const (
	vaultName   = "vault.json"
	backupName  = "vault.json.bak"
	corruptName = "vault.json.corrupt"
	maxLinkHops = 40
)

var customVault atomic.Value // string; "" means the default

// SetVaultPath makes path the vault file; "" restores the default, vault.json
// in the local config directory. path is absolute (internal/config checks it).
// The backup, lock and audit log stay in the local config directory either way.
// Callers set it once from the vault_path setting, before any other store call.
func SetVaultPath(path string) { customVault.Store(path) }

// stateDir is UserConfigDir()/pandora: the files that never leave this
// machine (backup, lock, audit log) live there, wherever the vault is. For a
// profile they live in the profiles/NAME folder under it, so two vaults never
// share a backup, a lock or an audit log.
func stateDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "pandora")
	if name, _ := profileName.Load().(string); name != "" {
		dir = filepath.Join(dir, "profiles", name)
	}
	return dir, nil
}

var profileName atomic.Value // string; "" means no profile

// SetProfile names the profile whose vault is in use ("" for none). The caller
// has validated name (config.ValidProfileName): it becomes a folder name.
func SetProfile(name string) { profileName.Store(name) }

// localFile returns name inside stateDir.
func localFile(name string) (string, error) {
	dir, err := stateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// VaultPath returns the vault file in use, with symlinks resolved, so writes
// replace the link's target and never the link.
func VaultPath() (string, error) {
	p, _ := customVault.Load().(string)
	if p == "" {
		var err error
		if p, err = localFile(vaultName); err != nil {
			return "", err
		}
	}
	return resolveLinks(p)
}

// ResolvePath resolves symlinks in p the way VaultPath does, so a configured
// path can be compared with the vault in use.
func ResolvePath(p string) (string, error) { return resolveLinks(p) }

// resolveLinks follows symlinks in p. Unlike filepath.EvalSymlinks it accepts
// a path that does not exist yet, or a link whose target does not exist yet:
// the result is then the path the vault will be created at.
func resolveLinks(p string) (string, error) {
	for range maxLinkHops {
		real, err := filepath.EvalSymlinks(p)
		if err == nil {
			return real, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		target, err := os.Readlink(p)
		if err != nil {
			return p, nil // not a link, and not there yet
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(p), target)
		}
		p = target
	}
	return "", errors.New("too many levels of symbolic links in the vault path")
}

// CheckOldData returns an error wrapping ErrOldVault, with the steps to carry
// the secrets over, when the vault folder holds data from Pandora 0.7 or
// earlier: a version 2 vault.json, or a pre-0.2 metadata.json without a
// vault. Anything else, a damaged vault included, is left to the normal
// paths and yields nil. Nothing is changed.
func CheckOldData() error {
	p, err := VaultPath()
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(p)
	old := false
	switch {
	case err == nil:
		_, perr := parseVault(raw)
		old = errors.Is(perr, ErrOldVault)
	case os.IsNotExist(err):
		legacy, lerr := localFile("metadata.json")
		if lerr != nil {
			return nil
		}
		_, serr := os.Stat(legacy)
		old = serr == nil
	}
	if !old {
		return nil
	}
	dir, err := stateDir()
	if err != nil {
		return nil
	}
	return fmt.Errorf("%w. To keep your secrets: run 'pandora export --values -o FILE' with Pandora 0.7, move %s and the vault.json.bak, audit.log and metadata.json in %s (those that exist) out of the way, then run 'pandora import --values FILE' with this version", ErrOldVault, p, dir)
}

// Exists reports whether a vault file is present.
func Exists() bool {
	p, err := VaultPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// IsUnlocked reports whether the master password has been entered.
func IsUnlocked() bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.key != nil
}

// Lock forgets the data key. The slice is zeroed, but Go gives no guarantee
// that copies made by the runtime or the OS (swap, core dumps) are wiped.
func Lock() {
	session.mu.Lock()
	defer session.mu.Unlock()
	zero(session.key)
	session.key = nil
	session.wrapped = nil
}

// setSession unlocks with key, the data key wrapped on disk as wrapped.
func setSession(key, wrapped []byte) {
	session.mu.Lock()
	defer session.mu.Unlock()
	zero(session.key)
	session.key = append([]byte(nil), key...)
	session.wrapped = append([]byte(nil), wrapped...)
}

// keyChanged reports whether wrapped differs from the wrapped_key this
// session was unlocked with.
func keyChanged(wrapped []byte) bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.wrapped != nil && !bytes.Equal(wrapped, session.wrapped)
}

// currentKey returns a private copy of the data key; callers zero it after use.
func currentKey() ([]byte, error) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.key == nil {
		return nil, ErrLocked
	}
	return append([]byte(nil), session.key...), nil
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func checkPassword(pw string) error {
	if utf8.RuneCountInString(pw) < MinPasswordLen {
		return ErrPasswordTooShort
	}
	return nil
}

func checkKDF(p kdfParams) error {
	switch {
	case p.Alg != vaultKDF:
		return fmt.Errorf("vault uses unsupported KDF %q", p.Alg)
	case p.Time < 1 || p.Time > 10,
		p.MemoryKiB < 8 || p.MemoryKiB > 1<<20,
		p.Threads < 1 || p.Threads > 16:
		return errors.New("vault has out-of-range KDF parameters")
	case len(p.Salt) != saltLen:
		return errors.New("vault has an invalid KDF salt")
	}
	return nil
}

func deriveKEK(password string, p kdfParams) []byte {
	return argon2.IDKey([]byte(password), p.Salt, p.Time, p.MemoryKiB, p.Threads, keyLen)
}

func seal(key, plaintext, aad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plaintext)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plaintext, aad), nil
}

func open(key, blob, aad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(blob) < aead.NonceSize()+aead.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	return aead.Open(nil, blob[:aead.NonceSize()], blob[aead.NonceSize():], aad)
}

// newKDF returns fresh default parameters with a random salt.
func newKDF() (kdfParams, error) {
	p := defaultKDF
	p.Salt = make([]byte, saltLen)
	if _, err := rand.Read(p.Salt); err != nil {
		return kdfParams{}, err
	}
	return p, nil
}

// newVault builds an empty vault protected by password and returns it with its
// data key. Nothing is written.
func newVault(password string) (vaultFile, []byte, error) {
	if err := checkPassword(password); err != nil {
		return vaultFile{}, nil, err
	}
	parameters, err := newKDF()
	if err != nil {
		return vaultFile{}, nil, err
	}
	key := make([]byte, keyLen)
	if _, err := rand.Read(key); err != nil {
		return vaultFile{}, nil, err
	}
	kek := deriveKEK(password, parameters)
	defer zero(kek)
	wrapped, err := seal(kek, key, []byte(aadKey))
	if err != nil {
		return vaultFile{}, nil, err
	}
	vf := vaultFile{Version: vaultVersion, KDF: parameters, WrappedKey: wrapped}
	if err := vf.setRecords(key, nil); err != nil {
		return vaultFile{}, nil, err
	}
	return vf, key, nil
}

// aadRecord is the AAD of the record stored under id.
func aadRecord(id string) []byte { return []byte(aadRecordPrefix + id) }

// recordSum is the manifest entry of a sealed record.
func recordSum(blob []byte) string {
	s := sha256.Sum256(blob)
	return hex.EncodeToString(s[:])
}

// padRecord pads a record's JSON with spaces (valid trailing JSON whitespace)
// to a multiple of recordPad bytes.
func padRecord(plain []byte) []byte {
	n := max(recordPad, (len(plain)+recordPad-1)/recordPad*recordPad)
	return append(plain, bytes.Repeat([]byte{' '}, n-len(plain))...)
}

// sealedAs reports whether blob is the record id sealed with exactly plain as
// its content, so it can be kept instead of sealed again.
func sealedAs(key []byte, id string, blob, plain []byte) bool {
	if blob == nil {
		return false
	}
	old, err := open(key, blob, aadRecord(id))
	return err == nil && bytes.Equal(bytes.TrimRight(old, " "), plain)
}

// setRecords seals recs into vf and seals a new manifest. A record whose
// content did not change keeps its sealed bytes, so a save rewrites only the
// records it touched.
func (vf *vaultFile) setRecords(key []byte, recs []record) error {
	sealed := make(map[string][]byte, len(recs))
	sums := make(map[string]string, len(recs))
	for _, r := range recs {
		if _, dup := sealed[r.ID]; dup || r.ID == "" {
			return fmt.Errorf("record ID %q is empty or used twice", r.ID)
		}
		plain, err := json.Marshal(r)
		if err != nil {
			return err
		}
		blob := vf.Records[r.ID]
		if !sealedAs(key, r.ID, blob, plain) {
			if blob, err = seal(key, padRecord(plain), aadRecord(r.ID)); err != nil {
				return err
			}
		}
		sealed[r.ID], sums[r.ID] = blob, recordSum(blob)
	}
	list, err := json.Marshal(sums)
	if err != nil {
		return err
	}
	manifest, err := seal(key, list, []byte(aadManifest))
	if err != nil {
		return err
	}
	vf.Records, vf.Manifest = sealed, manifest
	return nil
}

func readVault() (vaultFile, error) {
	p, err := VaultPath()
	if err != nil {
		return vaultFile{}, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return vaultFile{}, err
	}
	return parseVault(raw)
}

// parseVault decodes and bounds-checks the content of a vault file. Anything
// that is not a vault of a version this build reads wraps ErrVaultCorrupt;
// a version from the future wraps errNewerVault instead.
func parseVault(raw []byte) (vaultFile, error) {
	var vf vaultFile
	if err := json.Unmarshal(raw, &vf); err != nil {
		return vf, fmt.Errorf("%w: %v", ErrVaultCorrupt, err)
	}
	switch {
	case vf.Version > vaultVersion:
		return vf, fmt.Errorf("%w %d", errNewerVault, vf.Version)
	case vf.Version >= 1 && vf.Version < vaultVersion:
		return vf, ErrOldVault
	case vf.Version != vaultVersion:
		return vf, fmt.Errorf("%w: unsupported vault version %d", ErrVaultCorrupt, vf.Version)
	}
	if err := checkKDF(vf.KDF); err != nil {
		return vf, fmt.Errorf("%w: %v", ErrVaultCorrupt, err)
	}
	return vf, nil
}

// records checks the manifest, then decrypts and decodes every record with
// the data key. They are ordered by creation date, then in the order they
// were added.
func (vf vaultFile) records(key []byte) ([]record, error) {
	list, err := open(key, vf.Manifest, []byte(aadManifest))
	if err != nil {
		return nil, fmt.Errorf("%w: the manifest was modified or is damaged", ErrVaultCorrupt)
	}
	var sums map[string]string
	if err := json.Unmarshal(list, &sums); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrVaultCorrupt, err)
	}
	if len(sums) != len(vf.Records) {
		return nil, fmt.Errorf("%w: records were added or removed outside Pandora", ErrVaultCorrupt)
	}
	recs := make([]record, 0, len(vf.Records))
	for id, blob := range vf.Records {
		if sums[id] != recordSum(blob) {
			return nil, fmt.Errorf("%w: a record was replaced outside Pandora", ErrVaultCorrupt)
		}
		plain, err := open(key, blob, aadRecord(id))
		if err != nil {
			return nil, fmt.Errorf("%w: a record was modified or is damaged", ErrVaultCorrupt)
		}
		var r record
		if err := json.Unmarshal(plain, &r); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrVaultCorrupt, err)
		}
		r.ID = id
		recs = append(recs, r)
	}
	sort.Slice(recs, func(i, j int) bool {
		a, b := recs[i], recs[j]
		if a.Created != b.Created {
			return a.Created < b.Created
		}
		if a.Added != b.Added {
			return a.Added < b.Added
		}
		if la, lb := strings.ToLower(a.Title), strings.ToLower(b.Title); la != lb {
			return la < lb
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.ID < b.ID
	})
	return recs, nil
}

// marshalVault is the byte form of vf written to vault.json.
func marshalVault(vf vaultFile) ([]byte, error) {
	return json.MarshalIndent(vf, "", "  ")
}

func writeVault(vf vaultFile) error {
	p, err := VaultPath()
	if err != nil {
		return err
	}
	out, err := marshalVault(vf)
	if err != nil {
		return err
	}
	bak, err := localFile(backupName)
	if err != nil {
		return err
	}
	if err := beforeVaultWrite(p, out); err != nil {
		return err
	}
	return replaceFile(p, out, bak)
}

// commitVault writes vf as vault.json and then as vault.json.bak, so the
// backup never keeps a previous wrapping or data key. err: nothing changed.
// backupErr: vault.json is committed but vault.json.bak still holds the
// previous file (or vault.json.corrupt could not be removed).
func commitVault(vf vaultFile) (backupErr, err error) {
	p, err := VaultPath()
	if err != nil {
		return nil, err
	}
	out, err := marshalVault(vf)
	if err != nil {
		return nil, err
	}
	bak, err := localFile(backupName)
	if err != nil {
		return nil, err
	}
	corrupt, err := localFile(corruptName)
	if err != nil {
		return nil, err
	}
	if err := beforeVaultWrite(p, out); err != nil {
		return nil, err
	}
	if err := replaceFile(p, out, ""); err != nil {
		return nil, err
	}
	backupErr = replaceFile(bak, out, "")
	// A leftover vault.json.corrupt may hold the previous wrapping.
	if err := os.Remove(corrupt); err != nil && !os.IsNotExist(err) {
		backupErr = errors.Join(backupErr, err)
	}
	return backupErr, nil
}

// unwrap derives the key-encryption key from password and opens the data key.
func (vf vaultFile) unwrap(password string) ([]byte, error) {
	kek := deriveKEK(password, vf.KDF)
	defer zero(kek)
	key, err := open(kek, vf.WrappedKey, []byte(aadKey))
	if err != nil {
		return nil, ErrWrongPassword
	}
	return key, nil
}

// Create makes a new empty vault protected by password and leaves it unlocked.
func Create(password string) error {
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	if Exists() {
		return ErrVaultExists
	}
	vf, key, err := newVault(password)
	if err != nil {
		return err
	}
	defer zero(key)
	if err := writeVault(vf); err != nil {
		return err
	}
	setSession(key, vf.WrappedKey)
	return nil
}

// Unlock opens the vault with password. A wrong password yields ErrWrongPassword.
func Unlock(password string) error {
	vf, err := readVault()
	if err != nil {
		return err
	}
	key, err := vf.unwrap(password)
	if err != nil {
		return err
	}
	defer zero(key)
	setSession(key, vf.WrappedKey)
	return nil
}

// ChangePassword re-wraps the data key under newPw after verifying oldPw. The
// data key itself is unchanged, so the records are not resealed; the previous
// backup is replaced so it no longer holds the old wrapping.
func ChangePassword(oldPw, newPw string) error {
	release, err := lockVault()
	if err != nil {
		return err
	}
	defer release()
	vf, err := readVault()
	if err != nil {
		return err
	}
	key, err := vf.unwrap(oldPw)
	if err != nil {
		return err
	}
	defer zero(key)
	// Never re-save a vault whose contents do not open: the write would copy
	// the damaged file over the good backup.
	if _, err := vf.records(key); err != nil {
		return err
	}
	if _, err := vf.sharing(key); err != nil {
		return err
	}
	if err := checkPassword(newPw); err != nil {
		return err
	}
	p, err := newKDF()
	if err != nil {
		return err
	}
	kek := deriveKEK(newPw, p)
	defer zero(kek)
	wrapped, err := seal(kek, key, []byte(aadKey))
	if err != nil {
		return err
	}
	vf.KDF, vf.WrappedKey = p, wrapped
	backupErr, err := commitVault(vf)
	if err != nil {
		return err
	}
	var problems []string
	if backupErr != nil {
		problems = append(problems, "vault.json.bak still holds the old password: "+backupErr.Error())
	}
	problems = append(problems, refreshBackupsLocked()...)
	if len(problems) > 0 {
		return &PasswordCleanupError{Problems: problems}
	}
	return nil
}

// loadRecords decrypts the vault records. A missing vault yields no records;
// a corrupt one is an error and is never overwritten by the callers.
func loadRecords() ([]record, error) {
	key, err := currentKey()
	if err != nil {
		return nil, err
	}
	defer zero(key)
	vf, err := readVault()
	if os.IsNotExist(err) {
		return []record{}, nil
	} else if err != nil {
		return nil, err
	}
	return openRecords(vf, key)
}

// openRecords decrypts vf's records with the session key. When they do not
// open and vf's wrapped key differs from the session's, another process
// rotated the data key: the session is locked and ErrKeyChanged returned.
func openRecords(vf vaultFile, key []byte) ([]record, error) {
	recs, err := vf.records(key)
	if err != nil && errors.Is(err, ErrVaultCorrupt) && keyChanged(vf.WrappedKey) {
		Lock()
		return nil, ErrKeyChanged
	}
	return recs, err
}

// loadForUpdate is loadRecords for a load-modify-save cycle: it also returns
// the vault file it decrypted, so saveRecordsTo does not read and parse the
// file a second time. The caller holds the vault lock. A missing vault is an
// error here: there is nothing to update.
func loadForUpdate() ([]record, vaultFile, error) {
	key, err := currentKey()
	if err != nil {
		return nil, vaultFile{}, err
	}
	defer zero(key)
	vf, err := readVault()
	if err != nil {
		return nil, vaultFile{}, err
	}
	recs, err := openRecords(vf, key)
	return recs, vf, err
}

// saveRecordsTo seals recs into vf, the file loadForUpdate returned, and
// writes it (see setRecords).
func saveRecordsTo(vf vaultFile, recs []record) error {
	key, err := currentKey()
	if err != nil {
		return err
	}
	defer zero(key)
	if err := vf.setRecords(key, recs); err != nil {
		return err
	}
	return writeVault(vf)
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func recordIndex(recs []record, title string) int {
	for i, r := range recs {
		if r.Title == title {
			return i
		}
	}
	return -1
}

// ValidateText rejects control characters (ESC, newline, tab, ...), which
// could inject terminal escape sequences into list output and the TUI, and
// invisible formatting characters (bidirectional overrides, zero-width
// space, BOM) that could make one title look like another. The zero-width
// joiner and non-joiner stay allowed: emoji and some scripts need them.
func ValidateText(s string) error {
	for _, r := range s {
		if unicode.IsControl(r) || invisibleFormat(r) {
			return ErrInvalidText
		}
	}
	return nil
}

// invisibleFormat reports the zero-width and bidirectional formatting
// characters ValidateText rejects.
func invisibleFormat(r rune) bool {
	switch {
	case r == 0x061C, r == 0x200B, r == 0x200E, r == 0x200F,
		r >= 0x202A && r <= 0x202E, r == 0x2060,
		r >= 0x2066 && r <= 0x2069, r == 0xFEFF:
		return true
	}
	return false
}

// replaceFile replaces path with data through a temp file and rename. The
// temp file and then the directory are fsynced, so a crash leaves either the
// old or the new file, never an empty one. A non-empty backup first receives
// the previous contents of path. The temp file sits next to path, as an
// atomic rename requires; path must already be symlink-resolved, or the link
// itself is replaced.
func replaceFile(path string, data []byte, backup string) error {
	return writeAtomic(path, data, backup, true)
}

// replaceFileLazy is replaceFile for small local bookkeeping files that can be
// rebuilt or lose their latest update without harm: no fsync, so a crash may
// leave the old content or, on some file systems, an empty file.
func replaceFileLazy(path string, data []byte) error {
	return writeAtomic(path, data, "", false)
}

func writeAtomic(path string, data []byte, backup string, durable bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if durable {
		if err := tmp.Sync(); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if backup != "" {
		if err := keepBackup(path, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp.Name(), path); err != nil { // CreateTemp files are 0600
		return err
	}
	if durable {
		syncDir(dir)
		if backup != "" && filepath.Dir(backup) != dir {
			syncDir(filepath.Dir(backup))
		}
	}
	return nil
}

// keepBackup makes backup hold the current contents of path (nothing when path
// does not exist). Saves replace path by rename, never in place, so a hard link
// keeps the old contents without copying or syncing them again; when linking
// is not possible (another volume, a file system without links) it copies.
func keepBackup(path, backup string) error {
	dir := filepath.Dir(backup)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(backup)+"-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	tmp.Close()
	defer os.Remove(name)
	if err := os.Remove(name); err == nil {
		if err := os.Link(path, name); err == nil {
			return os.Rename(name, backup)
		}
	}
	old, err := os.ReadFile(path)
	if err != nil { // no previous contents to keep
		return nil
	}
	return replaceFile(backup, old, "")
}

// syncDir flushes a directory entry change to disk. Best effort: Windows
// cannot fsync a directory handle, and a failure here does not undo the rename.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
