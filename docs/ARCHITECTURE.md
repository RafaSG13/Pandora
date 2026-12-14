# Architecture

## Packages

| Package          | Responsibility |
| ---------------- | -------------- |
| `cmd/pandora`    | Entry point. With arguments it runs `cli.Run`; without, it calls `store.CheckOldData` (data from Pandora 0.7 or earlier stops it with the upgrade steps, exit 1) and starts the Bubble Tea program (alternate screen, mouse cell motion) with `tui.New()`. Errors go to stderr, exit code 1. |
| `internal/cli`   | Non-interactive subcommands (`list`, `get`, `add`, `rm`, `run`, `env`, `expiring`, `gen`, `passwd`, `export`, `import`, `doctor`, `version`, `completion`). Takes its streams as arguments and returns an exit code; never calls `os.Exit`. |
| `internal/tui`   | The interface, split by Bubble Tea role (below). Talks to storage only through `store`. |
| `internal/store` | The encrypted vault file and the session key. No UI dependencies. |
| `internal/gen`   | Random secrets (`crypto/rand`): charsets, preset lengths, `Generate`. Used by the form and `pandora gen`. |
| `internal/config` | `config.json` (next to `vault.json`): `Load` merges built-in defaults, the file and `PANDORA_LOCK_MINUTES` / `PANDORA_ASCII` into `Settings` (environment > file > default) and returns warnings instead of failing. No UI or store dependency. Used by the TUI (`New`) and the CLI (`gen`, `config`). |
| `internal/version` | Version, commit and date: set with `-ldflags -X` by the release build, falling back to `runtime/debug.ReadBuildInfo` (pseudo-versions of untagged builds report `dev`). |

### `internal/store`

