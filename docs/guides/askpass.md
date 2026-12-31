# Filling password prompts

Programs that ask for a password (`sudo`, `ssh`, `git`) can ask Pandora instead of the keyboard. They do it through an *askpass helper*: a program they run to get the answer. Pandora is its own helper when it is started under the name `pandora-askpass`.

When a program starts the helper, Pandora asks for the master password on your terminal, lets you pick the secret (or reuses the one you picked before for this prompt), and prints it for the calling program. Nothing else is printed on stdout; the picker and every question go to the terminal.

## Create the helper

`pandora-askpass` is a link or copy of the same binary.

- **Homebrew, `.deb` and `.rpm`:** the package installs the link.
- **Linux and macOS:** `ln -s "$(command -v pandora)" ~/.local/bin/pandora-askpass`
- **Windows with Scoop:** `scoop shim add pandora-askpass "$(scoop prefix pandora)\pandora.exe" '--' askpass`
- **Windows, other installs:** `copy pandora.exe pandora-askpass.exe`

You can also run it by hand: `pandora askpass 'Password: '`.

## sudo

```sh
SUDO_ASKPASS=~/.local/bin/pandora-askpass sudo -A systemctl restart nginx
```

## ssh and ssh-add

```sh
SSH_ASKPASS=~/.local/bin/pandora-askpass SSH_ASKPASS_REQUIRE=force ssh server
```

`SSH_ASKPASS_REQUIRE` needs OpenSSH 8.4 or later. Pandora also handles the other kinds of prompt `ssh` sends to the helper: the host-key question (`yes/no`) is relayed to you, and confirmation requests from `ssh-add -c` (`SSH_ASKPASS_PROMPT=confirm`) ask `y/N` without opening the vault.

## git

```sh
GIT_ASKPASS=~/.local/bin/pandora-askpass git push
# or, permanently:
git config --global core.askPass ~/.local/bin/pandora-askpass
```

git asks twice, once for `Username for '...'` and once for `Password for '...'`. For a username prompt Pandora answers with the **username** of the secret, so fill in the username field of the secret you use for git.

## Remembering the choice

The first time a prompt appears, the picker lists the secrets that best match the words of the prompt (`github.com` matches a secret called `github`) and you can type a number, or text to filter the list. After you pick one, Pandora offers to remember it. If you say yes, the secret gets a tag `askpass:<12 hex digits>` that is derived from the prompt text, so the same prompt is answered without a picker from then on. The tag is encrypted with everything else. To forget the choice, remove the tag:

```sh
pandora list --json   # the tags of each secret are listed; look for askpass:...
pandora tag rm TITLE askpass:0123456789ab
```

The tag uses one of the ten tags a secret can have. When a secret has no free tag, the fill still works and only remembering fails.

## Limits

- **The master password is asked every time.** Pandora has no unlock agent, so each fill is a full unlock.
- **Single-line values only.** The helper protocol carries one line; a value with a line break is refused.
- **A terminal is needed.** The helper talks to `/dev/tty` (the console on Windows). Programs started without one, such as git inside an IDE, fail with exit code 1.
- The vault must already exist: askpass never creates one.

The prompt text comes from the calling program and is shown with control characters made visible. See the [threat model](../security/threat-model.md) for what a fake prompt can and cannot do.
