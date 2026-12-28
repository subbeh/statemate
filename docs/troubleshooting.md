# Troubleshooting

## Start with `mate doctor`

```bash
mate doctor
```

It loads and validates the configuration, checks that every source directory
exists, that your age identity and recipients work, which package managers are
available, that every active hook matches at least one file, and that every
`#enc` file really is encrypted. It exits 1 if anything is an error.

Other read-only commands that narrow a problem down:

| Command | Answers |
|---------|---------|
| `mate profile` | Which profile is active, why, and which sources it uses |
| `mate config source-dir` | Which repository `mate` is using |
| `mate managed <path>` | Which source a deployed file comes from, and whether it is active |
| `mate unmanaged [dir]` | Which files in a directory no source deploys |
| `mate eval <file>` | What a template renders to |
| `mate apply --dry-run -l` | Everything an apply would do, without doing it |
| `mate scripts list`, `mate hooks list` | Scripts and hooks, and why they would or would not run |

## Common errors

### `no config file found in . (tried: mate.yaml, mate.yml, mate.toml)`

`mate` was run outside the repository, and no repository is registered.
statemate does not search parent directories. Run `mate init` once inside the
repository to register it, or set `STATEMATE_DIR`. See
[Finding the config](configuration.md#finding-the-config).

### `no sources configured`

`mate add` needs at least one source listed under `sources:` in `mate.yaml`,
with a matching directory:

```bash
mkdir zsh
```

```yaml
sources: [zsh]
```

### `source directory does not exist: …/zsh`

A directory named in `sources:` (or in a profile's `sources:`) is missing.
Create it, or remove it from the list. An empty source needs a file in it for git
to keep it, so after a fresh clone a source that only ever held a `.gitkeep` may
be missing.

### `source "nope" not in configured sources`

`mate add --source` names a source that is not in the active list. Under a
profile, the active list is the top-level `sources` plus the profile's own. Use
`-p <profile>` to add to a source only another profile uses. A source that
`mate add` created for you shows this until you list it under `sources:`.

### `no files match "zsh"; did you mean --source zsh?`

The argument of `apply`, `status` and `diff` is a *path*. To narrow to a source,
use `--source zsh` (or `-s zsh`), which also covers its scripts and packages. A
path to its directory, such as `./zsh`, covers its files only.

### `no files match "app.conf" here; did you mean one of these?`

A path is absolute, under `~`, or relative to the current directory, and one that
is not there is also looked up in the source directory. It covers a file, or the
files under a directory, by where they are deployed or by their source. A name is
not searched for: copy the path you meant from the list.

### `conflicting targets detected`

```
Error: conflicting targets detected
  ~/.x defined in:
    - ~/dotfiles/zsh/.x
    - ~/dotfiles/other/.x
```

Two files deploy to the same place. Remove one, or tag them with different
[`#profile:`](attributes.md#profilename) attributes. If they already have
different profiles, check `mate profile`: with **no** active profile, nothing is
filtered, so every variant is deployed and they collide.

### `profile "work" extends unknown profile "base"`

`extends` names a profile that is not defined, often because it was renamed.
Profiles in the local config *replace* the repository's entirely, so a local
`profiles:` block can cause this too.

### `#import cannot be combined with #tmpl`

Importing would write the rendered output over the template. Drop one of the two
attributes; see [`#import`](attributes.md#import).

### `… is #enc but no age identity is configured`

The file can only be deployed after it is decrypted. Configure `age.identity` or
`age.identity_command`, and check with `mate doctor`. See
[Encryption](encryption.md).

### `… the age identity failed to load: …`

An identity is configured, but loading it failed: the key file is missing or
unreadable, or `identity_command` exited non-zero or printed something that is
not an age key. The reason follows the colon. `mate doctor` runs the same check.

### `… /.mate.yaml: parsing YAML: …`

A source's `.mate.yaml` is rendered as a template and then parsed. If it uses
template syntax, the problem may be in the rendered result, for example a
multi-line value that lost its indentation. `mate eval zsh/.mate.yaml` shows
the rendered text.

### `hook "h": match is required` (and other hook errors)

Hooks are validated before anything is written. The message names the hook and
the problem: a missing `match`, an empty `do`, a step with both or neither of
`run` and `script`, a `script:` that matches no script, or a `run:` template
that does not parse.

### `secrets not configured (run 'mate secrets update')` / `secret not cached`

A template refers to a [secret](secrets.md), and the cache does not have the value yet. The error
names the secret, as `bitwarden:<item>:<type>:<field>` or `command:<command>`, or
lists several. Run
`mate secrets update`. `mate apply` fetches missing secrets itself, but `mate
eval`, `status`, `diff` and `mate apply <path>` only read the cache.

### `the secrets cache cannot be read`

The cache is damaged, or encrypted to another age identity than the one
configured now. `mate secrets update` fetches every secret again and replaces it.

### `not logged in to Bitwarden. Run: bw login`

The Bitwarden CLI has no account configured. Run `bw login` once; statemate
handles unlocking after that.

### `conflicts left alone, since nobody answered them`

An unattended apply hit conflicts. It applied everything else and left the files
it names alone. Run `mate apply` interactively once, or pass `--force` to overwrite. Scripts, hooks and package installs are skipped with a
warning in the same situation.

## Surprises

### A file is listed as modified (`~`) but I changed nothing

- **A template's inputs changed.** A variable, var file, profile, or secret it
  uses changed, so its rendered output differs. `mate diff` shows how.
- **A template fails to render.** `status` reports it as modified rather than
  stopping; `mate eval <file>` shows the error.
- **The target was deleted.** A tracked file whose target is gone is redeployed.
- **The mode differs** and the file has a `#perm:` attribute, or its source is a
  symlink without `#link`.

### The same file conflicts on every apply

An application rewrites the file itself, such as an editor's plugin lock file or
`~/.claude/settings.json`. Mark it [`#import`](attributes.md#import) so the
target's changes flow back into the repository instead.

### `Warning: N file(s) skipped (permission denied, use --sudo to check)`

`status`, `diff` and `check` read targets as you, so root-only files cannot be
compared. Add `--sudo`.

### A script runs again although it is `#once`

Script runs are recorded by the script's full path, including attributes.
Renaming, moving, or changing an attribute of a script makes it a new one.

### `mate status` against another repository lists everything as orphaned

There is one state database per user, shared by every repository. Files the
other repository deployed have no source in this one, so they look orphaned.
**Do not run `mate clean --all` there.**

### A setting in `~/.config/statemate/config.yaml` has no effect

The local config honours only some keys, and a file that fails to parse is
ignored silently. See [Local config](configuration.md#local-config) for the list,
and check the YAML.

## Logging

To see what recent runs changed, run `mate audit`. Every run that changes
something records its changes in the state database, whether or not a log file
is set; the newest 100 runs are kept:

```bash
mate audit        # the last 10 runs, newest first
mate audit -n 3
```

To watch what mate does as it runs, add `-v`: it prints a log record to stderr
for each change (`-v`) or for each decision too (`-vv`):

```bash
mate apply -vv
```

To keep a record, write a log file:

```bash
mate apply --log-file /tmp/mate.log --log-level debug
```

The file is appended to, so it keeps earlier runs. The levels are:

- `info` (the default): an audit log of what changed -- each target file
  written (`wrote`), moved or removed, each change to the source tree (`source`,
  with `action=add`, `edit`, `rename`, `encrypt`, `decrypt`, `rekey`, `import` or
  `delete`), each `forget`, each secrets update that changed a secret, each
  script and hook that ran, each package installed or uninstalled, and the
  error a run ended with. A
  `--dry-run` changes nothing, so it records nothing. Each run's records follow
  a `msg=run` line giving the version and arguments; a run that changed nothing
  leaves no line at all.
- `debug`: every run's `msg=run` line, and also every external command mate runs
  (brew, pacman, apt-get, dnf, sudo, bw, scripts, hooks, `cmd` templates) with its exit code
  and duration, the config and profile mate resolved, the status of every file
  (`new`, `modified`, `unchanged`, `conflict`, ...), the answer to each
  conflict, whether each script was due, and each hook that was triggered

`-v` and the log file are independent: `-vv` does not raise the file's level,
and `--log-level debug` prints nothing to the terminal.

To keep a log on one machine, set it in the local config:

```yaml
# ~/.config/statemate/config.yaml
log_file: "~/.local/state/statemate/mate.log"
log_level: debug
```

`--log-file` and `--log-level` win over `STATEMATE_LOG_FILE` and
`STATEMATE_LOG_LEVEL`, which win over `log_file` and `log_level` in either
config. A relative path is relative to the current directory. The log records
commands' arguments, never their output or environment, and is created readable
only by you; a hook command that a template filled with a secret still shows
it.

## Reporting a bug

Include the output of `mate version` and `mate doctor`, a `--log-level debug`
log of the failing command, and the smallest
`mate.yaml` and source layout that reproduces it, at
<https://github.com/subbeh/statemate/issues>.