| Function | Behaviour |
| -------- | --------- |
| `Exists`, `CheckOldData`, `IsUnlocked` | Is there a `vault.json`; does the vault folder hold data from Pandora 0.7 or earlier (a `vault.json` with `version` below 3, or a pre-0.2 `metadata.json` without a vault: an error wrapping `ErrOldVault` with the export/import steps, nothing changed); is a session key held. |
| `Create(pw)`, `Unlock(pw)`, `Lock()`, `ChangePassword(old, new)` | Master-password lifecycle. The data key lives in a package-level session; every function below returns `ErrLocked` without it. `Unlock` on a wrong password returns `ErrWrongPassword`. Passwords need `MinPasswordLen` (10) runes. |
| `SaveSecret(meta, value)` | Validates text, fails with `ErrExists` if the title is recorded and `ErrValueTooLarge` above `MaxValueBytes` (32 KB). Adds a record under a new random id and saves the vault. |
| `GetSecretValue(title)` | Maps the title to its record and returns its value. `ErrNotFound` for an unknown title. |
| `UpdateSecret(old, meta, newValue)` | Replaces name, category, expiry and notes and, when `newValue != nil`, the value. `Created` is preserved and `Updated` is set to today. The record keeps its id. `ErrNotFound` / `ErrExists` for a missing source / taken target; `ErrValueTooLarge` above 32 KB. |
| `DeleteSecret(title)` | Removes the record, value and previous values included. `ErrNotFound` if not recorded. |
| `LoadMetadata()` | Decrypts the vault; missing vault → empty list; collapses duplicate titles (last wins). Corrupt data is an error. |
| `SetHistoryDepth(n)`, `Versions`, `VersionCounts`, `GetVersion`, `RestoreVersion` | Value history (`history.go`). `SetHistoryDepth` is set once from `history_depth` (TUI `New`, CLI `unlock`); without it nothing is kept. `UpdateSecret` and `RestoreSecrets` push the old value on the record's history when it differs, dropping versions beyond the depth. Setting the same value changes nothing. `RestoreVersion(title, back)` swaps the current value with the `back`-th previous one (the replaced value goes on top). `DeleteSecret` drops every version. `back` 1 is the newest previous value. |
| `SetAuditEnabled(on)`, `RecordAudit(action, title)`, `ReadAudit(since)`, `AuditExists()` | Audit log (`audit.go`). Off unless `audit_log` is set (TUI `New`, CLI `unlock`). `RecordAudit` is the only writer: it seals `{time, action, title}` under the data key (AAD `pandora-audit`, fresh nonce), appends one base64 line to `audit.log` (`0600`) under the vault lock, and rotates to `audit.log.1` (discarding the older one) when the file would pass 1 MiB. No title or time is readable on disk and no value is ever passed in. `ReadAudit` needs the session and returns entries oldest first plus a count of lines it could not open (damaged, or sealed under another key). CLI call sites go through `app.audit` and TUI ones through `model.audit`, which never let a failed write change the action (a stderr warning once, a toast). |
| `SetBackups(keep, auto)`, `CreateBackup(dir)`, `ListBackups`, `InspectBackups(password)`, `RestoreBackup(password, name)` | Timestamped backups (`backups.go`): byte copies of `vault.json` in `backups/` next to the local files, newest `keep` kept. `auto` makes one before `RestoreSecrets` replaces a secret and before a merge changes the vault; a password change or key rotation purges them (`refreshBackupsLocked`) because they hold the old wrapping. |
| `InspectVault(password)`, `RestoreVaultBackup(password)`, `BackupExists()` | Vault-file recovery (`recover.go`). `InspectVault` classifies `vault.json` and `vault.json.bak` as `FileOK` / `FileMissing` / `FileCorrupt` / `FileNewer` / `FileOld` / `FileWrongPassword` without a session. `RestoreVaultBackup` copies the verified backup over vault.json only when the password opens the backup and vault.json is missing or corrupt (`ErrWrongPassword`, `ErrRestoreNotNeeded`, `ErrNoUsableBackup`, `ErrRestoreRefused` otherwise); it keeps the damaged file as `vault.json.corrupt`, leaves the `.bak` byte for byte, and writes under the vault lock. Damage anywhere in parsing or decryption wraps `ErrVaultCorrupt`. |
| `SyncCheck()`, `MergeIntoVault(base, others)`, `MergeFile(pw, into, base, others)` | Folder sync (`sync.go`, `merge.go`). `SyncCheck` needs no session: it returns the conflict copies next to the vault, found by name only (Syncthing `vault.sync-conflict-*.json`, Dropbox/Nextcloud `vault (… conflicted copy …).json`, iCloud `vault 2.json`…`vault 9.json`), and when there are none and the vault is not one of the last 8 files this machine wrote (`vault.written`), it copies it to `vault.synced.json`, the merge base. `writeVault`/`commitVault` refresh the base the same way and note the new file as an own write before replacing the vault. The merge is three-way by record ID against the base (two-way union without one); a record changed on both sides keeps the newer `modified` (else `updated`, else the larger JSON) and pushes the other value onto its history; delete-vs-edit keeps the edit; same-title adds rename the merged-in one `Title (n)`. KDF/wrapped key and sharing changed on one side are taken from it; on both, or a different data key (`ErrMergeKeyMismatch`), refuses before any write. Unchanged records keep their ciphertext. After a merge of exactly one file, that file (not the result) becomes the base; merged conflict copies are deleted. `MergeFile` into a file other than the vault (the git driver) uses no lock, no side files and deletes nothing. |
| `RestoreSecrets(...)` | Batch import: every new or replaced secret, then one vault write; nothing is written if any entry fails. |
| `ParseDate`, `SecretMeta.DaysUntilExpiry` | `YYYY-MM-DD` handling shared by the form, list badges and CLI. |

Every write loads and decrypts the vault (`loadForUpdate`, which keeps the parsed file), changes the records, and saves (`saveRecordsTo`): only records whose content changed are sealed again, a new manifest is sealed, and `replaceFile` writes a temp file in the vault's directory, fsyncs it, hard-links the previous file as `vault.json.bak` (a copy when linking is not possible) and renames, so a crash cannot leave a half-written file. A corrupt or tampered file fails the load, so it is never overwritten.

