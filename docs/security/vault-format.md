# Vault format

`vault.json` is Pandora's one persistent file: it holds every secret, values included, encrypted. **The format is an API**: it is versioned, additive and covered by tests. This page describes version 3.

## Location and permissions

`<user config dir>/pandora/vault.json`, unless the `vault_path` setting (or `PANDORA_VAULT`) names another file; symlinks are followed, so a save writes the link's target and the link stays. The directory is `0700` and the file `0600` on Unix. Windows has no POSIX modes and relies on the user profile's ACLs.

In `<user config dir>/pandora`, wherever the vault is:

| File | Purpose |
| ---- | ------- |
| `backups/vault-<UTC stamp>.json` | Timestamped byte copies of `vault.json` (see [Backup and recovery](../guides/backup-and-recovery.md#timestamped-backups)). Deleted whenever the password or data key changes, so none holds an old wrapping. |
| `vault.json.bak` | The previous version, values included, still encrypted. Copied before every write. A password change or key rotation writes the new vault to both files, so the backup never keeps the old wrapping. |
| `vault.json.corrupt` | A damaged `vault.json` kept aside by `pandora doctor --fix` when it restores the backup. A password change or key rotation deletes it, because it may hold the old wrapping. |
| `vault.lock` | Exclusive write lock (`flock`, or `LockFileEx` on Windows). Never deleted. The kernel drops the lock when a process dies, so there is no stale-lock cleanup. |
| `config.json` | Optional settings. Never contains secrets. |
| `audit.log`, `audit.log.1` | Optional encrypted audit log, rotated at 1 MiB. |
| `vault.synced.json` | The merge base for [folder sync](../guides/sync.md): a byte copy of the last vault file this machine knows the other machines also had. Encrypted like `vault.json`. |
| `vault.written` | The SHA-256 of the last 8 vault files this machine wrote, one per line, so Pandora can tell a file synced in from another machine from its own. |

## Structure

```json
{
  "kdf": {"alg": "argon2id", "memory_kib": 65536, "salt": "<b64 16 B>", "threads": 4, "time": 3},
  "manifest": "<b64 nonce24 || ciphertext>",
  "records": {
    "0b6f...<32 hex>": "<b64 nonce24 || ciphertext>",
    "9a1c...<32 hex>": "<b64 nonce24 || ciphertext>"
  },
  "sharing": "<b64 nonce24 || ciphertext>",
  "version": 3,
  "wrapped_key": "<b64 nonce24 || ciphertext>"
}
```

- `kdf` holds the Argon2id parameters and salt. They are bounded before any derivation (see [Cryptography](cryptography.md)).
- `wrapped_key` is the random 32-byte data key sealed with XChaCha20-Poly1305 under the key Argon2id derives from the password (AAD `pandora-v2-key`). A failed open means "wrong password".
- `records` maps each record ID to that secret's sealed record. The ID is 32 random lowercase hex characters and never changes for a secret.
- `manifest` is a sealed map of record ID to the hex SHA-256 of that sealed record (AAD `pandora-v3-manifest`).
- `sharing` is present once you have used `pandora id` or `pandora peer`. It holds your share identity and the trusted peers, sealed under the data key.

The file is pretty-printed JSON with sorted keys and **one record per line**. A save re-seals only the records whose content changed; unchanged records keep their exact bytes, so editing one secret changes that record's line and the manifest line.

## Records

Each record is sealed on its own under the data key with a fresh nonce, with AAD `pandora-v3-record` followed by a zero byte and the record ID, so a ciphertext cannot be moved to another ID. Before sealing, the record's JSON is padded with spaces to a multiple of 256 bytes. The plaintext is:

```json
{"value": "ghp_...", "added": 1763215200000000000, "modified": 1763820000000000000,
 "title": "github-token", "category": "Tokens",
 "username": "rafa", "created": "2026-11-15", "updated": "2026-11-20",
 "expires": "2027-01-31", "notes": "https://github.com/settings/tokens",
 "tags": ["ci", "prod"],
 "history": [{"value": "ghp_old...", "replaced": "2026-11-20"}]}
```

| Field | Meaning |
| ----- | ------- |
| `value` | The secret's value: text up to 32 KB. Empty for a secret imported without values. |
| `added` | When the record was created (Unix nanoseconds). Orders secrets with the same `created` date. |
| `modified` | When the record last changed (Unix nanoseconds). A [merge](../guides/sync.md) keeps the newer side of a secret changed on two machines. Absent in records written before 0.9; the merge then compares `updated`. |
| `title` | The secret's name, unique within the vault. |
| `category`, `username`, `notes` | Free-form text. Never put a secret in the notes. |
| `created`, `updated`, `expires` | `YYYY-MM-DD`. `updated` and `expires` are optional. |
| `tags` | Normalised: trimmed, lowercase, unique, sorted. At most 10 tags of at most 24 characters, with no spaces or commas. |
| `history` | Previous values with the date each was replaced, newest first, up to `history_depth`. |

## Manifest

The AEAD protects each record, but not the set of records. On load, the records must match the manifest exactly, in count and in every hash. This detects a deleted record, an added or duplicated one, an older copy of a record put back, and swapped records. Any mismatch makes the vault corrupt: it is reported and never overwritten.

Rolling back the **whole** file to an older complete copy is not detectable.

## What the file reveals

To someone with a copy of `vault.json` but not the master password:

- the number of secrets;
- each record's size, rounded up to 256-byte blocks (value and history together);
- across two copies, which records changed;
- the file's timestamps.

Titles, categories, notes, dates and values are not visible.

Titles, categories, user names and notes must not contain control characters or invisible formatting characters (bidirectional overrides, zero-width space, BOM), so no stored text can inject terminal escape sequences or imitate another title. The zero-width joiner stays allowed for emoji.

## Compatibility rules

- **New record fields are `omitempty` with a safe default.** Older records load unchanged, and a record that does not use the field is written in the old shape.
- A real format change gets a new `version`.
- An older Pandora that does not know a field ignores it and **drops it on its next write**. Downgrading after using a feature can lose that data.
- A `vault.json` with a `version` newer than this Pandora understands is refused and never repaired.
- Pandora 0.7 and earlier used format 2, which kept the values in the OS keyring. This version does not read it (nor a pre-0.2 `metadata.json`): it stops without changing anything and explains how to carry the secrets over with `export --values` and `import --values`. See [Upgrading from 0.7](../getting-started/installation.md#upgrading-from-07).

## Integrity and failure behaviour

- A record or manifest that fails to decrypt, or a record set that does not match the manifest, is an error, never an empty vault. Mutating commands abort rather than overwrite a vault they cannot read.
- Writes go to a temporary file in the same directory followed by `rename`, so a crash cannot leave a half-written file.
- `pandora doctor` classifies `vault.json` and `vault.json.bak` as OK, missing, corrupt, newer than this Pandora, or wrong password. It restores the backup only when your password opens the backup and `vault.json` is missing or corrupt. See [Backup and recovery](../guides/backup-and-recovery.md).

For the full code-level description, see the [architecture notes](../ARCHITECTURE.md).
