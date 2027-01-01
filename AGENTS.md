# Repository Guidelines

## Project Overview

Pandora is a Go terminal secrets manager: a Bubble Tea TUI (`pandora`) and a scriptable CLI (`pandora list|get|add|rm|run|passwd|export|import|doctor|gen|completion`). Everything is protected by a **master password**. Names, categories, notes, dates, values and value history are encrypted in one file, `vault.json` (format 3); the OS keyring is not used. No network code, no telemetry, single static binary (`CGO_ENABLED=0`).

Module `github.com/RafaSG13/Pandora`, Go 1.27.4 (`go.mod`; CI and release read the version from it).

## Architecture & Data Flow

```
cmd/pandora/main.go ── args? ── cli.Run(...)  ── exit code 0/1/2
                      └ none ── tea.NewProgram(tui.New())
                       both call only ▼
internal/store  (no UI deps)
   vault.json v3 (Argon2id-wrapped data key + one sealed record per secret + sealed manifest)  +  vault.json.bak
```

- **Layering is strict.** `tui` and `cli` talk to `store` only, by **title**. `store` maps title → record ID internally; `SecretMeta` has no ID, so export/import JSON and callers never see IDs.
- **Session key.** `store.Create/Unlock` hold the data key in a package-level session; every store function returns `ErrLocked` without it. `store.Lock()` zeroes it. Tests and the TUI idle lock both rely on this global.
- **Write path** (`store/secrets.go`, `vault.go`): `loadRecords` (read-only) or `loadForUpdate` (writers; keeps the parsed file) decrypts every record and verifies the manifest, any mismatch is `ErrVaultCorrupt` → modify → `saveRecordsTo` (re-seals only changed records, AAD `"pandora-v3-record\x00"+id`, padded to 256 bytes, then the manifest of SHA-256 hashes) → `replaceFile` with the `.bak`. Unchanged records keep their exact bytes (one record per line). Record IDs never change. Values (and history) live in the record; text up to `MaxValueBytes` (32 KB, `ErrValueTooLarge`).
- **Vault location.** `store.VaultPath()` is `vault.json` in `UserConfigDir()/pandora` or the `vault_path` setting (`PANDORA_VAULT`), pushed in with `store.SetVaultPath` by TUI `New` and CLI `app.useVault` before any vault access; symlinks are resolved so saves keep the link. Side files (`.bak`, `.corrupt`, `vault.lock`, `audit.log`) always come from `localFile` in the local config dir, never from the vault's dir. Tests reset it with `SetVaultPath("")` (the isolation helpers do).
- **Unknown title** from `GetSecretValue` returns `store.ErrNotFound`.
- **Old data is refused** (`store.CheckOldData`): a `vault.json` with `version` < 3 or a pre-0.2 `metadata.json` stops the CLI (exit 1) and the TUI before anything is written, with export/import instructions. There is no migration.
- **CLI** (`internal/cli`): one command table in `registry.go` drives dispatch, help text and bash/zsh/fish/PowerShell completion. Handlers are `(*app).cmdX(args) error`; `app` holds the streams plus replaceable hooks (`getenv`, `environ`, `isTTY`, `readHidden`) so tests never need a real terminal. `Run` never calls `os.Exit`.
- **TUI** (`internal/tui`): value-receiver `model`, thin `Update` wrapper around `update`, `View` dispatching on `mode` (`modeBrowse/Form/ConfirmDelete/Help/Unlock/Setup`). All time behaviour is deadline-based (`revealUntil`, `clipUntil`, `toastUntil`, `lastActive`) driven by one 1 s `tickMsg` and the injectable `model.now`; there are no per-action timers.

## Key Directories

