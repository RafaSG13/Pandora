# Backup and recovery

The master password cannot be recovered, so a backup is the only way back from a lost or damaged vault.

## Encrypted backups

`export --values` never writes plaintext values. The document, titles included, is encrypted with [age](https://age-encryption.org) using a scrypt passphrase recipient and ASCII-armored; `age -d backup.age` can decrypt it too. The passphrase must be at least 10 characters when exporting; it is prompted for twice without echo, or read from `PANDORA_PASSPHRASE` when there is no terminal (environment variables can be visible to other processes of your user, so prefer the prompt where possible; a warning is printed and `pandora run` removes the variable from the child's environment). Export files are created with mode `0600`, and an existing file is only replaced with `--force`. Export without `--values` is **plain text**: names, categories, notes and dates, but no values.

## Timestamped backups

`vault.json.bak` only holds the state before the last save, so a mistake that is saved twice is gone. `pandora backup` copies `vault.json` (already encrypted, no new key) to `backups/vault-YYYYMMDDTHHMMSS.mmmZ.json` in the config folder, never in a synced folder, and keeps the newest `backups_keep` (10 by default); older ones are deleted. `pandora backup -o DIR` writes the copy to `DIR` instead and never deletes anything there. An identical copy of the newest backup is not repeated.

Unless `backups_auto` is `false`, Pandora also makes one by itself before an `import` that replaces existing secrets and before a `merge` that changes the vault, and a first one of the new vault after `passwd`.

`pandora doctor` lists the backups with their date and number of secrets. `pandora doctor --fix --from NAME` restores one: it must open with your master password, and the vault it replaces is kept as a new backup (or as `vault.json.corrupt` when it is damaged), so the restore can be undone.

Changing the master password or rotating the key **deletes every timestamped backup**: they are sealed under the old password, so keeping them would keep that password working. A backup therefore always opens with the password in force when you made it, which is the current one.

## Recovering a damaged vault

If `pandora list` says the vault file is corrupt, run `pandora doctor`. When `vault.json.bak` opens with your master password, `pandora doctor --fix` puts it back; the damaged file is kept as `vault.json.corrupt`. The backup is the state before your last change, so that change is lost. A wrong password never restores anything, and with no usable `vault.json.bak`, `pandora doctor` points at a usable timestamped backup when there is one (`--fix --from NAME`); with none, only an export made with `pandora export --values` can bring your secrets back.

## Copying the vault file

`vault.json` holds every secret, values and previous values included, and `vault.json.bak` holds the version before the last change, also complete. A copy of `vault.json` is therefore a full backup, usable together with your master password: put it back in the config folder to restore. A copy of the file can be opened by anyone who knows the master password at the time of the copy, so after a suspected leak change it with `pandora passwd --rotate-key`. `export --values` remains the portable backup, independent of the master password.
