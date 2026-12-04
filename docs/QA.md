# Release QA checklist

Automated tests use a stubbed clipboard, so they cannot catch problems with the real clipboard or real terminals. Run this checklist on at least macOS before every tagged release, and record the result in the release pull request (date, OS version, terminal, anything that failed).

Use a throwaway test vault: start with a clean `HOME`-level config (move `~/Library/Application Support/pandora` / `~/.config/pandora` aside first). **Never test with real secrets.**

## 1. Vault

| Check | Expect |
| --- | --- |
| Add, edit (change value), rename, delete in the TUI | Each works; `✓ Saved` after a save. |
| Quit and restart | The list and values are still there. |
| `pandora get NAME`, `pandora run -s NAME=VAR -- env` | Value printed / present only in the child's environment. |
| `pandora export --values -o f`, then import into an empty vault | Round-trips; the file is not readable without the passphrase. |
| Delete one record's line from `vault.json`, run `pandora list`, then `pandora doctor --fix` | `list` reports the vault as corrupt; `doctor --fix` restores `vault.json.bak` with its values and keeps `vault.json.corrupt`. |
| Two config folders (`HOME=/tmp/a` and `HOME=/tmp/b`, both with `PANDORA_VAULT=/tmp/sync/vault.json`): change different secrets on each, keep one side as `vault.sync-conflict-x.json`, then `pandora merge` on the other | Any command warns about the conflict copy; `merge` keeps both changes and deletes the copy. With the TUI open, a new conflict copy brings up the "Sync conflict" dialog and `y` merges it. |
| Once, upgrading from 0.7: `pandora export --values -o f` with 0.7.0, then any command with 0.8.0 on the same config folder | 0.8.0 refuses with the "made by Pandora 0.7 or earlier" message and changes nothing. |
| Then move `vault.json*`, `audit.log*`, `metadata.json` aside and `pandora import --values f` with 0.8.0 | A new vault is created; every value matches the 0.7 one (`pandora get`). |
| Idle lock (`PANDORA_LOCK_MINUTES=1`) | Unlock screen with an empty list; a key press does not unlock; the master password does; a wrong password stays locked. |
| `L` in the list | Unlock screen at once (no idle wait), empty list, any pending clipboard cleared. |
| `PANDORA_MASTER_PASSWORD=… pandora get <title> \| cat` | Prints the value; the env warning is on stderr only. |

## 2. Clipboard

| Check | Expect |
| --- | --- |
| `c` copies; paste elsewhere | Value pasted; countdown bar runs; clipboard is empty after 15 s. |
| Copy, then copy something else yourself, wait 15 s | **Your other text is untouched.** |
| `x` right after copying | Clipboard cleared immediately. |
| Copy, then let the idle lock trigger | Clipboard cleared. |
| macOS: `c`, then `osascript -l JavaScript -e "ObjC.import('AppKit'); $.NSPasteboard.generalPasteboard.types.js.map(function(t){return ObjC.unwrap(t)}).join(',')"` | Lists `org.nspasteboard.ConcealedType`; a clipboard manager that honours it (e.g. Maccy) does not record the entry; pasting works. |
| Windows: `c`, then `Win+V` | The secret is not in clipboard history; pasting works. |
| Linux without `xclip`/`xsel`/`wl-clipboard` | `✗ Could not copy` toast, not `✓ Copied`. |
| Add a secret with a username; `u` | Username pasted elsewhere; the clipboard history (if any) records it (it is plain text, by design); a secret copy's countdown stops. |

## 3. Terminals

Run the TUI in each terminal you can reach: Terminal.app, iTerm2, Windows Terminal, GNOME Terminal (or Konsole), and inside tmux and over SSH.