**Location.** `VaultPath()` is `vault.json` in `UserConfigDir()/pandora`, or the file set with `SetVaultPath` (the `vault_path` setting / `PANDORA_VAULT`, applied by TUI `New` and by the CLI before it touches the vault). Symlinks are resolved first, a dangling one included, so a save replaces the link's target and never the link. The side files (`vault.json.bak`, `vault.json.corrupt`, `vault.lock`, `audit.log`, the legacy `metadata.json` probe) always live in `UserConfigDir()/pandora` (`localFile`), so a synced folder only ever receives `vault.json`.

**Concurrency.** Every function that writes (`Create`, `ChangePassword`, `RotateKey`, `SaveSecret`, `UpdateSecret`, `DeleteSecret`, `RestoreSecrets`, `RestoreVersion`, `RestoreVaultBackup`, `RecordAudit`) holds an exclusive OS file lock (`flock`, `LockFileEx` on Windows) on `vault.lock` for its whole load → modify → save cycle, so concurrent processes serialize instead of overwriting each other. The kernel drops the lock when a process dies, so there is no stale-lock cleanup; `vault.lock` is never deleted. Waiting is polled up to 10 s, then the write fails with `ErrBusy` having changed nothing. Reads (`LoadMetadata`, `GetSecretValue`) never lock: the vault is replaced atomically, so they see a complete version. `VaultStamp()` (modification time and size of `vault.json`) lets a front end detect changes cheaply.

### `internal/cli`

`cli.Run(args, stdin, stdout, stderr) int` looks the command up in one table (`registry.go`: name, summary, flags with value hints, positional kind) and calls its handler, each with its own `flag.FlagSet`. The same table builds the usage text and the bash/zsh/fish/PowerShell completion scripts (`completion.go`); a test runs `<cmd> -h` for every command and fails if the table's flags drift from the real ones. The hidden `__complete titles|categories` helper feeds completions and prints names only, never values, and stays silent on any error. Exit codes: `0` ok, `1` runtime error, `2` usage error, `3` `expiring` found expired or expiring secrets (not an error: stdout still carries the list). `export --values` encrypts with age (scrypt passphrase recipient, armored); `export` without `--values` is plain JSON without values. `import` reads Pandora's own export or, with `--format`, a foreign plain-text file through one pure parser per format (`importers.go`: `dotenv`, `bitwarden-json`); every format ends in `normalizeSecret` (the same checks as `parseExport`) and one `RestoreSecrets` batch, and `--dry-run` simply stops before that write. `run` injects secrets into the child's environment only and forwards signals. Secret values are printed only by `get` (and generated ones by `gen`, which stores nothing).

**Unlock.** Every command that reads or writes secrets (`list`, `get`, `add`, `rm`, `run`, `env`, `expiring`, `doctor`, `export`, `import`) calls `app.unlock()` after flag parsing. It first calls `store.CheckOldData` (data from Pandora 0.7 or earlier: exit 1, nothing changed; `doctor` makes the same check), then reads `PANDORA_MASTER_PASSWORD` if set (with a one-time warning), else a hidden prompt (3 attempts) on a terminal, else exit 1. With no vault yet it creates one, but only on a terminal. `gen`, `version`, `help` and `completion` never unlock; `__complete` unlocks silently and only from the environment variable. `passwd` always asks for the current password.

**Doctor.** `pandora doctor` checks `vault.json` and `vault.json.bak` with the master password (`store.InspectVault`), and with `--fix` restores a missing or damaged `vault.json` from the backup (`store.RestoreVaultBackup`). It ends with `OK: the vault opens and holds N secrets.`

**Merge.** `pandora merge` (`merge.go`) merges the conflict copies (`store.SyncCheck`) or the named files into the vault; `--into FILE` merges into another file with `store.MergeFile` and asks for that file's password through `app.withPassword`, the same loop `unlock` uses. `unlock` warns on stderr about conflict copies after opening the vault. In the TUI, `offerMerge` runs after unlock and after a reload caused by another process and switches to `modeMerge` (`y` merges, any other key declines that set of copies until it changes).

