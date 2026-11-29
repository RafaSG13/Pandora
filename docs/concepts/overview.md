# How Pandora works

## What is stored where

```mermaid
flowchart TD
    PW["Master password"] -->|"Argon2id (64 MiB, 3 passes)"| WK["Wrapping key"]
    WK -->|unwraps| DK["Random data key"]
    DK -->|"XChaCha20-Poly1305, one sealed record per secret"| VAULT[("vault.json<br/>values, names, categories, notes, dates")]
    VAULT -. "copy before every write" .-> BAK[("vault.json.bak")]
```

| Data | Where |
| ---- | ----- |
| Secret **values** and previous values | `vault.json` in the user config directory, inside each secret's record, encrypted with the data key. Values are text up to 32 KB. |
| **Names**, categories, user names, notes, tags, dates | The same records in `vault.json`. The previous version of the file is kept as `vault.json.bak`, also ciphertext and complete. |
| **Share identity** and trusted peers | Inside `vault.json`, encrypted (see [Sharing](../security/sharing.md)). |
| **Audit log** (optional) | `audit.log`, one encrypted line per action (see [History and audit log](../guides/history-and-audit.md)). |
| **Settings** | `config.json` next to the vault. Plain text, never contains secrets. |

The user config directory is `~/Library/Application Support` on macOS, `$XDG_CONFIG_HOME` or `~/.config` on Linux and `%AppData%` on Windows.

Nothing is stored anywhere else on the system. The vault file is pretty-printed JSON with one sealed record per line; without the master password it shows only the number of secrets and each record's size, rounded up to 256 bytes. A sealed manifest lists every record, so a record deleted, added, swapped or replaced by an older copy makes the vault fail to open instead of silently changing.

## Two keys, one password

Pandora never encrypts your data directly with the master password.

1. A random 32-byte **data key** is generated once, when the vault is created.
2. The master password is stretched with **Argon2id** into a **wrapping key**, which seals the data key. The sealed data key is stored in `vault.json` as `wrapped_key`.
3. The data key encrypts the metadata, every value, the share identity and the audit log.

Changing the master password (`pandora passwd`) only re-wraps the data key, so no record needs to be rewritten (`--rotate-key` also replaces the key and re-seals every record). The trade-off is described under [known limitations](../security/threat-model.md#known-limitations).

## The session

`Unlock` derives the wrapping key, opens the data key and keeps it in a package-level session in memory. Every operation in the `store` package returns `ErrLocked` without it. `Lock` zeroes it. The interface drops the session after an idle timeout (5 minutes by default, `lock_minutes`) or when you press `L`. Memory wiping is best effort: Go does not guarantee that copies are erased.

## Layers

```mermaid
flowchart TD
    main["cmd/pandora"] -->|no arguments| tui["internal/tui<br/>terminal interface"]
    main -->|subcommand| cli["internal/cli<br/>scripts and CI"]
    tui --> store["internal/store<br/>vault, sharing"]
    cli --> store
    tui --> config["internal/config"]
    cli --> config
    store --> VF[("vault.json")]
```

The interface and the command line talk to the storage layer only, and always by **title**. The storage layer maps a title to its random record ID internally. Export and import files and callers never see IDs. The [architecture notes](../ARCHITECTURE.md) go package by package.

## Write ordering

Every write is ordered so that a failure cannot lose data:

- Every write loads and decrypts the vault first and aborts on error, so a corrupt or tampered vault is never overwritten.
- Only the records that changed are sealed again, plus the manifest.
- Vault writes go through a temporary file in the same directory and an atomic rename, after copying the previous contents to `vault.json.bak`.
- Writers hold an exclusive OS file lock (`vault.lock`), so two Pandora processes serialise instead of overwriting each other.