| Check | Expect |
| --- | --- |
| Colours on a dark and on a light background | Text and selection readable; category colours distinct. |
| Click a row; wheel over the list | Click selects the clicked row; wheel scrolls without moving the selection. |
| Double-click a row; click the value box | Double-click copies that secret (toast, clipboard); clicking the value box reveals, again hides. |
| A 30-line value: `V`, `G`, leave it idle | Whole value scrollable; the viewer closes by itself about 10 s after the last key and the value is masked again. |
| 11 categories: `f`, move to the last one, `enter` | Only that category is listed; `f`, `enter` shows everything again. |
| `/tag:x`, `/user:alice`, `/cat:work` | Only secrets matching the qualifier; a lone `tag:` leaves the list unchanged. |
| Type in the add form, then `esc` | Warning in the form; a second `esc` discards it. |
| `{"keys":{"copy":["y"]}}` in `config.json` | `y` copies, `c` does not; footer and `?` show `y`. |
| Select text with `Shift` (or `Alt`) + drag | Terminal selection works (mouse capture is bypassed). |
| Resize down to 60×18 and up again | No garbled layout; below the minimum the "Terminal too small" screen shows. |
| `?` help at 60×18 | Every line is reachable by scrolling. |
| `PANDORA_ASCII=1` and `NO_COLOR=1` | ASCII glyphs only / no colour; the selected row is still distinguishable. |
| `config.json` with `{"compact":true,"ascii":true,"lock_minutes":"x"}` | Starts with one-line rows and ASCII glyphs; after the password a toast `config.json: lock_minutes: must be an integer` appears and the lock stays at 5 minutes. `pandora config get` lists the effective values. |
| `q` / `ctrl+c` | Terminal restored (cursor visible, mouse reporting off, no leftover alternate screen). |

## 4. Install artefacts

| Check | Expect |
| --- | --- |
| Download the archive for your OS/arch from the draft release, verify it against `checksums.txt` | Checksum matches. |
| `pandora --version` | Prints the tag's version, a commit and a date, not `dev`. |
| macOS: run the downloaded binary | Gatekeeper may warn (binaries are not notarised yet); `xattr -d com.apple.quarantine pandora` or right-click → Open works. |
| `go install github.com/RafaSG13/Pandora/cmd/pandora@vX.Y.Z` | Installs; `pandora --version` reports `X.Y.Z`. |
| Shell completions (`pandora completion zsh`/`bash`/`fish`) | Subcommands and secret titles complete; no values are ever offered. |

## Recording results

Paste this into the release PR and fill it in:

```
QA vX.Y.Z — <date>
- macOS <version>, <terminal>: vault ✅/❌  clipboard ✅/❌  terminal ✅/❌  artefacts ✅/❌
- Linux <distro>, <terminal>: …
- Windows <version>, Windows Terminal: …
- Not tested: …
- Findings: …
```

Anything that fails and needs code becomes a new item in [ROADMAP.md](ROADMAP.md).

## Results log

### QA 0.7.0 (523f4c8) — 2026-11-28

- macOS 27.2.1 (automated pty driver; manual terminals user-reported): keyring ✅ (locked-keychain row not tested)  clipboard ✅ (Maccy not tested)  terminal ✅  artefacts ✅ (v0.6.0 artefacts)
- Linux, Windows: not tested.
- Not tested: locked keychain (`security lock-keychain` returned 0 but reads still worked without a dialog, and the keychain could not be locked by hand), Linux without Secret Service, Windows clipboard, Linux clipboard fallback, tmux, Maccy.
- Findings:
  - `pandora add` and `pandora import` need an existing vault ("no vault yet: run pandora in a terminal to create one"). Create the test vault in the TUI first; the keyring rows above that use the CLI assume this.
  - The export file is armored (`-----BEGIN AGE ENCRYPTED FILE-----`), not raw `age-encryption.org/v1`.
  - At 100 columns the `config.json` toast is truncated (`must be an i...`); it is complete at 140 columns.
  - The TUI uses mouse mode 1002 and disables `?1002l`/`?1006l` on exit (not `?1000`); the terminal is restored.
  - The Keychain Access manual deletion step was not performed; the deletion was verified with `security delete-generic-password` instead.
