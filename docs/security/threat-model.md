# Threat model

Pandora is designed to **reduce accidental exposure**, not to defend against a compromised account. This page states what it protects, against whom, and where the limits are.

## Assets

- The **values** of your secrets (tokens, passwords, keys).
- Their **metadata**: titles, categories, user names, notes, tags and dates. A title like `aws-prod-root` is itself sensitive.
- The **master password** and the **data key** it unlocks.

## Adversaries

| Adversary | In scope? | Outcome |
| --------- | --------- | ------- |
| Someone who **sees your screen** (shoulder surfing, screen sharing, recordings) | Yes | Values are masked until revealed and hide again after 10 s or when you move. |
| **Shell history, dotfiles, notes apps, git** | Yes | Secrets live in an encrypted vault file, not in `.bashrc`, `.env` files or notes. |
| Someone with a **copy of your disk or backups** (stolen laptop, cloud backup of the config directory) | Yes | `vault.json` holds everything, values included, as ciphertext. Without the master password they see no titles and no values, but they can guess the password offline, slowed only by Argon2id (64 MiB, 3 passes). A strong master password is the real protection. |
| A **clipboard history manager** | Partly | Copies are marked as concealed on macOS, Windows and Wayland (`wl-copy --sensitive`, needs `wl-clipboard`). A tool that ignores the marker still records them. X11 has no such convention. |
| **Another machine** you share secrets with | Partly | Shares are signed by the sender and encrypted for the recipient. See [Sharing](sharing.md). |
| **Malware or another process running as your user** | **No** | It can copy `vault.json` and log your keystrokes, including the master password. On Linux Pandora is non-dumpable, so `/proc/<pid>/{mem,environ}` and same-user ptrace are refused, and on every Unix core dumps are disabled; macOS and Windows have no such protection here. |
| An attacker with **root or physical access to an unlocked session** | **No** | Out of scope. |
| An attacker who can **modify the Pandora binary** | **No** | Verify downloads with `gh attestation verify` (build provenance) and against `checksums.txt`. The binaries are not code-signed by Apple or Microsoft. |

## What Pandora does

