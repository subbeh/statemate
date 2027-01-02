# Configuration

Statemate reads three levels of configuration:

| File | Purpose |
|------|---------|
| `mate.yaml` in the repository | The configuration itself, committed and shared |
| `~/.config/statemate/config.yaml` | Machine-local overrides, not committed |
| `.mate.yaml` in a source directory | Settings scoped to one source |

The repository config may be YAML or TOML: `mate.yaml`, `mate.yml` and
`mate.toml` are looked for in that order, and the same goes for `.mate.yaml` in a
source. The local config is YAML only: `config.yaml`, or `config.yml`. The
**directory containing the config file is the source directory**, and relative
paths in `sources`, `var_files` and `include` resolve against it. Other paths,
such as `age.identity`, `keepassxc.database` and `secrets_cache`, should be absolute or start with
`~/`.

Unknown keys are ignored without a warning, so a misspelt key simply has no
effect. `mate doctor` and `mate check` catch most of the mistakes that matter.

### Finding the config

statemate does not search parent directories. It uses the first of:

1. `--config` / `-c` on the command line
2. `$STATEMATE_DIR`
3. `source_dir` in the [local config](#local-config)
4. the current directory

`mate init` writes `source_dir` for you, so after setup `mate` works from any
directory. `mate config source-dir` prints the directory in use.

## `mate.yaml`

```yaml
sources: [zsh, nvim, git]
default_source: misc
target_base: "~"

profiles:
  work:
    extends: base
    detection:
      hostname: "work-*"

age:
  identity: "~/.config/statemate/key.txt"
  recipients: ["age1..."]

variables:
  email: "you@example.com"
  gpg_key: '{{ cmd "gpg --list-secret-keys --with-colons | awk -F: ''/^fpr/{print $10; exit}''" }}'

var_files:
  - .matedata/secrets.yaml

packages:
  - fd
  - ripgrep

include:
  - packages.yaml

ignore:
  - "*.md"
  - .DS_Store

editor: nvim
diff_tool: delta
aur_helper: paru
secrets_cache: "~/.local/state/statemate/secrets.age"
```

### Keys

| Key | Type | Description |
|-----|------|-------------|
| `sources` | list | Source directories to scan, relative to the source directory or absolute |
| `default_source` | string | Source `mate add` uses when none is given |
| `target_base` | string | Root to deploy into. Defaults to `~` |
| `profiles` | map | Profile definitions — see [Profiles](#profiles) |
| `profile` | string | Force a profile, skipping detection |
| `source_dir` | string | Where to find `mate.yaml`. Only meaningful in the local config |
| `editor` | string | Editor for `mate edit`, with any arguments (`code --wait`). Overrides `$VISUAL` and `$EDITOR`; falls back to `vi` |
| `diff_tool` | string | External diff tool for `mate diff`, and for the `[d]iff` answers to `mate apply`'s confirmation and to a conflict, with any arguments. Run as `<tool> <old> <new>` |
| `age` | map | Encryption with age — see [age](#age) |
| `gpg` | map | Encryption with gpg — see [gpg](#gpg) |
| `encrypt_with` | string | `age` or `gpg`: which one encrypts when both have recipients — see [gpg](#gpg) |
| `keepassxc` | map | The KeePassXC database — see [keepassxc](#keepassxc) |
| `variables` | map | Values available to templates as `.Vars`. Values may be templates — see [variables](#variables) |
| `var_files` | list | YAML/TOML files to load variables from |
| `env` | map | Environment variables for everything mate runs. Also valid inside a profile — see [env](#env) |
| `packages` | list | Packages to install — see [Packages](packages.md) |
| `hooks` | map | Commands to run when matching files change — see [Hooks](hooks.md) |
| `init` | map | Packages and credential files `mate init` sets up on a new machine — see [init](#init) |
| `include` | list | Files to merge `packages`, `variables` and `init` from. Also valid inside a profile |
| `ignore` | list | gitignore-style patterns excluded from scanning |
| `aur_helper` | string | AUR helper binary, `yay` or `paru`. If unset, `yay` is used if installed, else `paru` |
| `secrets_cache` | string | Path to the encrypted secrets cache |
| `log_file` | string | Append an audit log of what each run changed to this file — see [Logging](troubleshooting.md#logging) |
| `log_level` | string | `debug`, `info`, `warn` or `error`. Defaults to `info` |

### `age`

```yaml
age:
  identity: "~/.config/statemate/key.txt"
  identity_command: "op read op://Private/age/key"
  recipients:
    - age1pq1…
```

`identity` is a path to an age private key file, as written by `age-keygen`, used
for decryption. Alternatively `identity_command` runs a command that prints the
key on stdout, which is useful when the key lives in a password manager rather
than on disk. If both are set, `identity_command` wins. Its output is
the `AGE-SECRET-KEY-…` line, with or without the comments `age-keygen` writes. It
runs at most once per command, and only when there is something to decrypt.

`recipients` are the public keys files are encrypted *to*: post-quantum
(`age1pq1…`) or classic (`age1…`), but not both kinds together. Include every key
that needs to read them. SSH keys are not supported as recipients.

[Encryption](encryption.md) walks through creating a key and storing it.

### `gpg`

```yaml
gpg:
  recipients:
    - 0123456789ABCDEF0123456789ABCDEF01234567
```

`recipients` are the full fingerprints of the keys files are encrypted *to*, as
`gpg --list-keys` prints them. Names, email addresses and short key IDs are not
accepted. statemate runs the `gpg` command, which finds the secret key in its own
keyring or on a smartcard, so there is no `identity` to set.

`age` and `gpg` can be used together. A file is decrypted with whichever one
encrypted it. When both have recipients, `encrypt_with` names the one to encrypt
with, and encrypting without it is an error:

```yaml
encrypt_with: gpg
```

See [Using gpg instead](encryption.md#using-gpg-instead).

### `keepassxc`

```yaml
keepassxc:
  database: ~/Passwords.kdbx
  key_file: ~/.config/keepassxc/my.key
```

`database` is the file that [`keepassxc`](secrets.md#keepassxc) references read.
`key_file` is only for a database that needs one next to its password.

### `variables`

A variable's value may be a template, which is how a value comes from a shell
command:

```yaml
variables:
  hostname_short: '{{ cmd "hostname -s" }}'
  gpg_keys:
    - '{{ cmd "gpg --card-status | awk ''/Signature key/{print $NF}''" }}'
```

Quote the value: an unquoted `{` starts a YAML map. Any string containing `{{` is
rendered, including list items and nested keys, and so are the values from
`include`, `var_files` and profile `variables`. All the
[template functions](templates.md#functions) and variables such as `.OS` and
`.Hostname` are available, except the [secret](secrets.md) functions. `.Vars` holds the unrendered
values, so one templated variable cannot use another's result.

Variables render whenever templates do, which is most commands, so keep commands
fast. A failing `cmd` aborts the command you ran. To keep a literal `{{` in a
value, write `{{ "{{" }}`.

### `var_files`

Loads variables from YAML or TOML files, merged in order after `variables`:

```yaml
var_files:
  - .matedata/vars.yaml
  - .matedata/secrets.yaml   # resolves .matedata/secrets.yaml#enc too
```

Paths are relative to the source directory, or absolute, or start with `~/`. A
missing file is skipped without error, and so is a file that is not `.yaml`,
`.yml` or `.toml`. If the plain path does not exist, statemate looks for the same
path with an `#enc` suffix and decrypts it, so the config need not change
when you encrypt a var file.

### `env`

Sets environment variables for the scripts, hooks, package managers and other commands
that mate runs, and for `env` and `.Env` in [templates](templates.md). Use it for what your
shell files would set, but that a new machine does not have yet:

```yaml
env:
  CARGO_HOME: ~/.local/share/cargo

profiles:
  devbox:
    env:
      NPM_CONFIG_PREFIX: ~/.local/share/npm
      PATH: ~/.local/bin:~/.local/share/npm/bin:$PATH
```

The top-level `env` applies first, then that of each profile in the
[inheritance chain](#inheritance), the later one winning. A value set here also wins over
the one in your shell.

`~` expands at the start of a value and after each `:`. `$VAR` and `${VAR}` expand to
the value in the environment you started mate in, so one entry cannot use another. An
unset variable expands to nothing. `$$` is a literal `$`. Any other `${...}`, such as
`${VAR:-default}`, is an error. Values are not templates.

These names are an error, because mate reads them itself before it knows the profile:

- `STATEMATE_*`. To say where `mate.yaml` is, set `source_dir` in the
  [local config](#local-config)
- `HOME`, `XDG_CONFIG_HOME`, `XDG_DATA_HOME` and `XDG_STATE_HOME`, which lead to mate's
  local config, state database and secrets cache

What does not see these variables:

- A profile's [`detection.command`](#detection), and decrypting an `#enc`
  [`include`](#include), which happen before the profile is known
- Commands run with `sudo`, which normally resets the environment. That includes
  pacman, apt and dnf installs
- Your shell: they last for the mate run only

Versions of mate without `env` ignore it without a warning.

### `init`

What [`mate init`](new-machine.md) sets up on a new machine, before the first
apply. Nothing else reads it:

```yaml
init:
  packages:
    - bitwarden-cli
  files:
    - target: ~/.config/statemate/key.txt
      content: '{{ bitwarden "statemate" "field" "age-key" }}'
    - target: ~/.ssh/id_github
      content: '{{ bitwarden "github-ssh-key" "ssh" "private" }}'
      profile: personal
```

`packages` takes the same list as the top-level [`packages`](packages.md), for
what the files and the [`#init` scripts](scripts.md#init) need. Managers this
machine does not have are skipped with a note.

`files` lists credentials to write:

| Key | Description |
|-----|-------------|
| `target` | Where to write it. Starts with `~/`, is absolute, or is relative to `$HOME`. May be a template |
| `content` | Template for the content. Text gets a final newline if it has none |
| `perm` | Octal mode, `600` by default |
| `profile` | Only write it under this profile, or one that extends it |

The templates see what [every template](templates.md) does, but the [secret](secrets.md)
functions read the vault directly instead of the secrets cache, which is encrypted with
the age key that may be the very file being written. If nobody is logged in to
Bitwarden, `mate init` runs `bw login` first. `#enc` var_files and includes are
skipped with a note while there is no age key to decrypt them.

Missing parent directories are created with mode `700`. A file that already
exists is only overwritten when you say so. These files are not managed: no other
command lists, changes or removes them.

`init` is only valid at the root of `mate.yaml`, or in a file its `include` names.
In a profile or a source's `.mate.yaml` it is ignored, and `mate check` warns.

### `include`

Splits **packages, variables and `init`** across files:

```yaml
include:
  - packages.yaml
  - .matedata/secrets.yaml#enc
```

```yaml
# packages.yaml
packages:
  - fd
  - ripgrep
variables:
  email: "me@example.com"
```

Only `packages`, `variables` and `init` are read from an included file; other keys
are ignored. Package lists and `init` files are appended (duplicate packages
dropped) and variables merged, so an include adds to what `mate.yaml` already
declares. Where both define the same
variable, the include wins. A missing include file is skipped.

An included file may be `#enc`, and as with `var_files` the suffix is found
automatically if the plain path does not exist. This is the usual way to keep a
list of secret-bearing variables in the repository.

Profiles accept their own `include`, merged into that profile only, without `init`:

```yaml
profiles:
  work:
    include: [work-packages.yaml]
```

Every profile's includes are read when the config loads, including inactive
profiles. An `#enc` include therefore needs a working age or gpg key on every
machine, not only on those that use that profile.

### `ignore`

gitignore-style patterns for paths statemate should not treat as managed files:

```yaml
ignore:
  - "*.md"
  - "!**/.claude/**/*.md"     # but keep these
  - .DS_Store
```

Applies to all sources. For patterns that concern one source only, use `ignore` in
that source's `.mate.yaml`, where patterns match the path inside the source.

How patterns differ from git's:

- `!` re-includes a file, with the last matching pattern winning. It cannot
  re-include anything inside an ignored *directory*, because statemate does not
  descend into one.
- `?` is a literal character, not a wildcard.
- A pattern with a `/` in the middle is not anchored: `etc/foo` also matches
  `x/etc/foo`.
- Top-level patterns match `<source>/<path>`, so a leading `/` anchors at the
  source name: `/zsh/notes.txt`.

`.git`, `.matescripts`, and `.mate.yaml` (`.yml`, `.toml`) are never deployed,
so they need no pattern. `.mateignore` files are no longer supported.

## Profiles

A profile bundles the sources, variables, and packages for a kind of machine.

```yaml
profiles:
  base:
    sources: [common, shell]
    variables:
      email: "me@example.com"

  work:
    extends: base
    detection:
      hostname: ["work-laptop", "work-*"]
    variables:
      email: "me@company.com"
    packages:
      - awscli
      - slack

  arch:
    extends: base
    detection:
      mode: and
      os: linux
      command: "test -f /etc/arch-release"
    packages:
      - keyd
```

### Detection

The first matching profile wins. Profiles are sorted by how deep they sit in an
`extends` chain, deepest first, and alphabetically within the same depth. With
several parents, the longest path up counts. So
every profile that extends something is tried before every profile that does
not, which makes OS-level profiles natural fallbacks.

| Field | Matches |
|-------|---------|
| `hostname` | The hostname. A pattern containing `*` is a glob; anything else must match exactly. A list matches any entry |
| `user` | `$USER` (or `$USERNAME`), with the same rules as `hostname` |
| `os` | `linux`, `darwin`, … (Go's `GOOS`). A single value |
| `arch` | `amd64`, `arm64`, … (Go's `GOARCH`). A single value |
| `command` | A shell command, run with `sh -c`; matches when it exits 0 |
| `mode` | `or` (default, where any field matches) or `and` (all must match) |

A profile with no `detection` block, or an empty one, is never auto-detected;
select it with `--profile` or `profile:` in the config. This is the normal shape
for a `base` profile that exists only to be extended.

When no profile matches, only the top-level `sources` and `variables` apply, and
[`#profile:`](attributes.md#profilename) files are **not** filtered at all. Make
sure every machine matches some profile.

### Inheritance

`extends` names one parent, or a list of them, and chains may be several levels
deep:

```yaml
profiles:
  workstation:
    sources: [kitty, ssh]
  linux:
    detection:
      os: linux
  personal:
    extends: [workstation, linux]
    detection:
      command: "test -f /etc/arch-release"
    sources: [arch]
```

Parents apply from left to right, each after its own ancestors, and the profile
itself comes last. A profile reached through two parents counts once. Along the
chain:

- **sources** are added: top-level `sources`, then each ancestor's, then the
  profile's own, without duplicates
- **variables** are merged, the later one winning: a child over its parents, and
  a parent over those listed before it
- **env** is merged the same way
- **packages** are added, like sources
- **detection** is not inherited

Inheritance is respected everywhere profiles are used: file filtering by
[`#profile:`](attributes.md#profilename), script and hook filtering, and source
resolution. When two parents each bring a `#profile:` variant of the same target,
that is a [conflict](concepts.md#sources-and-targets).

### Selecting a profile

In precedence order:

1. `--profile` / `-p` on the command line
2. `profile:` in the local config or `mate.yaml`
3. `$STATEMATE_PROFILE`
4. Automatic detection

`mate profile` shows which profile is active, every profile it extends, how it was
chosen, and which sources it resolves to.

Forcing a profile that is not defined is not an error. It selects no profile's
sources or variables, and only files tagged with that exact name pass the
`#profile:` filter.

## Local config

`~/.config/statemate/config.yaml` (or `$XDG_CONFIG_HOME/statemate/config.yaml`) holds
machine-specific settings that should not be committed:

```yaml
source_dir: "~/dotfiles"
profile: work
editor: nvim
```

`source_dir` is what lets `mate` run from any directory. Without it, statemate
looks for `mate.yaml` in the current directory.

Only a subset of keys is honoured here: `sources`, `default_source`,
`target_base`, `profile`, `editor`, `age`, `gpg`, `encrypt_with`, `keepassxc`,
`variables`, `var_files`, `packages`, `profiles`, `diff_tool`, `hooks`, `log_file` and
`log_level`. Others, including `include`, `ignore`, `aur_helper`,
`secrets_cache` and the top-level `env`, are ignored.

Each key **replaces** the repository's value; nothing is merged. A local
`variables:` with one entry drops all of the repository's top-level variables,
and a local `profiles:` replaces every profile. The exception is `hooks`, which
are merged by name: a local hook replaces a repository hook of the same name, and
the rest are kept. See [Hooks](hooks.md).

A local config that fails to parse is ignored without a warning. Run
`mate doctor` if local settings seem to have no effect.

## Source directory config

A `.mate.yaml` inside a source directory configures that source alone:

```yaml
# arch/.mate.yaml
profile: arch
owner: root
group: root
perm: "644"

targets:
  etc: /etc

ignore:
  - "*.md"

packages:
  - keyd: pacman

generate:
  - target: .config/app/generated.conf
    mode: "600"
    content: |
      key = {{ .Vars.api_key }}
```

| Key | Description |
|-----|-------------|
| `profile` | Default [`#profile:`](attributes.md#profilename) for every file in the source that has none of its own |
| `target_base` | Deploy this source relative to a different root. Disables `targets` |
| `targets` | Map a directory or file inside the source to a path, or a list of paths |
| `ignore` | Patterns as for [`ignore`](#ignore), matched against the path inside this source |
| `owner` | Default owner for files and directories in the source |
| `group` | Default group for files and directories |
| `perm` | Default mode for files, octal string such as `644`; anything else is an error. Directories are not affected |
| `packages` | Packages this source needs |
| `include` | Files to read `packages` and `variables` from — see below |
| `generate` | Files created from inline content — see below |
| `hooks` | Hooks matching only this source's files — see [Hooks](hooks.md) |

Attributes in file and directory names take precedence over `owner`, `group`
and `perm`.

`profile` here only tags files. The source's `packages`, `generate` entries and
hooks are not filtered by it; to keep a whole source off a machine, list it under
that machine's profile `sources` instead.

`.mate.yaml` is itself rendered as a [template](templates.md) before it is parsed,
so `{{ .Vars.workspace }}` works inside it, and so do loops:

```yaml
# ssh/.mate.yaml: one private key file per name in the sshKeys variable
generate:
  {{- range $key := (var "sshKeys") }}
  - target: ".ssh/keys.d/id_{{ $key }}"
    mode: "0600"
    content: |
{{ indent 6 (bitwarden $key "ssh" "private") }}
  {{- end }}
```

A `.mate.yaml` that fails to parse or render is an error that names the file,
rather than being skipped.

### Source `include`

Works like the top-level [`include`](#include), with paths relative to the
source directory:

```yaml
# infra/.mate.yaml
include:
  - home-ops/vars.yaml
```

Included packages count as this source's packages. Included variables apply to
every template while the source is active, this `.mate.yaml` included, and win
over profile variables of the same name. While statemate reads the `include` list,
variables from the include are still unset and the [secret](secrets.md) functions return an
empty string, so a template that loops over an included variable must tolerate it being
empty. `#enc` is not supported here. An included file inside the source is
deployed like any other file unless it is listed under `ignore`.

### `targets`

Maps a directory or file of the source onto another path, which is how system
files are managed. A key is a path inside the source, written without
attributes: `etc` maps the whole `etc/` subtree, `etc/keyd` only the `keyd/`
directory beneath it, and a key naming a file, such as
`etc/keyd/default.conf`, deploys that one file to the value, so it can rename
or move it. Values may start with `~` and may use template variables. A relative value is taken relative
to the global `target_base`, normally your home directory. See
[Managing System Files](system-files.md).

```yaml
targets:
  etc: /etc
```

```
arch_root/
  .mate.yaml
  etc/
    issue                    →  /etc/issue
    keyd/default.conf        →  /etc/keyd/default.conf
```

A value can also be a list, which deploys the subdirectory to every path in it.
Each copy is tracked separately, so `mate status` reports drift in each one:

```yaml
targets:
  .claude.shared:
    - .claude.personal       # ~/.claude.personal
    - .claude.work           # ~/.claude.work
```

**Separate records still share one source.** With [`#import`](attributes.md#import),
an edit to one target can change the source and reach the other targets in
this run or a later one. If two copies diverge, a second import can become
an unresolved conflict during deployment. `--force` can overwrite that edit.
Give independently edited settings separate source files.

When several keys match a file, the one with the most path components wins, and
the file deploys only to its values: with `etc: /etc` and
`etc/keyd: /opt/keyd`, `etc/keyd/default.conf` lands in `/opt/keyd` and not
in `/etc/keyd`. To deploy it to both, list both paths under the longer key.

```yaml
targets:
  etc: /etc
  etc/keyd/default.conf: /etc/keyd/main.conf   # one file, renamed
  skills/foo:                                  # one subtree, two places
    - .claude/skills/foo
    - .agents/skills/foo
```

`mate add` of a file under a mapped path puts it under the matching key in the
source. `mate rename` refuses a file that a key names exactly: rename the key and
the file by hand.

Files outside the mapped directories still deploy to the source's normal target
base. `targets` is ignored if the same `.mate.yaml` sets `target_base`.

Directories outside your writable tree are created with sudo as needed.

### `generate`

Creates a file from content in the config rather than from a file in the
repository:

```yaml
generate:
  - target: .config/app/config.toml
    mode: "600"
    profile: work
    content: |
      token = "{{ bitwarden "app" "field" "token" }}"
```

| Field | Description |
|-------|-------------|
| `target` | Path to write, relative to the source's target base, absolute, or starting with `~` |
| `mode` | File mode, octal string such as `600`; anything else is an error. Default `0644` |
| `profile` | Only generate under this profile (or one extending it) |
| `content` | The file content |

`content` is rendered as part of the whole `.mate.yaml`, before YAML parsing, so
multi-line values must be indented to stay inside the block scalar. That is what
`indent 6` does in the example above. `targets` and `ignore` do not apply to
generated files.

Useful for short files that would otherwise need their own source file, and for
content assembled from variables or secrets.

## Environment variables

| Variable | Effect |
|----------|--------|
| `STATEMATE_DIR` | Where to find `mate.yaml`. Overrides `source_dir` and the current directory, but not `--config` |
| `STATEMATE_PROFILE` | Selects a profile, below config but above detection |
| `STATEMATE_KEY_FILE` | Path to the age private key. Overrides `age.identity` and `age.identity_command` in either config |
| `STATEMATE_LOG_FILE` | Log file. Overrides `log_file` in either config, but not `--log-file` |
| `STATEMATE_LOG_LEVEL` | Log level. Overrides `log_level` in either config, but not `--log-level` |
| `XDG_CONFIG_HOME` | Where the local config lives. Default `~/.config` |
| `XDG_DATA_HOME` | Where `state.db` lives. Default `~/.local/share` |
| `XDG_STATE_HOME` | Where the secrets cache lives. Default `~/.local/state` |
| `VISUAL`, `EDITOR` | Editor for `mate edit`, if `editor:` is unset |
| `USER`, `USERNAME` | The user for profile detection and `.Username` |
| `NO_COLOR` | Set to any value to turn off colored output, like `--no-color`. Color is also off when stdout is not a terminal |

`STATEMATE_DIR` is handy for working against a second repository without touching
your config:

```bash
STATEMATE_DIR=~/other-dotfiles mate status
```

Scripts also receive [their own environment variables](scripts.md#environment),
and hooks [theirs](hooks.md#environment). To set variables for everything mate runs,
use [`env`](#env).