**Order.** `list`, `export` and the TUI "date added" sort show secrets by `created` date, then in the order they were added (the record's `added` timestamp), then by title.

### `internal/tui`

| File          | Contents |
| ------------- | -------- |
| `model.go`    | `model` state, list `item`, `mode`, `New()`, `Init`, `reload` (category filter + sort), pane geometry, scroll clamping |
| `update.go`   | `Update` (scroll/reveal bookkeeping around `update`), the 1 s `tick`, key and mouse handling, form (`openForm`, `updateForm` with the unsaved-edit guard `formDirty`, `saveForm`), `applyFilter` (category/tag filters), delete confirmation, lock |
| `viewer.go`   | `modeView`: the whole revealed value, wrapped and scrollable; every key renews the reveal deadline, `hideReveal` (expiry, lock) closes it |
| `picker.go`   | `modePicker`: categories and tags with counts, so categories past the ninth are reachable; picking the active one clears it |
| `filter.go`   | `qualifiedFilter`, the list's `FilterFunc`: `tag:` / `cat:` / `user:` qualifiers over `item.FilterValue`'s fields (joined by `\x1f`), free text ranked by the default fuzzy filter |
| `view.go`     | `View` and the `render*` helpers: header, panes, list crop + scrollbar, detail card, toast overlay, countdowns, form, help overlay, welcome / error state, footer |
| `delegate.go` | `rowDelegate`: roomy (3-line) and compact (1-line) list rows, selection fill, expiry markers |
| `styles.go`   | Adaptive palette, per-category colours (`categoryColor`), gradient, pane tag border |
| `icons.go`    | `glyphSet`: Unicode glyphs and the ASCII fallback (`PANDORA_ASCII=1` or a non-UTF-8 locale); `detectNoColor` / `applyColorMode` (`NO_COLOR` or `TERM=dumb`: forces the Ascii colour profile and adds a selection marker) |
| `expiry.go`   | `expiryInfo`: label and level (`far` / `soon` within `expiry_warn_days` / `expired`) for a secret |

**Modes.** `model.mode` decides what the keyboard drives:

```mermaid
stateDiagram-v2
    [*] --> Setup: no vault yet
    [*] --> Unlock: vault exists
    [*] --> Browse: already unlocked (tests)
    Setup --> Browse: password chosen
    Unlock --> Browse: correct password
    Browse --> Form: n (add) / e (edit)
    Form --> Browse: esc, or successful save
    Browse --> ConfirmDelete: d
    ConfirmDelete --> Browse: y (delete) / any other key
    Browse --> Help: ?
    Browse --> View: V (reveals the value)
    View --> Browse: esc / V / the reveal expires
    Browse --> Picker: f
    Picker --> Browse: esc / enter (applies the filter)
    Help --> Browse: any key
    Browse --> Unlock: idle timeout
    Form --> Unlock: idle timeout (form discarded)
    Browse --> Unlock: L (lock now)
```

**Master password.** `modeUnlock` and `modeSetup` own the keyboard until `store.Unlock` / `store.Create` succeeds. The key derivation runs in a `tea.Cmd` off the UI thread (`unlockCmd` → `unlockedMsg`) with a spinner; input is ignored meanwhile except `ctrl+c`. `lock()` calls `store.Lock()` and empties the list, filters, form inputs and password fields, so no title stays in the model; unlocking always returns to Browse. While the list filter is active, browse-mode keys go to the list unchanged. Any key press clears the status message before it is handled. Failed saves keep the form open so nothing typed is lost.

**Single source of truth.** After every mutation (add, edit, delete, `r`, `s`, category change) the model calls `reload(selectTitle)`, which re-reads `LoadMetadata()`, applies the category filter and sort, and calls `list.SetItems`; it never patches the list by index. `reload` restores the selection by title (or the new last row when the selected one was the last and is gone) and records the vault's `store.VaultStamp()`. Each tick compares that stamp with the file's: when another process changed the vault and the model is browsing, it reloads; in a form or delete confirmation it waits until the dialog closes.

**Time.** One `tickMsg` per second (started in `Init`) drives everything time-based: reveal auto-hide, the clipboard deadline, toast expiry and the idle lock. State holds *deadlines* (`revealUntil`, `clipUntil`, `toastUntil`, `lastActive`), never per-action timers, so a second copy cannot be cleared by the first copy's timer. `model.now` is injectable for tests.

**Reveal.** Only `revealTitle` is shown, until `revealUntil`. `Update` clears it whenever the selected title differs.

**Clipboard.** `writeSecretClipboard`, `writeClipboard` and `readClipboard` (variables, stubbed in tests) are the only clipboard access. Copying a secret uses `writeSecretClipboard` (= `secretclip.Write`, `internal/secretclip/clipboard.go`, per-OS `clipboard_<os>.go`; the CLI's `get --copy` calls the same function through `app.copySecret`), which marks the entry for clipboard managers: macOS runs `/usr/bin/osascript` with a JXA script (value on stdin, never argv) that sets the text plus `org.nspasteboard.ConcealedType`; Windows sets `CF_UNICODETEXT` plus `ExcludeClipboardContentFromMonitorProcessing`, `CanIncludeInClipboardHistory` = 0 and `CanUploadToCloudClipboard` = 0 via `golang.org/x/sys/windows` (no cgo); on Linux `secretclip/session.go` picks the clipboard from the environment (WSL, then Wayland, X11, other): Wayland runs `wl-copy --sensitive`, WSL writes UTF-16 to `clip.exe` and reads through `powershell.exe`, X11 and the rest write plainly; `Write` returns an `Exposure` that the CLI warning and the TUI toast report. If the marked write fails before the text is set, it falls back to a plain `atotto/clipboard` write. Reads and clears use `readClipboard`/`writeClipboard("")` (atotto). Failures are reported instead of showing `✓ Copied`. Copying stores a SHA-256 of the value (`clipHash`), never the value. Clearing (deadline, `x`, lock) reads the clipboard first and clears only when it still matches (trailing newlines ignored); a read error clears anyway, and content that no longer matches is left alone (`x` says so; the automatic paths are silent). The lock screen clears a pending clipboard the same way.

**Secret field.** The form's secret is a `bubbles/textarea` (`model.secret`; `inputs[fieldSecret]` is an unused slot kept so the other fields keep their indices), because `textinput` cannot hold newlines. `enter` inserts a newline there, `tab` moves on, `ctrl+s` saves, and `up`/`down` move through its lines before leaving the field. The textarea's own 99-row and 500-column caps are lifted (they would silently cut keys and tokens); `store.MaxValueBytes` is the limit. It cannot mask, so while the text is not shown (`ctrl+r`) the form draws bullets per line (`maskedLines`) from `Value()`. Its height is `clamp(h-18+1, 1, 8)`, which is what keeps the form exactly the window height at 60×18. A reveal reads the value once (`revealValue`, dropped on hide, expiry and lock) instead of on every frame.

**Layout.** Computed from the last `tea.WindowSizeMsg`: the list pane gets `max(30, (w-6)*45/100)` columns, the detail pane the rest (6 = two borders per pane plus a 2-column gap). Panes fit their content: outer height `clamp(listChrome + n*rowHeight + 4, minPaneOuter, h-4)`, top-aligned, with the status row and footer pinned to the bottom, so the view is always exactly `h` lines. Below 60×18 the view is replaced by `Terminal too small`. The list is a bubbles `list.Model` sized to hold every item on one page; `listView` crops its rendered lines to a window starting at `model.scroll` (the wheel changes only that offset, never the selection), replaces the status bar text with the position indicator, and appends the scrollbar. Toasts are composed over the bottom-right of the detail pane with `ansi.Truncate`/`TruncateLeft`.

**Mouse geometry.** Click hit-testing uses `listTopRow` (8) and the row height; `TestClickGeometryMatchesRenderedList` and `TestCompactRowsGeometry` fail if the rendered list moves. The detail card's value box is located by `detailCard` (second result `boxRect`) plus `cardTopRow` / `cardLeftExtra` in `update.go`; `TestClickingTheValueBoxRevealsAndHides` reads the rendered view to catch drift. Two clicks on one row within `doubleClickWindow` copy it.

**Browse keys.** `internal/tui/keys.go` (`keyMap`) resolves `tea.KeyMsg.String()` to an action name from `config.KeyActions`; bindings come from `config.Settings.KeyBindings` (`keys` in `config.json`, validated as one unit by `mergeKeyBindings`). `ctrl+c`, `pgup`/`pgdown`, digits, `/` and list navigation stay fixed. The list's own `q` quit binding is removed so only the `quit` action quits.

## Data flow

### Save (add or edit)

```mermaid
sequenceDiagram
    participant U as User
    participant T as tui.saveForm
    participant S as store
    participant F as vault.json
    U->>T: enter on last field / ctrl+s
    T->>T: validate (name; secret when adding; expiry date)
    T->>S: SaveSecret / UpdateSecret
    S->>F: loadRecords (decrypt, check manifest, duplicate check)
    S->>S: change the record
    S->>F: reseal changed records + manifest, backup, then atomic write
    S-->>T: nil / ErrExists / error
    T->>S: reload via LoadMetadata
    T->>T: toast "✓ Saved" / "✓ Updated", or error with form kept open
```

### Delete

`d` → confirmation dialog → `y` → `store.DeleteSecret` → `reload` → `✓ Deleted "<name>"`. Any other key cancels with no side effects.

### Copy

`enter`/`c` → `store.GetSecretValue(title)` → `writeSecretClipboard(value)`; on success `clipUntil = now + 15 s`, `clipHash` records the value's hash and a countdown bar appears. The tick clears the clipboard when the deadline passes (see *Clipboard* above); `x` clears it immediately. A new copy simply moves the deadline and the hash.

## Persisted data

`<os.UserConfigDir()>/pandora/vault.json` (directory `0700`, file `0600` on Unix; Windows has no POSIX modes and relies on the user profile ACLs):

```json
{
  "kdf": {"alg": "argon2id", "memory_kib": 65536, "salt": "<b64 16 B>", "threads": 4, "time": 3},
  "manifest": "<b64 nonce24 || ciphertext>",
  "records": {
    "<id>": "<b64 nonce24 || ciphertext>",
    "<id>": "<b64 nonce24 || ciphertext>"
  },
  "version": 3,
  "wrapped_key": "<b64 nonce24 || ciphertext>"
}
```

- The file is pretty-printed JSON with sorted keys and one record per line, so changing one secret changes that record's line and the manifest line; unchanged records keep their exact bytes. `sharing` (the share identity and trusted peers, see [Sharing](security/sharing.md)) is present once used.
- `wrapped_key` is a random 32-byte data key sealed with XChaCha20-Poly1305 under the key Argon2id derives from the master password (AAD `pandora-v2-key`). A failed open is "wrong password".
- `records` maps each id (32 lowercase hex characters from `crypto/rand`, fixed for the life of the secret) to that secret sealed under the data key with AAD `pandora-v3-record\x00` + id, so a ciphertext cannot be moved to another id. The plaintext is the record `{value, added, modified, history, title, category, username, created, updated, expires, notes, tags}` padded with spaces to a multiple of 256 bytes. `history` is the list of previous values, newest first: `{value, replaced}`. `modified` (Unix nanoseconds, set on every change) decides which side of a merge is newer.
- `manifest` is a sealed map id → hex SHA-256 of the sealed record (AAD `pandora-v3-manifest`). On load the records must match it exactly, so a deleted, added, duplicated, swapped or rolled-back record is detected. Rolling back the whole file to an older complete copy is not.
- What the file reveals without the password: the number of secrets, each record's size rounded up to 256 bytes (value plus history), and, across copies, which record changed.
- `audit.log` (not part of `vault.json`) holds one line per audited action: base64 of nonce(24) || XChaCha20-Poly1305(dataKey, `{"time","action","title"}`, AAD `pandora-audit`). Written only when `audit_log` is on. The data key does not change with the master password, so the log survives `passwd`; `passwd --rotate-key` re-encrypts the lines under the new key; if the vault is recreated the old lines are reported as unreadable.
- KDF parameters are read from the file, which is untrusted input: `alg` must be `argon2id`, `time` 1–10, `memory_kib` 8–1048576, `threads` 1–16, otherwise the file is rejected before any key derivation.
- Any mismatch or damage is `ErrVaultCorrupt` and the file is never overwritten. `vault.json.bak` holds the previous version, values included; `pandora doctor --fix` restores it.
- A `version` below 3 is data from Pandora 0.7 or earlier and is refused (`ErrOldVault`); a higher one is from a newer Pandora.
- Titles, categories, notes and tags must not contain control characters (`store.ValidateText`), so imported files cannot inject terminal escape sequences. Writers (`SaveSecret`, `UpdateSecret`, `RestoreSecrets`) normalise tags through `store.NormalizeTags` (trim, lowercase, drop empties and duplicates, sort; no whitespace or commas inside, at most 24 characters, at most 10); `parseExport` does the same before anything is written.

`store.SecretMeta` (`title`, `category`, `username`, `created`, `updated`, `expires`, `notes`, `tags`) is still the shape used by `export`/`import` and by the callers; the id exists only inside the store:

| Field      | Type   | Meaning |
| ---------- | ------ | ------- |
| `title`    | string | Secret name, unique |
| `category` | string | Free-form label |
| `username` | string | Optional login or e-mail; copied with `u` in the TUI, `add -u` in the CLI; searched by `/` and `user:` |
| `created`  | string | `YYYY-MM-DD` creation date |
| `updated`  | string | Optional; set on every edit |
| `expires`  | string | Optional `YYYY-MM-DD`; drives the warning badges |
| `notes`    | string | Optional free text (e.g. a URL); never put values here |
| `tags`     | []string | Optional; normalised (see above); filtered by `T` in the TUI and `--tag` in the CLI |

Nothing is stored outside the config folder except the vault itself when `vault_path` puts it elsewhere: `vault.json` holds every secret, values and previous values included. The local side files are `vault.json.bak`, `vault.lock`, `audit.log`, and for folder sync `vault.synced.json` (merge base) and `vault.written` (hashes of the last vault files this machine wrote).

## Testing

Tests point `HOME`, `XDG_CONFIG_HOME` and `AppData` at a temp dir, call `store.FastKDFForTests()` (cheap Argon2 parameters; tests only), create a vault and unlock it, and stub `writeClipboard` / `writeSecretClipboard` / `readClipboard`, so nothing touches the real config or clipboard. The CLI harness locks the store before every run so each invocation behaves like a new process. `internal/tui` tests drive `Update` with key, mouse and tick messages (with an injected clock) and assert on model state, store contents and the rendered view.

## Known limitations

- A change made by another process is detected by polling the size and modification time of `vault.json` once per tick. A file system with one-second timestamps could hide a same-size change made within the same second; `r` always reloads. A secret renamed or deleted elsewhere while you are editing it fails with a status message on save.
- The revealed value in the detail card shows only its first lines when it does not fit (`c` copies all); there is no scrolling inside the card. Values are text only, up to 32 KB; there is no binary value type.
- The write lock is advisory: it protects against other Pandora processes, not against something editing `vault.json` by hand. It needs a local file system with working `flock` / `LockFileEx` semantics; on a network share, locking may not exclude other machines.
- A restored backup predates the last change: that change is lost.
- The master password cannot be recovered; `export --values` is the portable backup.
- `ChangePassword` re-wraps the same data key, so someone who knew the old password and kept an old copy of `vault.json` (backups, synced folders, Time Machine) can still open that copy and, through it, the current data key. `passwd --rotate-key` replaces the data key and re-seals every record.
- The concealed clipboard marker only helps with clipboard managers that honour it; X11 has no convention, so copies there are plain; on Wayland `wl-copy --sensitive` is used when available. On macOS each copy starts `osascript` (~100 ms); if it fails, the copy falls back to an unmarked write.
- Selecting text with the mouse needs `Shift` (`Alt` in some terminals) because Pandora captures the mouse.