- Requires a master password to see anything, and keeps every value in one encrypted vault file.
- Masks values on screen until revealed.
- Clears the clipboard 15 seconds after copying, but only if the clipboard still holds what Pandora copied. It compares a SHA-256 and keeps no plaintext, so something you copied in the meantime is left alone. A detached helper process does the clearing, so it still happens if you quit the interface, and for `pandora get --copy`. The helper receives only the hash, over a pipe, and none of the `PANDORA_*` variables.
- Marks copied values as concealed: `org.nspasteboard.ConcealedType` on macOS, and excluded from clipboard history (`Win+V`) and cloud clipboard sync on Windows, and `wl-copy --sensitive` on Wayland. X11 and WSL cannot conceal; Pandora says so when it copies there (see [Hardening](hardening.md)).
- Never logs, prints or transmits values and never opens network connections.
- Writes the vault atomically (the new file and its directory are fsynced before and after the rename) with owner-only permissions (`0600` file, `0700` directory on macOS and Linux; Windows relies on the user profile's ACLs).
- Encrypts names, categories, notes, dates and values under a key only your master password unlocks, pads each record to 256-byte blocks, and detects deleted, added or rolled-back records.
- Rejects control characters and invisible formatting characters (bidirectional overrides, zero-width spaces) in titles, categories and notes, so an imported file cannot inject terminal escape sequences or pass off one title as another.
- Draws revealed values, history values and `get`/`env` output on a terminal with control characters in caret notation (`ESC` as `^[`), because values from an import or a peer could carry escape sequences. Output to a pipe or file stays byte for byte.
- Treats the vault file as **untrusted input**: KDF parameters are bounded before any key derivation, and a corrupt or tampered vault is reported, never overwritten.

## What Pandora does not do

- Protect against malware or other processes running as your user.
- Control clipboard managers or other tools that record clipboard history.
- Wipe memory reliably after use. Go does not guarantee it.
- Stop someone with a copy of `vault.json` (a backup, a synced folder, a stolen disk) who guesses a weak master password offline. Use a long, unique one.
- Sync or back up for you. [`pandora export`](../guides/backup-and-recovery.md) is manual, and an export made with `--values` is only as safe as its passphrase. Pandora can [merge](../guides/sync.md) a vault that your own sync tool moves between machines, but it never moves the file itself.

## Why not the OS keyring

Pandora 0.7 and earlier kept the values in the OS keyring. It added little: the values were already sealed under the data key, and the keyrings do not isolate one program from another of the same user (on macOS any process of the user could read the entries without a prompt; Secret Service and Windows Credential Manager have no per-app isolation). It also needed a desktop session on Linux and two stores kept in step. Like other password managers with a master password, Pandora now keeps everything in its own encrypted file. The cost is that a leaked `vault.json` contains the sealed values too, so everything rests on the master password and Argon2id.

## Things that surprise people

- **`pandora run` uses the environment.** Values reach the child process (and everything it starts) as environment variables. On some systems other processes of the same user can read them (`ps eww`, `/proc/<pid>/environ`). Use it for commands you trust.
- **The idle lock asks for your master password.** After the idle timeout (default 5 minutes) the data key is dropped from memory (best effort), the list is emptied and the unlock screen needs the password again. An unsaved form is discarded.
- **Lose the master password, lose the vault.** Nothing can recover it. `pandora export --values` makes an encrypted backup under a separate passphrase.
- **`PANDORA_MASTER_PASSWORD` is a trade-off.** It lets scripts and shell completion work without a terminal, but environment variables can be visible to other processes of your user. Without it, completion offers no titles or categories because they are encrypted.
- **`pandora export` without `--values` is plain text.** It writes names, categories, notes and dates, unencrypted, to the file you choose. Never put a secret in the notes.
- **`pandora-askpass` trusts nothing it is told.** The prompt text comes from the calling program and is shown with control characters made visible, but it is not authenticated: anything that runs as your user can start `pandora-askpass` with a fake prompt, and you are still asked for the master password and for which secret to hand over. That is the "malware running as your user" row above, not a new exposure. See [Filling password prompts](../guides/askpass.md).
- **The audit log is a record for you, not a defence.** Someone who can run Pandora as you can switch it off.

## Known limitations

- `pandora passwd` re-wraps the same data key. Someone who knew the old password and kept an old copy of `vault.json` can still use it: it opens with the old password and gives the current data key. Use `pandora passwd --rotate-key` after a suspected password leak: it generates a new data key and re-encrypts every record (values and history included) and audit line, so an old copy of `vault.json` opens nothing current. It also replaces your share identity (the peers are kept, but they have to add you again), because the old identity in an old copy would open future shares and forge signed ones. It cannot undo what an attacker already decrypted or copied. Both forms replace `vault.json.bak` right away, so it never keeps the old wrapping. A running interface whose key was rotated by another process locks itself and asks for the password again.
- A change made by another process is detected by polling the size and modification time of `vault.json` once per second. On a file system with one-second timestamps, a same-size change within the same second could go unnoticed; `r` always reloads.
- A vault in a synced folder or a git repository leaves old copies behind (sync-tool versions, git history). Each opens with the master password it had; `passwd` alone keeps the data key, so use `passwd --rotate-key` after a suspected leak. A conflict copy next to the vault is merged only when it opens with the vault's data key; anyone who can write to the synced folder and knows the master password can put any content there, as with the vault itself. The merge never reads other files: conflict copies are found by name.
- The write lock is advisory: it protects against other Pandora processes, not against something editing `vault.json` by hand. On a network share, locking may not exclude other machines.
- Values are text up to 32 KB. There is no binary value type.
- A clipboard manager that ignores the concealment marker keeps its own copy of what you copied. Clearing the system clipboard does not touch that history.
- On X11 every program of your session can read the clipboard and keystrokes, whatever Pandora does. The CLI and the interface warn when they copy there. Pandora cannot fix this from inside your user account; use Wayland or a separate user, container or sandbox for untrusted programs.
- The clipboard helper is a second short-lived process. If it cannot start, or the machine sleeps or shuts down before the deadline, the copy stays on the clipboard until something replaces it.
- The concealed clipboard marker helps only with managers that honour it. On macOS each copy starts `osascript` (about 100 ms); if it fails, the copy falls back to an unmarked write.
- Deleting a secret rewrites `vault.json`, but that is not secure erasure on SSD or APFS, and older copies (`vault.json.bak`, backups) keep it until replaced.
- No independent security audit is on record. A security review is part of the 1.0 gate; until then, the design is documented here so that it can be reviewed, and reviews are welcome.
