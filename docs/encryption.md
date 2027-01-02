# Encryption and Secrets

A dotfiles repository is usually public, or at least pushed somewhere you do not
fully control. statemate keeps secrets out of it in two ways, and both rest on
one [age](https://age-encryption.org) key, or a [gpg key](#using-gpg-instead):

| | [`#enc` files](attributes.md#enc) | [Bitwarden references](secrets.md) |
|---|---|---|
| The repository holds | age ciphertext | only a reference, such as `{{ bitwarden "github" "field" "token" }}` |
| The value lives | in the repository | in your Bitwarden vault |
| Applying needs | your age key | your age key, and the vault for the first fetch |
| Best for | whole files: an SSH config, a kubeconfig, an app's settings | single values inside otherwise ordinary files |

This page sets up both.

## 1. Create an age key

```bash
mkdir -p ~/.config/statemate
age-keygen -o ~/.config/statemate/key.txt
chmod 600 ~/.config/statemate/key.txt
```

`age-keygen` prints the public key, which looks like `age1pq1…` and is about 2000
characters long. The file holds the private key, `AGE-SECRET-KEY-PQ-1…`, and the
public key in a comment.

These are post-quantum keys, the default in age 1.4. Classic keys, from an older
`age-keygen` or from `age-keygen -pq=false`, keep working. They look like
`age1ql3z7…` and `AGE-SECRET-KEY-1…`. See [Changing keys](#changing-keys) to
replace one.

The `age-keygen` command comes with age (`brew install age`, `pacman -S age`).
statemate itself has age built in and does not need the `age` binary.

## 2. Configure it

```yaml
# mate.yaml
age:
  identity: "~/.config/statemate/key.txt"
  recipients:
    - age1pq1…        # the whole public key, on one line
```

- `recipients` is what files are encrypted *to*. Public keys are safe to commit.
- `identity` is the private key used to decrypt. Only the path is committed, so
  use the same path on every machine.

## 3. Back up the private key

**Without the private key, every `#enc` file is unrecoverable.** Store a copy
somewhere that does not depend on this repository. A password manager works well:
statemate's author keeps it as a custom field of a Bitwarden item, which is also
what makes [setting up a new machine](new-machine.md) a single step: `mate init`
writes the key back from there, when `mate.yaml` says where it is kept:

```yaml
init:
  files:
    - target: ~/.config/statemate/key.txt
      content: '{{ bitwarden "statemate" "field" "age-key" }}'
```

Instead of a file, you can have statemate read the key from the password manager
on demand with `identity_command`:

```yaml
age:
  identity_command: "rbw get statemate --field age-key"
  recipients: [age1pq1…]
```

The command must print the `AGE-SECRET-KEY-…` line. The comment lines of the file
`age-keygen` wrote may be there too.

It runs only when there is something to decrypt, such as an `#enc` file or the
secrets cache, and once per command. Only `mate init` can run it more often, as it
reads the configuration again after each step. Shell completion never runs it, so
Tab does not open a password prompt.

To use a different key for one run, or on a machine whose config names none, set
`STATEMATE_KEY_FILE` to its path. It overrides `identity` and `identity_command`:

```bash
STATEMATE_KEY_FILE=~/backup/key.txt mate cat ssh/.ssh/config#enc
```

## 4. Encrypt files

Add a file encrypted from the start:

```bash
mate add --encrypt ~/.ssh/config
```

Or encrypt one that is already managed:

```bash
mate encrypt ssh/.ssh/config          # becomes ssh/.ssh/config#enc
```

The repository now holds armored ciphertext, while `~/.ssh/config` stays plaintext.
To work with encrypted sources:

```bash
mate edit ~/.ssh/config     # decrypt to a temp file, edit, re-encrypt on save
mate cat ssh/.ssh/config#enc
mate diff                   # diffs the decrypted content
```

To make `git diff` readable too, see
[Tips: readable diffs](tips.md#readable-diffs-for-encrypted-files).

Renaming a file to `#enc` by hand does not encrypt it. `mate doctor` reports
any `#enc` file that holds plaintext, in every source and for every
profile, so it is caught before the secret is committed. To fix it, remove
`#enc` from the name and run `mate encrypt` on the file.

### More than one key

Each machine can have its own key; list every public key under `recipients`.
Files are encrypted to the recipients at the time they are encrypted, so after
adding a key, re-encrypt existing files for the new machine to read them. Naming a
recipient that is already listed, and whose key this machine has, does just that:

```bash
mate rekey age1pq1…
```

The keys must all be post-quantum or all classic: age refuses to mix them, so
statemate reports such a list as an error.

One shared key, kept in a password manager, avoids that bookkeeping.

### Changing keys

The `age` command may print this for a file encrypted to a classic key, for
example through the [git diff filter](tips.md#readable-diffs-for-encrypted-files):

```text
age: warning: the encrypted file could be decrypted by a future quantum computer
```

The warning is harmless: the file still decrypts. It goes away once the file is
encrypted to a post-quantum key. To replace a key, for this or any other reason,
commit or set aside other changes and run:

```bash
mate rekey --generate --dry-run   # lists the files
mate rekey --generate
```

This creates a post-quantum age key, adds it to the `identity` file next to the old
one, replaces the old key under `recipients` in `mate.yaml`, and re-encrypts every
`#enc` file, for all profiles, and the secrets cache. The files are never on disk
unencrypted. If a source file cannot be decrypted, the rotation stops before replacing
files. An unreadable secrets cache produces a warning and is skipped. If the run is
interrupted, everything can still be read, and the same command finishes the job.

Before it changes anything, mate says what it will do and asks. `--yes` skips the
question, and is needed without a terminal. With `identity_command`, generating the key
is a separate first step, described below.

Then back up the new key as in [step 3](#3-back-up-the-private-key) above, put it on
your other machines, and commit. Until the next `mate apply`, `mate status` lists the
re-encrypted files as changed.

Other git checkouts inside the repository, such as worktrees, are left alone, unless
they are in a source.

To switch to a key that exists already, name it. mate must be able to decrypt with it
on this machine, so an age key has to be in the `identity` file first, next to the old
one, and a gpg key in the keyring or on a card:

```bash
mate rekey age1pq1…                                   # an age public key
mate rekey 0123456789ABCDEF0123456789ABCDEF01234567   # a full gpg fingerprint
```

- **From age to gpg, or back**, works the same way. The old block stays in `mate.yaml`
  so that older files can be read, and `encrypt_with` names the new tool. For a gpg
  key, mate encrypts and decrypts one test message first, which may ask for the PIN.
- **With several recipients**, mate asks which one to replace. When the new key cannot
  stand next to the others, as with a post-quantum key and classic ones, it replaces
  them all, and says so before it asks to continue.
- **With `identity_command`**, `mate rekey --generate` writes `new-key.txt` beside the
  local config without prompting. It refuses to overwrite an existing key there. This
  step leaves the recipients unchanged. Store the new key so that the command prints
  both keys, then run `mate rekey` with the new public key. The output spells out the
  steps.
- **With `STATEMATE_KEY_FILE` set**, the new key goes in that file. Put it where
  `mate.yaml` looks for it too.
- **With `age`, `gpg` or `encrypt_with` in the
  [local config](configuration.md#local-config)**, `mate rekey` stops, since those
  replace what `mate.yaml` says.

Keep the old key somewhere safe to read old commits. Changing keys does not protect
what is already in git history: anyone with the old key can still decrypt it, so if
that key leaked, change the secrets themselves too.

### Using gpg instead

An existing gpg key works too, including one on a YubiKey or another smartcard.
List its full fingerprint, as `gpg --list-keys` prints it:

```yaml
# mate.yaml
gpg:
  recipients:
    - 0123456789ABCDEF0123456789ABCDEF01234567
```

That replaces steps 1 to 3. statemate runs `gpg`, which finds the secret key itself
and asks for the passphrase or PIN through gpg-agent. On another machine, import the
public key first, and for a card run `gpg --card-status` once with it plugged in.

- **PIN prompts in the terminal** need `export GPG_TTY=$(tty)` in your shell's
  startup file, as for any use of gpg.
- **Touch.** `mate apply`, `status` and `diff` decrypt each `#enc` file they look at.
  If your YubiKey asks for a touch each time, `ykman openpgp keys set-touch dec cached`
  makes one touch last 15 seconds. Don't run `mate status` in the background, as in a
  [status bar](tips.md#status-in-your-status-bar) or a [timer](tips.md#notify-when-something-changes): each refresh can ask for the PIN or a touch.
- **Backup.** A key that exists only on a card is lost with the card. Keep a copy, or
  list a second recipient.

age and gpg files can sit side by side, as each is decrypted with the one that
encrypted it. When both have recipients, say which one encrypts:

```yaml
encrypt_with: gpg
```

It applies whenever statemate writes an `#enc` file, so `mate edit` on an age file
saves it with gpg. The secrets cache uses the age identity if there is one, unless
`encrypt_with` is `gpg`.

## 5. Secrets from Bitwarden

For values that already live in your vault, reference them from a
[template](templates.md) instead of committing them at all:

```gotemplate
# git/.config/gh/hosts.yml#tmpl
github.com:
  oauth_token: {{ bitwarden "github.com" "field" "gh-cli-token" }}
```

For another password manager, see [1Password](secrets.md#1password),
[KeePassXC](secrets.md#keepassxc) and
[Other password managers](secrets.md#other-password-managers).

You need the [Bitwarden CLI](https://bitwarden.com/help/cli/) (`bw`), logged in
once:

```bash
bw login
mate secrets update
```

`mate secrets update` finds every reference, asks for your master password if the
vault is locked, and stores the values in a local cache encrypted with your own
key. From then on `mate apply`, `status` and `diff` read the cache and never
touch the vault, and `mate apply` fetches only references it has not seen before.
See [Secrets](secrets.md) for the reference syntax and the cache.

### Generating files from secrets

A source's `.mate.yaml` can create files straight from the vault, without a
source file per secret. This one writes one SSH private key per name in a
variable:

```yaml
# mate.yaml
profiles:
  work:
    variables:
      sshKeys: [laptop-work-ssh-key, github-ssh-key]
```

```yaml
# ssh/.mate.yaml
generate:
  {{- range $key := (var "sshKeys") }}
  - target: ".ssh/keys.d/id_{{ $key }}"
    mode: "0600"
    content: |
{{ indent 6 (bitwarden $key "ssh" "private") }}
  {{- end }}
```

Each name is a Bitwarden SSH-key item. `indent 6` keeps the multi-line key inside
the YAML block scalar. See [`generate`](configuration.md#generate).

## What needs what

| Operation | Needs |
|-----------|-------|
| `mate encrypt`, `mate add --encrypt` | `recipients` |
| Deploying, `mate cat`, `mate eval` on an `#enc` file | `identity` or `identity_command` |
| `mate edit` on an `#enc` file | both |
| Reading the secrets cache | `identity` or `identity_command` |
| `mate secrets update` | The same identity and the [provider's CLI](secrets.md#requirements), such as `bw` for Bitwarden |
| `mate rekey` | the old key and the new one |
| Importing into an `#enc` source ([`#import`](attributes.md#import)) | `recipients` |

With gpg, `gpg.recipients` stands in for the identity and the recipients, as long as
the secret key is in the gpg keyring.

Without the key, statemate stops with an error instead of deploying
ciphertext or writing the secrets cache unencrypted.
