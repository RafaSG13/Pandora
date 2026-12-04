# Syncing between machines

Pandora never opens a network connection. To use the same secrets on several machines, keep `vault.json` in a folder that a sync tool you already trust moves between them: Syncthing, iCloud Drive, Dropbox, Nextcloud, or a git repository. Pandora merges the edits that two machines make before the tool syncs, so neither side is lost.

## Set it up

1. On the first machine, point Pandora at a file in the synced folder and move the vault there:

    ```sh
    pandora config path        # where config.json lives
    # in config.json: {"vault_path": "~/Sync/pandora/vault.json"}
    mv "<config folder>/vault.json" ~/Sync/pandora/vault.json
    ```

    Or set `PANDORA_VAULT=~/Sync/pandora/vault.json` instead of editing `config.json`.
2. Wait for the folder to sync, then set the same `vault_path` on the other machines. They open the vault with the same master password.

Only `vault.json` goes into the synced folder. The backup, the write lock, the audit log and the sync bookkeeping (`vault.synced.json`, `vault.written`) stay in each machine's own config folder.

### Which tool

- **Syncthing** (recommended): machine to machine, no cloud account, and it keeps the losing side of a conflict as `vault.sync-conflict-….json`.
- **iCloud Drive**: turn off *Optimise Mac Storage* for the folder (or the whole of iCloud Drive), or macOS may evict the file and Pandora sees a missing vault. Conflicts appear as `vault 2.json`.
- **Dropbox** and **Nextcloud**: conflicts appear as `vault (… conflicted copy ….json`.
- **git**: see [below](#git).

## Conflicts

When two machines change the vault before the sync tool has moved either change, the tool keeps one file as `vault.json` and leaves the other next to it as a conflict copy. Pandora looks for these copies by name (never by reading other files) each time it opens the vault:

- the interface asks whether to merge them now (`y`), or leaves them for later (any other key);
- every CLI command warns on stderr, and `pandora merge` merges them.

```sh
pandora merge
# Merged 1 file into /Users/rafa/Sync/pandora/vault.json.
#   conflict: "github-token" changed on both sides; kept the newer change, the other value is its newest previous value
```

The copies are deleted after the merged vault is written. A merge that cannot be done (see [Refused merges](#refused-merges)) changes nothing.

### What a merge does

Pandora compares both files with the last version this machine knows the other side also had (the *merge base*, kept locally as `vault.synced.json`). Secrets are matched by an internal ID, so a renamed secret is still the same secret.

| Situation | Result |
| --------- | ------ |
| Changed on one side only | That change. |
| Added on one side | Added. |
| Deleted on one side, unchanged on the other | Deleted. |
| Changed differently on both sides | The newer change wins; the other value becomes the secret's newest previous value. Reported. |
| Deleted on one side, changed on the other | Kept, with the change. Reported. |
| Added on both sides with the same title | Both kept; the merged-in one is renamed `Title (2)`. Reported. |

Nothing is lost: a value that loses a conflict is in the secret's history (`pandora history TITLE`, `pandora restore TITLE`, or `H` in the interface), even when `history_depth` is 0. The next change to that secret trims the history to `history_depth` again.

"Newer" is decided by the time of the change on the machine that made it. If the clocks of your machines disagree, the older edit can win; the other value is then one step back in the history.

The reports name titles, never values.

### Without a merge base

A machine has no base until it has seen a vault written by another machine (for example right after setting `vault_path`). A merge without a base keeps every secret from both sides, so a secret deleted on one machine comes back. Pandora says so (`no merge base`, `may be a deleted secret coming back`); delete it again if needed.

### Refused merges

Pandora refuses, and writes nothing, when:

- the files use different data keys: `pandora passwd --rotate-key` was run on one machine. Carry the other file's changes over by hand: open it on its own with the password it had (`PANDORA_VAULT=/path/to/copy pandora export --values -o changes.age`), import what you need into the vault (`pandora import --values --overwrite changes.age`, or re-enter the few changes), then delete the copy.
- the master password, or the sharing identity (`pandora id`, `pandora peer`), changed on both machines.
- a file is damaged, or the master password does not open it.

A master password changed on one machine only is taken over by the merge (`the vault now uses the master password of the merged-in file`).

## Merging files by hand

`pandora merge OTHER...` merges any vault files that use the same data key into the vault, whatever their names. `--base FILE` names the common ancestor; by default it is the local merge base.

`--into FILE` merges into another vault file instead of the vault and rewrites that file; it asks for the master password of that file and uses no base unless `--base` is given. Exit status: 0 merged, 1 refused (nothing written), 2 usage error.

## git

Pandora never runs git, but `pandora merge` works as a git merge driver, so a vault in a repository merges on `git pull` instead of conflicting:

```sh
echo 'vault.json merge=pandora' >> .gitattributes
git config merge.pandora.driver "pandora merge --base %O --into %A %B"
```

The driver needs the master password: run git from a terminal, or set `PANDORA_MASTER_PASSWORD` for that command. The repository then holds every old version of the vault; see the next section.

## Old copies

Sync tools with versioning, backups and git keep old `vault.json` files. Each opens with the master password it had, and `pandora passwd` alone keeps the data key, so an old copy plus an old password gives access to the secrets of that time. After a suspected password leak use `pandora passwd --rotate-key`: the new data key opens nothing in the old copies. Then merge or re-sync, because the other machines' files can no longer be merged with the rotated vault.

See the [threat model](../security/threat-model.md) for what a copy of `vault.json` reveals.
