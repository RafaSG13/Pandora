# Scripting and CI

Pandora's command line is built for scripts: data goes to stdout, messages and errors to stderr, and exit codes are stable.

## Exit codes

| Code | Meaning |
| ---- | ------- |
| `0` | Success |
| `1` | Runtime error, including a refused confirmation |
| `2` | Usage error (bad flag, missing argument) |
| `3` | Only from `pandora expiring`: something is expired or expiring (not an error; stdout still carries the list) |

## Unlocking without a terminal

Commands that read or write secrets need the master password. On a terminal Pandora asks for it with a hidden prompt (three attempts). With no terminal, it reads `PANDORA_MASTER_PASSWORD` and prints a one-time warning that environment variables can be visible to other processes of your user. With neither, the command exits with `1`.

!!! warning "Be deliberate in CI"
    A master password in an environment variable is only as safe as the runner. See [Use a vault in CI](#use-a-vault-in-ci) before you put one there.

## Inject secrets into one command

```sh
pandora run -s github-token=GITHUB_TOKEN -s aws-key=AWS_SECRET_ACCESS_KEY -- ./deploy.sh
```

Each secret becomes an environment variable for that process and its children only. `ENV_NAME` defaults to the title upper-cased with other characters replaced by `_`. `run` fails before starting anything if a secret is missing and exits with the command's exit code.

## Read a value

```sh
TOKEN="$(pandora get -n github-token)"
```

`-n` (or `--no-newline`) omits the trailing newline. Without it `get` prints the value followed by a newline, so `add` then `get` reproduces the file you piped in.

## Store a secret from a pipeline

```sh
printf '%s' "$NEW_TOKEN" | pandora add github-token -c Tokens --expires 2027-01-31
pandora add deploy-key < ~/.ssh/id_ed25519      # multi-line values work
```

Empty values, values over 32 KB, duplicate titles, invalid dates and invalid tags are rejected.

## Expiry checks

`pandora expiring` lists secrets that have expired or expire within a window (default 14 days, or `expiry_warn_days` from the config) and exits `3` when the list is not empty:

```sh
# crontab: notify on Mondays when something is due
0 9 * * 1  pandora expiring --within 30d || notify-send "Pandora: secrets expiring"
```

`--json` prints `{title, category, expires, days, status}` objects, with `days` negative once expired.

## Machine-readable output

`pandora list --json`, `history --json`, `log --json`, `peer list --json` and `expiring --json` print JSON for tools such as `jq`. They never include values.

## Dotenv files

`pandora env -s a=VAR_A -s b=VAR_B > .env` writes dotenv lines. It refuses when stdout is a terminal unless `--force`. Delete the file when you are done; it holds plain text.

**Templates.** Put `pandora://TITLE` where a value goes (`password: pandora://db-password`) and run `pandora inject -i config.tmpl -o config.yml`; the file is created with mode `0600`. For environment variables, `pandora run --env-file .env.tmpl -- ./app` reads lines such as `DB_PASSWORD=pandora://db-password`, so the template can be committed and no value is written to disk. Titles with spaces are written `pandora://My%20Key`.

## Use a vault in CI

From 1.2.0 on there is a GitHub action that installs Pandora and a container image. This job runs one command with one secret:

```yaml
steps:
  - uses: actions/checkout@v7
  - uses: RafaSG13/Pandora/setup-pandora@v1.2.0
    with:
      version: 1.2.0
  - run: pandora run -s deploy-token=DEPLOY_TOKEN -- ./deploy.sh
    env:
      PANDORA_VAULT: ${{ github.workspace }}/ci/vault.json
      PANDORA_MASTER_PASSWORD: ${{ secrets.PANDORA_MASTER_PASSWORD }}
```

The action works on Linux, macOS and Windows runners. It downloads the release, and checks it against `checksums.txt` and against the build provenance of that exact version before it unpacks anything. It needs the [GitHub CLI](https://cli.github.com), which GitHub's own runners have. To pin it, replace `v1.2.0` after the `@` by the commit SHA of the tag.

Rules that keep the secrets safe:

- **Make a vault for CI.** Put in it only what the job needs, never your personal vault. Anyone who can read the repository can copy a committed vault and guess its password offline, so generate a long one: `pandora gen --length 40`.
- **Set the password on the one step that uses it**, from the CI system's secret store, not on the job or the workflow: every other step, and every action, could read it there. Do not offer it to workflows that run code from forks.
- **Use `run`, not `env` or `get`.** `run` gives the value to one process, takes the password variables out of its environment and writes no value to disk.
- **Your CI does not mask the values.** It masks the secrets it stores, here only the master password. If the command prints a value, it stays in the log. When a value must go through the shell, mask it first; on GitHub: `echo "::add-mask::$TOKEN"`, one line at a time.
- **The vault can be read-only.** Reading never changes `vault.json`. If the configuration folder is not writable either, Pandora warns that it could not check for sync conflicts and goes on.
- **Changing the password does not protect old copies.** A vault in the git history still opens with the old one. If the password leaks, replace the secrets themselves.

### Container image

`ghcr.io/rafasg13/pandora` (amd64 and arm64) holds only the static binary and runs as an unprivileged user. It reads the vault at `/vault.json`:

```sh
docker run --rm -e PANDORA_MASTER_PASSWORD -v "$PWD/vault.json:/vault.json:ro" \
  ghcr.io/rafasg13/pandora:1.2.0 get -n deploy-token
```

`-e` without a value passes the variable on without writing the password in the command line. If the vault is readable only by you (mode `0600`, as Pandora creates it), add `--user "$(id -u)"`. The image has no shell or other programs, so to use `pandora run` copy the binary into your own image:

```dockerfile
COPY --from=ghcr.io/rafasg13/pandora:1.2.0 /usr/bin/pandora /usr/bin/pandora
```

Check where an image comes from with `gh attestation verify oci://ghcr.io/rafasg13/pandora:1.2.0 --repo RafaSG13/Pandora`.

## Shell completion

`pandora completion bash|zsh|fish|powershell` prints a completion script. Titles and categories are offered only when `PANDORA_MASTER_PASSWORD` is exported, because they are encrypted. See the [command-line guide](../reference/cli.md#shell-completion).
