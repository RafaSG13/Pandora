# Stability promise

## Promise

From 1.0.0 Pandora follows [SemVer](https://semver.org). Everything under **Frozen** changes only by addition in minor releases. Removing or renaming anything, or changing what it means, needs 2.0. Code that reads Pandora's output must ignore JSON keys and commands it does not know.

Everything under **May change in minor releases** is not part of the promise.

[`internal/cli/testdata/surface.txt`](https://github.com/RafaSG13/Pandora/blob/main/internal/cli/testdata/surface.txt) records the frozen command, flag, exit-code and JSON-key surface, and a test fails when the code stops matching it. Another test fails when a command or flag is missing from the table below.

## Frozen

### Commands and flags

One row per command, in `pandora help` order. Flags may come before or after the positional arguments. `--` ends flag parsing; for `run`, everything after the first `--` is the child command. The global flag `--vault FILE|PROFILE` (also `--vault=VALUE`) may precede the command, or stand alone to open the interface on that vault. `help`, `-h` and `--help` are aliases, as are `version` and `--version`. The full help text of every flag is in [Command flags](reference/cli-flags.md).

| Command | Flags | Arguments |
| ------- | ----- | --------- |
| `list` | `-c`/`--category`, `-t`/`--tag`, `--json` | none |
| `expiring` | `--within`, `--json` | none |
| `get` | `-n`/`--no-newline`, `--copy`, `--version` | `TITLE` |
| `history` | `--json` | `TITLE` |
| `restore` | `--version` | `TITLE` |
| `log` | `--since`, `--json` | none |
| `add` | `-c`/`--category`, `-u`/`--username`, `-t`/`--tag`, `--notes`, `--expires` | `TITLE` |
| `edit` | `--title`, `-c`/`--category`, `-u`/`--username`, `-t`/`--tag`, `--notes`, `--expires`, `--value-stdin` | `TITLE` |
| `tag` | none | `add TITLE TAG...`, `rm TITLE TAG...` |
| `profile` | `--json` | `list` |
| `rm` | `-y`/`--yes` | `TITLE` |
| `run` | `-s`/`--secret`, `--env-file` | `… -- CMD [ARGS...]` |
| `inject` | `-i`/`--input`, `-o`/`--output`, `--force` | none |
| `askpass` | none | `[PROMPT]` |
| `man` | none | `[COMMAND]` |
| `env` | `-s`/`--secret`, `--force` | none |
| `export` | `--values`, `-o`/`--output`, `--force`, `--to`, `-s`/`--secret` | none |
| `import` | `--format`, `--values`, `--overwrite`, `--dry-run`, `-c`/`--category` | `FILE` (`-` = stdin) |
| `merge` | `--base`, `--into` | `[OTHER...]` |
| `id` | none | none |
| `peer` | `-y`/`--yes`, `--json` | `add NAME KEY\|KEYFILE`, `list`, `rm NAME` |
| `backup` | `-o`/`--output` | none |
| `doctor` | `--fix`, `--from`, `-y`/`--yes` | none |
| `passwd` | `--rotate-key` | none |
| `gen` | `--length`, `--charset`, `--count` | none |
| `config` | none | `path`, `get [KEY]` |
| `version` | none | none |
| `completion` | none | `bash`, `zsh`, `fish`, `powershell` |

### Exit codes

| Code | Meaning |
| ---- | ------- |
| `0` | Success. |
| `1` | Runtime error, including a refused or cancelled confirmation, `doctor` with problems left, and a refused `merge`. |
| `2` | Usage error, including `env` refusing to print to a terminal. |
| `3` | Only from `expiring`: something is expired or expiring. |

`run` exits with the child's exit code.

### Standard output

Data goes to stdout, messages to stderr. These stdout formats are frozen:

- `get`: the raw value followed by a newline, or without it with `-n`. On a terminal the value is sanitised.
- `env`: dotenv `KEY=value` lines, quoted by the rule in the [command-line guide](reference/cli.md).
- `gen`: one secret per line.
- `id`: the share key on one line (the fingerprint goes to stderr).
- `config path`: one line. `config get KEY`: the value. `config get`: `key = value` lines in the order of the settings.
- `version`: begins with `pandora <version>`.
- `man`: roff source of the manual page of `pandora` or of one command, for `man -l -`.
- `askpass`: the answer and a newline, nothing else; every question goes to the terminal. Run as `pandora-askpass` (a link or copy of the binary), Pandora behaves as `pandora askpass -- ARGS...`.

`run` and `env` derive a variable name from a title as follows: ASCII letters are upper-cased, digits are kept, every other character becomes `_`.

### JSON output

Every `--json` output is an indented array, `[]` when empty, and every key is always present.

| Command | Element |
| ------- | ------- |
| `list` | `{title, category, username, created, expires, tags}`: `tags` is an array; dates are `YYYY-MM-DD` or `""`. |
| `expiring` | `{title, category, expires, days, status}`: `status` is `expired` or `expiring`. |
| `history` | `{version, replaced}` |
| `log` | `{time, action, title}`: `time` is RFC 3339 UTC; `title` is `""` for actions on the whole vault. `action` is an open set, currently `add`, `edit`, `rm`, `get`, `copy`, `reveal`, `restore`, `run`, `env`, `inject`, `askpass`, `export`, `import`, `merge`. |
| `peer list` | `{name, fingerprint}` |

### Persisted and exchange formats

- The export document `{format: "pandora-export", version: 1, exported, values_included, secrets: [{title, category, username?, created, updated?, expires?, notes?, tags?, value?}]}`, where `?` means the key may be absent. It is plain JSON, or age-encrypted with a scrypt passphrase when written with `--values`.
- `vault.json` version 3: see [Vault format](security/vault-format.md). New fields are optional.
- `pandora-share` version 1 and the `pandora-share-1:` share key: see [Sharing](security/sharing.md).
- The `import --format` values `pandora`, `dotenv`, `bitwarden-json`, `1password-csv`, `1password-1pux`, `chrome-csv` and `keepass-xml`.
- The git merge driver command `pandora merge --base %O --into %A %B`.
- `vault_path` in `config.json` and `PANDORA_VAULT`, and `profiles` with `--vault`.

### Configuration and environment

- The `config.json` keys and what they mean: see [Configuration](reference/configuration.md), including the action names under `keys`.
- Environment variables: `PANDORA_MASTER_PASSWORD`, `PANDORA_PASSPHRASE`, `PANDORA_VAULT`, `PANDORA_LOCK_MINUTES`, `PANDORA_ASCII` and `NO_COLOR`.

## May change in minor releases

- The interface: keys and default bindings, layout, colours and glyphs.
- The table output of `list`, `expiring`, `history`, `log` and `peer list`.
- Every message on stderr and its wording.
- Help and usage text.
- The report text of `merge`, `doctor` and `import`.
- The inside of the completion scripts.
- The hidden commands `__complete` and `__clear-clipboard`.
- The names of the side files in the config folder (`vault.json.bak`, the `backups` folder, `vault.lock`, `audit.log`, `vault.synced.json`, `vault.written`).
- The default key-derivation cost for new vaults; existing vaults keep opening.
