# Installation

**Homebrew** (tested on macOS; the formula also has Linux entries):

```sh
brew install RafaSG13/tap/pandora
```

**Scoop** (Windows, from 1.2.0):

```powershell
scoop bucket add pandora https://github.com/RafaSG13/scoop-bucket
scoop install pandora
```

**Debian, Ubuntu, Fedora and relatives** (from 1.2.0). Download the `.deb` or `.rpm` for your CPU (`amd64` or `arm64`) from the [Releases page](https://github.com/RafaSG13/Pandora/releases) and install the file:

```sh
sudo apt install ./pandora_<version>_linux_<arch>.deb   # Debian, Ubuntu
sudo dnf install ./pandora_<version>_linux_<arch>.rpm   # Fedora, RHEL
```

The packages include the manual pages and the `pandora-askpass` link. There is no apt or dnf repository, so the system does not update Pandora: install the newer package over the old one. The packages are not signed; check them like the archives below.

**GitHub Actions and containers** (from 1.2.0): the `setup-pandora` action and the image `ghcr.io/rafasg13/pandora`, see [Use a vault in CI](../guides/scripting-and-ci.md#use-a-vault-in-ci).

**Pre-built binary.** Download the archive for your OS and CPU from the [Releases page](https://github.com/RafaSG13/Pandora/releases), check it against `checksums.txt`, and put `pandora` on your `PATH`:

```sh
shasum -a 256 -c checksums.txt --ignore-missing
tar -xzf pandora_<version>_<os>_<arch>.tar.gz
install -m 0755 pandora /usr/local/bin/pandora
```

Every release archive and package also carries a signed build-provenance attestation, made by the release workflow on GitHub. With the [GitHub CLI](https://cli.github.com) you can check that the archive you downloaded was built from this repository's workflow:

```sh
gh attestation verify pandora_<version>_<os>_<arch>.tar.gz --repo RafaSG13/Pandora
```

`checksums.txt` alone proves less, because it is downloaded from the same place as the archive. The binaries are still not code-signed by Apple or Microsoft or notarised. On macOS, Gatekeeper may block a downloaded binary: run `xattr -d com.apple.quarantine pandora` once, or build from source.

**With Go** (the version in the `go` directive of [`go.mod`](https://github.com/RafaSG13/Pandora/blob/main/go.mod)):

```sh
go install github.com/RafaSG13/Pandora/cmd/pandora@latest
```

**From a checkout:**

```sh
git clone https://github.com/RafaSG13/Pandora.git
cd Pandora
make build          # builds bin/pandora with the version embedded
```

Check the install with `pandora --version`.

### Platform requirements

Pandora keeps everything in its own encrypted vault file and needs no system secret store, so it also works headless (servers, containers, WSL, CI). Copying to the clipboard needs:

| Platform | Clipboard                                   |
| -------- | ------------------------------------------- |
| macOS    | `pbcopy` / `pbpaste` (built in)             |
| Windows  | built in                                    |
| Linux    | `wl-clipboard` (Wayland; needed to conceal), `xclip` or `xsel` (X11) |
| WSL      | `clip.exe` and `powershell.exe` (built in)  |

## Upgrading from 0.7

Pandora 0.8 stores values in the vault file instead of the OS keyring and cannot read data from 0.7 or earlier. There is no automatic migration: on old data every command and the interface stop with this message and change nothing:

```text
the vault was made by Pandora 0.7 or earlier, which this version cannot read (nothing was changed). To keep your secrets: run 'pandora export --values -o FILE' with Pandora 0.7, move <config dir>/vault.json and the vault.json.bak, audit.log and metadata.json in <config dir> (those that exist) out of the way, then run 'pandora import --values FILE' with this version
```

1. **Before upgrading**, with 0.7, export everything (it asks for the master password, then a passphrase twice) and check the file:

    ```sh
    pandora export --values -o backup.age
    pandora import --values --dry-run backup.age
    ```

2. Upgrade: `brew upgrade pandora` (or install the new binary).
3. Move the old files out of the config folder (`~/Library/Application Support/pandora` on macOS, `$XDG_CONFIG_HOME/pandora` or `~/.config/pandora` on Linux, `%AppData%\pandora` on Windows): `vault.json`, `vault.json.bak`, `audit.log` (and `audit.log.1`), `metadata.json`, those that exist. `config.json` can stay.
4. Import with 0.8. This creates the new vault: choose a master password, then enter the export passphrase.

    ```sh
    pandora import --values backup.age
    ```

5. Once the secrets are checked, delete `backup.age` securely.

Not carried over:

- Value history.
- The share identity and trusted peers: `pandora id` shows a new key; re-add your peers, and they must re-add you.
- The old audit log. It is sealed under the old data key; keep the moved file only if you want to read it with 0.7.

**Old keyring entries.** 0.8 leaves the old entries (service `pandora-cli`, one per value chunk) untouched. Delete them once the import is checked:

- macOS: Keychain Access, search `pandora-cli`, or repeat `security delete-generic-password -s pandora-cli` until it fails.
- Linux: `secret-tool clear service pandora-cli`.
- Windows: Credential Manager entries whose name starts with `pandora-cli` (`cmdkey /list`).

**Going back.** Homebrew keeps only the latest formula, so after `brew upgrade` the way back is the 0.7.0 archive from the [Releases page](https://github.com/RafaSG13/Pandora/releases). The old vault files you moved still work with it, together with the keyring entries if you have not deleted them.