- `cmd/pandora/` entry point.
- `internal/store/` `vault.go` (format, KDF, session, `CheckOldData`), `secrets.go` (CRUD), `history.go`, `restore.go`, `rotate.go`, `recover.go` (backup check/restore for `doctor`), `backups.go` (timestamped backups in `backups/`, rotation, restore), `sync.go` (conflict copies, merge base, `SyncCheck`), `merge.go` (three-way merge by record ID, `MergeIntoVault`/`MergeFile`), `lock.go`, `audit.go`, `share.go`, `tags.go`, `dates.go`.
- `internal/cli/` commands, registry, unlock/passwd, export/import (age), `run`, completion.
- `internal/tui/` Bubble Tea UI: `model.go` (state, `New`, layout), `update.go` (`update`, `tick`, `lock`, auth, form), `view.go` (render, footer), `secretfield.go` (secret textarea helpers), `delegate.go` (list rows), `styles.go`, `icons.go` (`glyphSet` `g`, NO_COLOR), `expiry.go`.
- `internal/secretclip/` `secretclip.Write`: concealed clipboard copy per OS (`clipboard_{darwin,windows,other}.go`); the TUI wraps it as `writeSecretClipboard` (stub it in tests) and the CLI as `app.copySecret`.
- `internal/gen/` `crypto/rand` secret generator; `internal/version/` build metadata.
- `internal/config/` `config.json` loader (`Load` → `Settings` + warnings; env > file > default, never fails). The TUI reads it once in `New` (`model.cfg`; `useGlyphs` applies `ascii`), the CLI through `app.loadConfig`. Tests that run `gen` or `config` must call `isolate(t)` so they never read the developer's real file; a new setting needs a key in `config.Keys`, a case in `set` and `Get`, and a row in `docs/reference/configuration.md` (`scripts/docsgen` tests fail without it).
- `docs/` the documentation site (MkDocs Material, `mkdocs.yml`, published to GitHub Pages by `.github/workflows/docs.yml`): `getting-started/`, `concepts/`, `security/` (threat model, cryptography, vault format, sharing), `guides/`, `reference/`, plus `ARCHITECTURE.md`. `reference/cli-flags.md` and `man/*.1` are generated: run `go run ./scripts/docsgen` after changing a command or flag (a test fails when they are stale). Changing crypto, the vault format or the share protocol means updating `docs/security/`. Spanish pages are `docs/<page>.es.md` beside the English file (`mkdocs-static-i18n`, suffix structure; untranslated pages fall back to English; add new nav titles to `nav_translations` in `mkdocs.yml`). Preview: `pip install -r requirements-docs.txt && mkdocs serve`. `scripts/release-notes.sh`.
- `setup-pandora/` the GitHub action users run to install a release (composite: `action.yml` + `install.sh`); `Dockerfile` is the container image GoReleaser builds. CI runs both against a fixture vault.
- `roadmap/` (git-ignored, never committed or linked from the docs): the roadmap, `roadmap/index.html`, one self-contained page in the Pandora style (Index table, release progress, dependency graph, collapsible items, filters and search). Every roadmap is written this way: plain HTML content in `<main id="content">` that the page's script decorates; no Markdown roadmap.

## Development Commands

```sh
make run            # go run ./cmd/pandora (TUI)
make build          # bin/pandora with version ldflags
make vet && make test
gofmt -l .          # must print nothing
go test -race ./...
go test ./internal/store -run '^$' -bench Vault -benchtime 10x   # list/get/add cost at 100, 1000, 5000 secrets
GOOS=windows go build ./... && GOOS=linux go build ./... && CGO_ENABLED=0 go build ./cmd/pandora
go test ./internal/tui -run '^TestIdleLockHidesEverythingAndNeedsThePassword$' -count=1 -v
```

There is no linter config: `gofmt`, `go vet`, tests are the gate.

Env vars: `PANDORA_MASTER_PASSWORD` (CLI, no terminal), `PANDORA_PASSPHRASE` (age export/import), `PANDORA_LOCK_MINUTES` (default 5, `0` disables), `PANDORA_ASCII=1`, `NO_COLOR`. `run` strips both password variables from the child's environment. Other settings come from `config.json` (see Architecture); precedence is env > file > default.

