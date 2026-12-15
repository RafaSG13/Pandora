# Command-line guide

`pandora` with no arguments opens the interface. With a command it runs non-interactively, which suits scripts and CI. Data goes to stdout, messages and errors to stderr. Exit codes: `0` success, `1` runtime error (including a refused confirmation), `2` usage error, `3` only from `pandora expiring` (something is expired or expiring). `pandora help` and `pandora <command> -h` list the flags. Manual pages come with the release archives and Homebrew (`man pandora`, `man pandora-get`); `pandora man [COMMAND]` prints one as roff, for example `pandora man get | man -l -` (`mandoc -a` on macOS). Flags may come before or after the arguments. The global flag `--vault FILE|PROFILE` goes before the command and picks the vault for that run: a profile name from `profiles` in `config.json`, or a vault file (a path with a separator, or starting with `.` or `~`). It beats `PANDORA_VAULT` and `vault_path`; alone it opens the interface on that vault.

| Command | What it does |
| ------- | ------------ |
| `pandora list [--category C] [--tag T] [--json]` | Titles, categories, creation and expiry dates, and tags. Never shows values. `--tag` (`-t`) keeps secrets that have the tag; repeat it or separate with commas to require several. `--json` always includes every key: `username` is `""` and `tags` is `[]` when there are none. |
| `pandora expiring [--within 14d] [--json]` | Lists secrets that have expired or expire within the window, soonest first (never values). The window is `--within` (days, `14` or `14d`) or else `expiry_warn_days` from the config file (default 14). Exits `3` when the list is not empty and `0` when nothing is due, so cron and CI can act on it. `--json` prints an array of `{title, category, expires, days, status}`: `days` is negative once expired and `status` is `expired` or `expiring` (today counts as expiring); an empty result is `[]`. |
| `pandora get <title> [-n] [--copy]` | Prints the value followed by a newline, so `add` then `get` reproduces the file you piped in. `-n` or `--no-newline` omits the newline (for `$(...)` and pipes). `--copy` puts the value on the clipboard instead of printing it, concealed like the TUI copy; a detached helper clears it after `clipboard_seconds` if it still holds the value, even though the command has already exited. Exit `1` if the secret does not exist. |
| `pandora history <title> [--json]` | Lists the previous values of a secret, newest first: `-1` is the latest, with the date it stopped being current. Never prints values. `--json` prints `[{version, replaced}]`; a secret without history gives `[]`. |
| `pandora get <title> --version -1` | `get` also reads a previous value: `0` is the current one (default), `-1` the one before, `-2` the one before that. Exit `1` if there is no such version. |
| `pandora restore <title> [--version -1]` | Makes a previous value current again. The value it replaces becomes `-1`, so a restore can be undone with another `restore`. |
| `pandora log [--since 7d\|12h\|YYYY-MM-DD] [--json]` | Prints the audit log, oldest first: time (local), action and secret title, never values. Needs the master password. `--json` prints `[{time, action, title}]` with `time` in RFC 3339 UTC; an `export` of metadata only has an empty title. If `audit_log` is off and nothing was ever recorded it says so on stderr. Lines that cannot be read are counted in a warning. |
| `pandora profile list [--json]` | Lists the vault profiles of `config.json`: name, vault file and `*` for the one in use. `--json` prints `[{name, path, active}]`. Never unlocks the vault. |
| `pandora add <title> [-c CATEGORY] [-u USERNAME] [--tag TAG] [--notes TEXT] [--expires YYYY-MM-DD]` | Stores a new secret. The value is read from stdin when piped (any number of lines, one trailing newline removed; `pandora add key < id_ed25519`) or typed at a hidden prompt on a terminal (one line). `--username` (`-u`) records a login or e-mail. `--tag` (`-t`) may be repeated or comma-separated. Empty values, values over 32 KB, duplicate titles, invalid dates and invalid tags are rejected. |
| `pandora edit TITLE [--title NEW] [-c CAT] [-u USER] [-t TAG ...] [--notes TEXT] [--expires DATE] [--value-stdin]` | Changes only the fields whose flags are given (`""` clears one; `--tag` replaces the whole tag set); history, the creation date and the record are kept. `--value-stdin` also replaces the value (stdin, or a hidden prompt on a terminal). Nothing is written when nothing changes. Without any flag it opens the value and then the notes in `$VISUAL` or `$EDITOR` (arguments allowed, split on spaces), through a `0600` file in a private directory that is overwritten and deleted afterwards. Editors may keep swap, backup or undo files with the secret, and Pandora only warns about it. Notes must stay on one line. |
| `pandora tag add\|rm TITLE TAG...` | Adds or removes tags without touching any other field. Prints `No change` when nothing changes. |
| `pandora rm <title> [-y]` | Deletes a secret. Asks on a terminal; without a terminal it refuses unless `-y` is given. |
| `pandora run [-s TITLE[=ENV_NAME] ...] [--env-file FILE ...] -- cmd args...` | Runs `cmd` with each secret in an environment variable that exists only for that process. `ENV_NAME` defaults to the title upper-cased with other characters replaced by `_`. Fails before running anything if a secret is missing; exits with the command's exit code. `--env-file FILE` (repeatable) reads `NAME=value` lines in dotenv syntax and replaces every `pandora://TITLE` reference in a value by the secret (other values pass through; empty values are ignored); a name set by both `-s` and a file, or by two files, is a usage error. |
| `pandora env -s TITLE[=ENV_NAME] [-s ...] [--force]` | Prints one `KEY=value` line per secret, in dotenv format (`pandora env -s github-token > .env`). Names default as in `run`. Values made only of letters, digits and `_./:@%+-` are bare; anything else is double-quoted with `\\`, `\"`, `\n`, `\r` and `\$` escaped, so multi-line values stay on one line. Because it prints values, it refuses (exit `2`) when stdout is a terminal unless you pass `--force`. Fails before printing anything if a secret is missing. |
| `pandora inject [-i TEMPLATE] [-o FILE] [--force]` | Copies a template (stdin by default) replacing each `pandora://TITLE` reference by the secret's value, multi-line values included. A title ends at whitespace, a quote, a bracket or one of ``$,;\|&``; write other characters percent-encoded (`pandora://My%20Key`). Values are inserted once and never re-scanned. With `-o FILE` the file is created with mode `0600` and an existing file is refused unless `--force`; on stdout it refuses (exit `2`) a terminal unless `--force`. An unknown title fails before anything is written. Audit log: one `inject` entry per distinct secret. |
| `pandora export [--values] [-o FILE] [--force]` | Writes the metadata as JSON. With `--values` the values are included and the whole file is encrypted. |
| `pandora import FILE [--format FORMAT] [--values] [--overwrite] [--dry-run] [-c|--category C]` | Reads a file (`-` for stdin). `--format` is `pandora` (default, Pandora's own export), one of the formats in [Importing from other tools](../guides/importing.md). Existing titles are skipped unless `--overwrite`; with the Pandora format values are restored only with `--values`. The whole file is validated before anything is written. `--dry-run` lists what would be imported, replaced and skipped and writes nothing. |
| `pandora doctor [--fix] [-y]` | Checks `vault.json` and `vault.json.bak` against your master password and ends with `OK: the vault opens and holds N secrets.` when the vault is fine. `--fix` restores a damaged or missing `vault.json` from the backup, values included (asks unless `-y`; the damaged file is kept as `vault.json.corrupt`). Exits `1` while problems remain. |
| `pandora merge [--base FILE] [--into FILE] [OTHER...]` | Merges vault files into the vault: with no `OTHER`, the conflict copies a sync tool left next to it, which are then deleted. Changes on both sides are kept; where both changed one secret, the newer change wins and the other value goes into its history. `--base` names the common ancestor (default: the last synced vault). `--into FILE` merges into another vault file instead (a git merge driver: `pandora merge --base %O --into %A %B`). Exits `1` and writes nothing when the files use different data keys or the master password changed on both sides. See [Syncing between machines](../guides/sync.md). |
| `pandora id` | Prints this vault's share key (stdout) and its fingerprint (stderr). |
| `pandora peer add NAME KEY\|KEYFILE [-y]` / `peer list [--json]` / `peer rm NAME [-y]` | Manage the vaults you trust to exchange secrets with. `add` shows the key's fingerprint and asks you to confirm it matches `pandora id` on the other machine. |
| `pandora export --values --to PEER [-s TITLE ...]` | Encrypts (and signs) just those secrets for a trusted peer; `pandora import FILE --values` on the other machine opens it with no passphrase and rejects unsigned, altered or foreign files. |
| `pandora passwd [--rotate-key]` | Changes the master password (needs a terminal). Values stay valid. `--rotate-key` also replaces the data key and re-encrypts every value, so an old copy of `vault.json` plus the old password opens nothing current; use it after a suspected leak. It also replaces your share identity: peers must remove this vault and add it again (the new fingerprint is printed). |
| `pandora version` | Prints the version, commit and build date (also `pandora --version`). |
| `pandora gen [--length 8-128] [--charset alnum\|symbols\|hex] [--count 1-100]` | Prints random secrets (default: one of 24 letters and digits) using `crypto/rand`. Stores nothing. |
| `pandora config path` / `config get [KEY]` | Prints where `config.json` lives (the file need not exist), or the effective settings after merging environment, file and defaults (one `key = value` per line, or just the value for one key). Read-only: edit the file by hand. |
| `pandora completion bash\|zsh\|fish\|powershell` | Prints a shell completion script (see below). |

## Examples

```sh
printf '%s' "$TOKEN" | pandora add github-token -c Tokens --expires 2027-01-31
pandora list --category tokens --json
pandora list --tag prod --tag db            # secrets with both tags
pandora run -s github-token=GITHUB_TOKEN -- gh api user
pandora env -s github-token=GITHUB_TOKEN > .env   # dotenv file; delete it when done
pandora inject -i config.tmpl -o config.yml        # config.tmpl holds pandora://TITLE references
pandora export -o names.json                # metadata only, plain JSON
pandora export --values -o backup.age       # prompts twice for a passphrase
PANDORA_PASSPHRASE=... pandora import backup.age --values --overwrite
```


## Shell completion

Completion offers commands, flags, secret titles (`get`, `rm`, `run -s`), categories (`-c`) and file names. Names are encrypted, so titles and categories are offered only when `PANDORA_MASTER_PASSWORD` is exported in your shell; otherwise completion stays silent about them and never prompts. Values are never read.

```sh
# bash    (add to ~/.bashrc)
source <(pandora completion bash)
# zsh     (add to ~/.zshrc, after compinit)
source <(pandora completion zsh)
# fish
pandora completion fish > ~/.config/fish/completions/pandora.fish
# PowerShell
pandora completion powershell | Out-String | Invoke-Expression
```

For the flags of every command exactly as the program prints them, see [Command flags](cli-flags.md).
