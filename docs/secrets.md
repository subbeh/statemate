# Secrets

Secrets are referenced inline in [templates](templates.md) and fetched from
Bitwarden, 1Password, KeePassXC, or
[any password manager with a CLI](#other-password-managers), into a local
encrypted cache. There is no secrets section in the config — a reference in a
template is the declaration.

```gotemplate
{{ bitwarden "github.com" "field" "gh-cli-token" }}
{{ onepassword "op://Private/github/token" }}
{{ keepassxc "Work/github" "Password" }}
{{ secret "pass show github/token" }}
```

## Why a cache

`mate apply` reads secrets from the cache, never from the password manager directly. That
means `apply`, `status` and `diff` work without unlocking your vault, and without
a network round trip per secret.

Two commands talk to password managers: `mate secrets update`, which re-reads every
reference, and `mate apply`, which fetches only references missing from the cache
before it reads or deploys anything. If that fetch fails, the apply stops.
`--dry-run` only reports how many it would fetch.

`mate apply --source` fetches what that source and its hooks need, and what the
`.mate.yaml` of every other source needs, since each run reads them all.

Everything else only reads the cache, so on a new machine run `mate apply` or
`mate secrets update` first. `mate status` and `mate diff` stop when a file needs
a secret that is not cached, and list all that are missing. `mate apply <path>`
does the same before it writes anything, also for a secret that only a hook of
that path needs.

Because values are cached, a changed secret in the vault is not picked up until
the next `mate secrets update`.

The cache lives at `~/.local/state/statemate/secrets.age` (or
`$XDG_STATE_HOME/statemate/secrets.age`), encrypted to your **local age identity
only** rather than to the recipients in `mate.yaml`, since it never leaves the
machine. With [gpg](encryption.md#using-gpg-instead) it is encrypted to the
recipients whose secret key is on this machine. With neither configured, statemate
refuses to fetch rather than write secrets to disk unencrypted. Override the
location with:

```yaml
secrets_cache: "~/.local/state/statemate/secrets.age"
```

A cache that cannot be read, as after you changed your key, is replaced
with a warning by the next full `mate apply` or `mate secrets update`.

## Requirements

- For `bitwarden`, the [Bitwarden CLI](https://bitwarden.com/help/cli/) (`bw`),
  logged in with `bw login`. For `rbw`, use [`secret`](#other-password-managers).
- For `onepassword`, the [1Password CLI](https://www.1password.dev/cli/) (`op`).
- For `keepassxc`, `keepassxc-cli`, which comes with KeePassXC, and the
  [`keepassxc:`](configuration.md#keepassxc) config.
- For `secret`, whatever its command runs.
- An age identity, `identity` or `identity_command` in
  [`age:`](configuration.md#age), or [`gpg:`](configuration.md#gpg) recipients,
  used to encrypt the cache. See [Encryption](encryption.md) for creating a key.

When the Bitwarden vault is locked, statemate unlocks it for you: first with `bw unlock`
alone (for biometric or PIN unlock), then by asking for your master password,
which is handed to `bw` through an environment variable rather than the command
line. The session lasts for that one `mate` run. To unlock once for several
runs, export `BW_SESSION` yourself:

```bash
export BW_SESSION=$(bw unlock --raw)
```

Every fetch from Bitwarden runs `bw sync` first, so recent vault changes are seen.

## Bitwarden

```gotemplate
{{ bitwarden "<item-name>" "<type>" "<field>" }}
```

`<item-name>` is the item's name in your vault, matched exactly. If two items share
a name, the first one wins.

| Type | `<field>` | Returns |
|------|-----------|---------|
| `field` | the custom field's name | A custom field's value |
| `login` | `username`, `password`, or `uri` | Part of a login item; `uri` is the first URI |
| `ssh` | `private` or `public` | An SSH key item's key |
| `attachment` | the attachment's filename | The attachment, **base64-encoded** |
| `totp` | *(ignored, pass `""`)* | The TOTP code generated at fetch time, which is cached like everything else, so it is stale by the time a file is deployed |

```gotemplate
{{ bitwarden "github.com" "field" "gh-cli-token" }}
{{ bitwarden "github.com" "login" "password" }}
{{ bitwarden "work-ssh-key" "ssh" "private" }}
{{ bitwarden "gpg-keys" "attachment" "user@example.com.priv.asc" }}
{{ bitwarden "github.com" "totp" "" }}
```

### Attachments

Attachments come back base64-encoded, because they may be binary. Decode them for
text content:

```gotemplate
{{ bitwarden "gpg-keys" "attachment" "key.asc" | base64Decode }}
```

`bitwardenAttachment` is a two-argument shorthand:

```gotemplate
{{ bitwardenAttachment "gpg-keys" "key.asc" | base64Decode }}
```

### Multi-line values

An SSH key or certificate needs indenting to sit inside structured output:

```gotemplate
sshKey: |
{{ indent 2 (bitwarden "work-key" "ssh" "private") }}
```

## 1Password

```gotemplate
{{ onepassword "op://<vault>/<item>/<field>" }}
```

The argument is a
[secret reference](https://www.1password.dev/cli/secret-reference-syntax/), as
**Copy Secret Reference** in the 1Password app gives it. The
query parameters of `op read` work too:

```gotemplate
{{ onepassword "op://Private/github/token" }}
{{ onepassword "op://Private/work-ssh/private key?ssh-format=openssh" }}
```

With the [desktop app integration](https://www.1password.dev/cli/app-integration/),
the app asks for your approval and statemate adds no question of its own. An
account you added with `op account add` asks for its password, once per `mate`
run. To sign in once for several runs, run `eval $(op signin)` yourself. A service
account or a Connect server needs only its environment variables.

With several accounts, `OP_ACCOUNT` picks one for the whole run. For a single
reference to another account, use
[`secret`](#other-password-managers) with `op read --account`.

## KeePassXC

```gotemplate
{{ keepassxc "<entry>" "<attribute>" }}
```

`<entry>` is the entry's path in the database, with its groups. `<attribute>` is
`Password`, `UserName`, `URL`, `Notes`, `Title`, or the name of an additional
attribute:

```gotemplate
{{ keepassxc "Work/github" "Password" }}
{{ keepassxc "Work/github" "api-token" }}
```

Set the database in the config:

```yaml
keepassxc:
  database: ~/Passwords.kdbx
  key_file: ~/.config/keepassxc/my.key   # only if the database needs one
```

statemate asks for the database password once per `mate` run and hands it to
`keepassxc-cli` on its standard input, never on the command line. Without a
terminal, it reads the password as a line from its own standard input.

A database without a password, or one that needs a YubiKey, works only through
[`secret`](#other-password-managers), with `keepassxc-cli show` and its
`--no-password` or `--yubikey` option.

## Other password managers

`secret` takes one shell command, and its output is the value:

```gotemplate
{{ secret "pass show github/token" }}
{{ secret "rbw get --field token github" }}
```

The command runs with `sh -c`, and only when the functions above would read the vault:
during a fetch, and in `mate init`. Everything else reads the cache. That is the
difference with [`cmd`](templates.md#statemates-own), which runs on every render.

- One trailing newline is removed from the output, the rest is kept as it is. For
  a file that must end in a newline, such as an SSH key, put one after the
  reference.
- The command can use the terminal, so a password manager can ask to be unlocked.
  statemate does not log in to it or unlock it.
- A command fails when it exits non-zero or prints nothing. A pipeline exits with
  the status of its last command, which can hide that an earlier one failed. Take
  the output apart in the template instead:

```gotemplate
{{ secret "pass show github" | splitList "\n" | first }}
```

Password managers can be mixed, also in one template:

```gotemplate
github = {{ bitwarden "github.com" "field" "gh-cli-token" }}
work = {{ onepassword "op://Work/api/token" }}
home = {{ secret "pass show home/api" }}
```

To use another one per profile, use a condition. Only the command of the branch
that is taken runs:

```gotemplate
{{ if eq .Profile "work" }}{{ onepassword "op://Work/github/token" }}
{{- else }}{{ secret "pass show github/token" }}{{ end }}
```

Or keep the command in a [variable](configuration.md#variables), which profiles
that extend another inherit:

```yaml
variables:
  github_token: pass show github/token
profiles:
  work:
    variables:
      github_token: op read op://Work/github/token
```

```gotemplate
{{ secret .Vars.github_token }}
```

## Commands

```bash
mate secrets update             # fetch every discovered secret
mate secrets update "github*"   # only items whose name starts with "github"
mate secrets update github.com  # only the item named exactly "github.com"
mate secrets update "op read*"  # only secret commands that start with "op read"
mate secrets list              # every reference, with cache status
mate secrets status            # only those needing a fetch
```

The pattern is an exact item name, `secret` command, 1Password reference or
KeePassXC entry, or a prefix ending in `*`;
other glob characters are not supported.

If references name an item or field that does not exist, or a command that fails,
the fetch names them all and fails. What a failing command printed on stdout is
never shown. The secrets it did find are saved, and one that failed keeps the value
it had in the cache. The same goes for a password manager that fails as a whole, as
after a wrong password: the secrets of the others are still saved.

`mate status` counts secrets needing a fetch as `sN` in `--short`.

## Discovery

statemate finds references by **rendering every template** with the secret
functions replaced by a recorder: `#tmpl` files in active sources, `#tmpl` scripts
in any `.matescripts/`, every source's `.mate.yaml`, and the `run:` steps of
[hooks](hooks.md). This means a reference inside a conditional is only discovered when that branch is taken under the current
profile — which is usually what you want, since the other branch's secret is not
needed on this machine.

It also means a template that fails to parse is skipped, and its secrets never
fetched. The `mate secrets` commands warn about each one they skip.

The recorder returns a placeholder, so a reference that depends on the value of
another secret, as inside `{{ if eq (bitwarden …) "x" }}`, may go unnoticed. Ask
for it before the condition instead:
`{{ $token := bitwarden "api" "field" "token" }}`. For the same reason a `secret`
command cannot be put together from another secret or the output of `cmd`: the
fetch would run it with the placeholder in it.

During discovery `cmd` returns an empty string rather than shelling out,
`required` never fails, and `base64Decode` passes its input through, so nothing
aborts the walk. A reference inside
`{{ if cmd "..." }}` may therefore go unnoticed — put such a condition on a
variable instead.

## Keeping secrets out of the repository

Two mechanisms, for different needs:

- **Secret references**, such as `bitwarden` and `secret` — the value lives in your vault, and only
  a reference is committed. Best for credentials that already belong in a password manager.
- **[`#enc` files](attributes.md#enc)** — the value is committed as
  ciphertext. Best for files that are wholly secret, like a private key, and
  for machines that must apply without vault access.

They compose: an `#enc#tmpl` file is decrypted, then rendered, so it can
hold secret references too.
