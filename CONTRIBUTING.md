# Contributing to Pandora

Thanks for helping out. Bug reports, fixes and ideas are all welcome.

## Getting started

```sh
git clone https://github.com/RafaSG13/Pandora.git
cd Pandora
make build && make test
```

You need the Go version in `go.mod`. On Linux you also need a Secret Service provider to run the app (tests do not).

## Before you open a pull request

```sh
gofmt -l .      # must print nothing
make vet
make test
```

Run the app and exercise the path you changed. For UI changes, try the smallest supported terminal (60×18) as well as a large one, and `PANDORA_ASCII=1`.

## Guidelines

- **Keep the layers separate.** `internal/store` knows nothing about the UI; `internal/tui` never touches the vault files directly, only through `store`; `internal/cli` reaches the vault through `store` and touches the filesystem only for export/import files.
- **Never test against your real vault or clipboard.** Tests point `HOME` / `XDG_CONFIG_HOME` / `AppData` at `t.TempDir()`; TUI tests also stub `writeSecretClipboard`. Copy the `setup` helper in `internal/store/secrets_test.go` or `newTestModel` in `internal/tui/update_test.go`.
- **Test behaviour, not wiring.** Cover boundaries, error paths and state transitions that a user could observe.
- **Never log or print secret values**, including in error messages.
- **Persisted format is an API.** `vault.json` (version 3, encrypted) holds one sealed record per secret plus a sealed manifest; additions must be backwards compatible (missing field = default), and a format change needs a new `version` and a way across: a migration, or an export/import path agreed with the maintainer (as for version 3, which refuses version 2 data). The files in `internal/store/testdata` and `internal/cli/testdata` prove it: never regenerate or edit one, add a new file instead (see `internal/store/testdata/README.md`).
- **Parsers of untrusted input are fuzzed.** `vault.json`, the merge inputs, share files, exports and the dotenv/Bitwarden imports each have a `Fuzz*` target (`internal/store/fuzz_test.go`, `internal/cli/fuzz_test.go`); CI runs each for 30 seconds. A new parser of outside data needs a target. Run one with `go test -run '^$' -fuzz '^FuzzParseVault$' -fuzztime 60s ./internal/store`; commit a crasher that fuzzing finds (`testdata/fuzz/`) together with its fix.
- **Order file writes so a failure cannot lose a value** (write the new thing, then remove the old one).
- **Plaintext titles, categories, notes and values never reach disk or logs**; control characters are rejected in titles, categories and notes (`store.ValidateText`).
- Keep exported identifiers documented and run `gofmt`.
- Match the existing UI conventions: palette in `internal/tui/styles.go`, `✓`/`✗` status messages, English text.

## Reporting bugs

Include your OS, terminal, Pandora version (`pandora --version`), what you did and what you expected. **Do not paste secret values**; `vault.json` is encrypted, but redact names if they are sensitive.

Security issues: see [SECURITY.md](SECURITY.md); do not open a public issue.

## Commit messages

Short imperative subject (`Add delete confirmation`), with a body explaining *why* when it isn't obvious. Update [CHANGELOG.md](CHANGELOG.md) under **Unreleased** for user-visible changes.

## Cutting a release

Maintainers only. Releases are built by `.github/workflows/release.yml` (GoReleaser) when a `v*` tag is pushed.

1. In [CHANGELOG.md](CHANGELOG.md), rename `## [Unreleased]` to `## [X.Y.Z] - YYYY-MM-DD` and add a fresh empty `## [Unreleased]` above it. The release job fails if the section for the tag is missing (`scripts/release-notes.sh X.Y.Z` prints what will be published).
2. Merge to `main`, then `git tag vX.Y.Z && git push origin vX.Y.Z`.
3. The workflow publishes the archives, the `.deb` and `.rpm` packages, `checksums.txt`, the container image and the changelog section as release notes, and opens a pull request on `homebrew-tap` and on `scoop-bucket`: merge both. Each one needs its secret (`HOMEBREW_TAP_TOKEN`, `SCOOP_BUCKET_TOKEN`: a fine-grained token on that repository with contents and pull requests write) and is skipped without it. Check that the artefacts run (`pandora --version` must print `X.Y.Z`, not `dev`).

To rehearse locally: `HOMEBREW_TAP_TOKEN= SCOOP_BUCKET_TOKEN= goreleaser release --snapshot --clean` (output in `dist/`; add `--skip=docker` without Docker). Pull requests run the same dry run in CI, install the packages and the Scoop manifest it produces, and run the container image.