## Code Conventions & Common Patterns

- **Errors:** exported sentinels in `store` (`ErrLocked`, `ErrWrongPassword`, `ErrPasswordTooShort`, `ErrInvalidText`, `ErrExists`, `ErrNotFound`, `ErrVaultExists`), tested with `errors.Is`. CLI exit codes: `0` ok, `1` runtime, `2` usage (`usageErrorf`); messages go to stderr prefixed `pandora: `.
- **Never overwrite a corrupt or tampered vault.** Every mutator loads/decrypts first and aborts on error. Keep that when adding writers.
- **Order writes so a failure cannot lose a value:** write the new thing, then remove the old.
- **Persisted format is an API.** `vault.json` is `version: 3`; KDF params are untrusted input (`checkKDF` bounds them before any derivation). New record fields must be `omitempty` with a safe default; a real format change needs a new version and a migration, unless the user agrees to an export/import path (version 3 refuses version 2 data via `store.CheckOldData` instead of migrating it).
- **No plaintext titles/categories/notes/values on disk or in logs.** `store.ValidateText` rejects control characters (escape-sequence injection) in Title/Category/Notes; `parseExport` calls it too.
- **Never log or print secret values or passwords**, including in errors and toasts.
- **Secret-in-env:** anything that accepts a password from the environment calls `a.warnEnv(name)` once per process.
- **TUI rules:**
  - Argon2 work (`Unlock`, `Create`) runs in a `tea.Cmd` (`unlockCmd` → `unlockedMsg`), never on the UI thread; re-check state when the result arrives.
  - `lock()` must clear every plaintext the model holds (list, filters, form inputs, reveal, clipboard hash). A new screen needs a `mode`, a `locked()` decision and a `renderHelp` footer case.
  - View height must equal the window height and width must not exceed it (floor 60×18). Wrap or `truncate` dynamic text. Add a size test when you touch layout.
  - Glyphs go through `g`; a new literal Unicode glyph must be added to `asciiReplacer` in `view.go`. Never encode meaning in colour alone.
  - Messages that must not scroll to the selection (`tick`, spinner) are listed in the `Update` wrapper switch.
  - If list chrome changes, update `listTopRow`, `listChrome`, `itemsInView` and `rowDelegate.Height()` together (mouse hit-testing).
  - The form's secret is a `bubbles/textarea` (`model.secret`; `inputs[fieldSecret]` is an unused slot that keeps field indices stable). `enter` = newline, `tab` next field, `ctrl+s` save, `ctrl+r` show/hide; it cannot mask, so masked state is drawn by `maskedLines`. Its height `clamp(h-formBaseHeight+1, 1, 8)` (`formBaseHeight` = 19) is what keeps the form exactly window-high: don't add form rows without re-checking that. The textarea's default 99-row / 500-column caps are lifted on purpose (they silently cut keys and tokens).
  - The form has seven fields (`Username` after `Category`, `Tags` last): `enter` moves on and saves from the last one. At 60×18 it has no spare row left: the blank line under the title is dropped below `formBaseHeight` and the status line sits directly under the hints. `esc`/`ctrl+c` on an edited form (`formDirty`) warn first and need the same key twice (`discardKey`); `lock()` clears `formInitial`.
  - `modeView` (whole value, `viewer.go`) and `modePicker` (category/tag list, `picker.go`) are modal like history: they hold plaintext (`revealValue`) or names (`picker`) that `lock()` must clear; the `/` filter is `qualifiedFilter` over `item.FilterValue`'s `\x1f`-joined fields, so keep Title first.
  - A revealed value is read once into `revealValue` and must be dropped via `hideReveal()` (hide, expiry, lock, delete, save), never re-fetched per frame: every read decrypts the whole vault.
- **Naming:** unexported helpers, `cmdXxx` for commands, `renderXxx` for views, `TestXxx` that states the behaviour. Keep exported identifiers documented.
- **Commits/PRs:** short imperative subject, body explains why; update `CHANGELOG.md` under `[Unreleased]` for user-visible changes.

## Important Files

- `internal/store/vault.go` (format v3, KDF, session, manifest, `VaultPath`/`SetVaultPath`, `replaceFile`, `CheckOldData`), `secrets.go` (CRUD, `MaxValueBytes`), `history.go`, `restore.go`, `rotate.go`, `recover.go`.
- `internal/cli/registry.go` (command table), `unlock.go`, `transfer.go` (export/import, `parseExport`), `completion.go`.
- `internal/tui/model.go`, `update.go`, `view.go`, `secretfield.go` (secret textarea, masking, reveal helpers).
- `docs/ARCHITECTURE.md`, `roadmap/index.html` (local only), `CONTRIBUTING.md`, `SECURITY.md`, `.goreleaser.yaml`, `.github/workflows/{ci,release}.yml`.

## Runtime/Tooling Preferences

- Go toolchain only (no Bun/Node); Go modules, no vendoring. `golang.org/x/crypto` (argon2, chacha20poly1305), `filippo.io/age` (exports and sharing), Charm libraries (`bubbletea`, `bubbles`, `lipgloss`).
- Releases are CGO-off cross-builds via GoReleaser. To cut one: rename `## [Unreleased]` in `CHANGELOG.md` to `## [X.Y.Z] - date` (the heading format matters to `scripts/release-notes.sh`), merge, then `git tag vX.Y.Z && git push origin vX.Y.Z`; the workflow publishes archives, `.deb`/`.rpm` packages, checksums, notes, the container image, the Homebrew formula and the Scoop manifest (each in its own repository, as a pull request). Don't push a tag without being asked.
- Roadmap work (`roadmap/index.html`, local and git-ignored): pick the first `todo` item whose dependencies are `done`, produce a plan, and stop for the item's "Ask the user" questions before coding. Done means the Acceptance list holds, the program was actually run (TUI in a pty, CLI against a temp `HOME`), docs/CHANGELOG are updated and the item's status is flipped in both the Index row and the item's Status line. New items need an Index row (ID, Item, Release, Size, Depends, Status) and an `<h3>` section, or the graph and filters miss them.

## Testing & QA

- Plain `testing` (no testify), tests live in the same package and use unexported symbols. No `t.Parallel()`: the store session and TUI clipboard stubs are globals, so tests must stay serial and reset them.
- **Isolation recipe** (copied per package; use the existing helper, don't write your own): `t.Setenv("HOME"|"XDG_CONFIG_HOME"|"AppData", tempdir)`, `store.FastKDFForTests()` (tests only!), `t.Cleanup(store.Lock)`, `store.Create("correct horse battery")`.
  - store: `setup(t)`, `mustSave`, `idOf`.
  - cli: `isolate(t)` and `harness{env, tty, hidden, stdin, noMaster}.run(t, args...)` → `(code, stdout, stderr)`; each run locks the store first, like a new process.
  - tui: `newTestModel(t)` / `newModelFor(t, createVault, w, h)`, `press`, `ctrl`, `withClock` + `tickAt` (never `time.Sleep`), `submitPassword`/`enterAndRun` to run the unlock `tea.Cmd`. In the add form `enter` inside **Secret** is a newline: use `tab` to leave it (`add(m, name, cat, secret)` does). `textarea` scrolls using the lines its last `View` rendered, so tests that read the editor view after typing should render between keys.
- Test behaviour, boundaries and error paths; don't pin wording or wiring. Skip POSIX-permission tests on Windows/root.
- The CLI registry drift tests (`registry_test.go`) fail if the command table and the real flag sets diverge: extend `commands()`, don't bypass the tests.
- Before a PR: `gofmt -l .` empty, `go vet ./...`, `go test -race ./...`, the three cross-builds above, and run the changed path for real.
