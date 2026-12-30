# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- `mate rekey` replaces the key that `#enc` files are encrypted to. `mate rekey --generate` creates a post-quantum age key and adds it to the identity file, and `mate rekey <key>` switches to an existing age or gpg key. It changes the recipients in `mate.yaml`, and re-encrypts every `#enc` file and the secrets cache without writing them to disk unencrypted. It says what it will change and asks before it does, unless you pass `--yes`. When a file cannot be decrypted nothing changes, and an interrupted run is finished by running it again. `--dry-run` lists the files. See [Changing keys](docs/encryption.md#changing-keys)
- A profile can extend several others: `extends: [workstation, linux]`. Parents apply from left to right, so for variables the later one wins, and a profile reached through two parents counts once. `extends: base` works as before. See [Inheritance](docs/configuration.md#inheritance)
- `mate notify` sends one desktop notification when `mate status --short` goes from nothing to do to something to do, for machines without a status bar. It checks once and exits, so run it from a systemd user timer or a launchd agent. See [Notify when something changes](docs/tips.md#notify-when-something-changes)
- `env` in `mate.yaml`, at the top level or in a profile, sets environment variables for the scripts, hooks and package managers mate runs, and for `env` in templates: `PATH: ~/.local/bin:$PATH`. `~`, `$VAR` and `${VAR}` expand, and `$$` is a literal `$`. A new machine no longer needs its shell files in place before `npm install -g` finds the right prefix. A child profile wins over its parents, and the config over your shell. `STATEMATE_*`, `HOME`, `XDG_CONFIG_HOME`, `XDG_DATA_HOME` and `XDG_STATE_HOME` cannot be set this way. See [env](docs/configuration.md#env)

### Changed
- `mate status --short` no longer checks packages, which it never printed, so it runs no package manager and is faster to poll from a status bar. The "not checking packages" warnings no longer appear with it
- `mate profile` shows the profiles the active one extends on a line of their own, `Extends: base, macos`, where it printed `Profile: base > macos > work`

### Fixed
- `mate rename` refuses a new name with an unknown attribute or a `#perm:` mode that is not octal. It renamed the file anyway, and every later command that reads the sources failed until you renamed it back by hand

### Security
- A source file that is a symlink, without `#link`, is deployed with the mode of the file it points to. It was deployed with mode 0777, so every user on the machine could read and change it. For an `#enc` file that was the decrypted secret. Files with a `#perm:` attribute or a `perm` default were not affected. `mate status` now lists the files that were deployed this way as modified, and the next `mate apply` corrects their mode. If other users have access to the machine, check the content of those files and replace the secrets in them. From now on the mode of such a file is checked like one with `#perm:`, so a mode you changed by hand is reset. A script deployed this way was always executable; it now needs the execute bit on the file the link points to, or `#perm:755`
- `mate encrypt` and `mate decrypt` on such a symlink create the new source file with the mode of the file it points to. It got mode 0777 less your umask, usually 0755, which left the decrypted file readable for every user. Files they created earlier keep their mode: correct those with `chmod`

## [0.10.0] - 2026-12-25

### Added
- `apt` is a package manager, for Debian and Ubuntu. Without brew, a bare name such as `- ripgrep` is now installed there with `apt-get`, where it was ignored. `- fd: [brew, apt: fd-find]` gives a package its name in apt. `mate packages apply --prune` never removes an apt package
- `dnf` is a package manager, for Fedora and RHEL. Without brew, a bare name such as `- ripgrep` is now installed there with `dnf`, where it was ignored. `- fd: [brew, dnf: fd-find]` gives a package its name in dnf. `mate packages apply --prune` never removes a dnf package
- `#enc` files and the secrets cache can be encrypted with gpg, for example with a key on a YubiKey: list the key's full fingerprint under `gpg.recipients`. No age key is needed. mate runs `gpg`, so gpg-agent asks for the passphrase or PIN. A repository can hold both age and gpg files, and with recipients for both, `encrypt_with: age` or `gpg` picks the one that encrypts
- `secret` is a template function that reads a secret from any password manager with a CLI: `{{ secret "pass show github/token" }}`. It works like `bitwarden`: `mate secrets update` and `mate apply` run the command and keep its output in the encrypted cache, everything else reads the cache, and `mate init` runs it directly. A command that fails or prints nothing is an error, and keeps the value it had. It can be used next to `bitwarden`
- `onepassword` and `keepassxc` are template functions for secrets from 1Password and KeePassXC: `{{ onepassword "op://Private/github/token" }}` and `{{ keepassxc "Work/github" "Password" }}`. They work like `bitwarden` and can be used next to it and `secret`. However many references there are, mate asks for the KeePassXC password once per run, and signs in to 1Password at most once, or not at all with the desktop app. KeePassXC needs the database in the config, as `keepassxc.database`, and `keepassxc.key_file` if it has a key file. When one password manager fails, as after a wrong password, the secrets of the others are still saved
- `--json` prints JSON instead of text for `mate status`, `mate managed`, `mate packages list`, `mate scripts list` and `mate profile`, with absolute paths and the warnings included. Every other command rejects it. See [Read `mate` from a script](docs/tips.md#read-mate-from-a-script)

### Changed
- The question `mate apply` asks before it applies spells out its choices: `Apply these changes? [Y]es / [n]o / [d]iff / [s]elect:`, where it asked `[Y/n/d/s]`. The keys work as before

### Fixed
- Post-quantum age keys, which `age-keygen` 1.4 creates by default, work in `age.recipients`, as an inline `identity` and from `identity_command`. They were rejected. Mixing them with classic keys in `recipients` is an error that says so
- The secrets cache can be written when the `identity` file holds both a classic and a post-quantum key
- `identity_command` may print a whole `age-keygen` file, comments included, or several keys. Only a single bare key worked

## [0.9.0] - 2026-12-25

### Added
- `cargo` is a package manager: `- workmux: cargo` installs a Rust CLI tool with `cargo install`. `mate packages apply --prune` now also offers to remove the cargo tools you have not declared, and with `-y` removes them without asking

### Changed
- **Breaking:** the path given to `mate apply`, `mate status` and `mate diff` is an ordinary path, as for `mate edit`: absolute, under `~`, or relative to the current directory, and otherwise relative to the source directory. A bare name such as `app.conf`, or part of a path such as `app/app.conf`, no longer matches files elsewhere; the error lists the paths you may have meant. Scripts that pass a name need the path instead
- **Breaking:** package installs no longer take a piped answer, as from `yes |`. Without a terminal, pass `-y` to `mate packages apply` or `--yes` to `mate init`. `mate apply` skips them with a warning, unless you pass `--force`, which also overwrites conflicts
- When secret references are wrong, such as a field that is not in the vault, `mate apply` and `mate secrets update` cache the secrets they did find, name every wrong reference and fail. They saved nothing and named only the first. `mate secrets update` no longer asks whether to continue with the cached secrets
- `mate status`, `mate diff` and `mate apply <path>` list every secret that is missing from the cache, not only the first. `mate apply <path>` also stops, before it writes anything, for one that only a hook needs. The hook used to fail after the files were written
- `mate secrets list` and `mate secrets status` say why the secrets cache cannot be read. They listed every secret as not fetched. `mate apply` and `mate secrets update` warn when they replace such a cache
- The `mate secrets` commands warn about a template they skip because it does not parse
- `mate apply`, `mate init` and `mate packages apply` ask about package installs with the prompt of scripts and hooks: `[Y]es / [n]o / [a]ll / [q]uit`. Enter installs, where it used to skip, and `[a]ll` given to a script covers the packages after it
- When one package manager fails to install, the others still do, and the error names the one that failed. `mate apply` then stops before hooks and `#after` scripts, as before
- `mate packages apply --prune` asks about removals separately, after the installs, and only `y` removes. One answer used to cover both. Nothing is removed when an install failed
- `[n]o` at a hook prompt means the same as for a script: the next `mate apply` asks again. The new `[s]kip` settles the hook without running it, as `[n]o` did
- Without a terminal, one warning at the end of `mate apply` lists the skipped scripts, hooks and package installs. There were up to four, the first before any file was written
- `mate apply <path>` and `mate apply --source` remember the `#onchange` scripts they leave out, such as one in the repository root. `mate status` lists them as pending, and the next full `mate apply` offers them. They were never run for those changes
- `mate add`, `mate cat`, `mate packages`, `mate scripts` and `mate secrets` stop at a mistake in the configuration and name it, as `mate status` does, such as a profile that extends one that does not exist or a missing source directory. They ignored it
- `identity_command` runs at most once per command, and only when there is something to decrypt. Most commands ran it twice, even with nothing to decrypt, and `mate apply` with a `#before` script three times
- Shell completion never runs `identity_command`, so Tab does not open a password prompt. Encrypted files, which it cannot compare without the key, are always offered
- `mate apply` needs the age identity only when the run has something to decrypt, so a machine without the key can apply the sources that do not need it
- An invalid key in `age.recipients` stops commands that encrypt nothing too, such as `mate status`
- A path to a source's own directory covers its files, also as an absolute path. `mate apply` then says that `--source` would run the source's scripts and packages too
- `mate status` with a path or `--source` lists the orphans that `mate apply --clean` removes for it. With `--source` it listed none
- `mate clean` takes a directory for the orphans under it, asking for each
- An empty path, as from an unset variable in a script, is an error. `mate apply ""` applied everything
- `mate apply` reads the sources again after `#before` scripts. A source file that a script adds is applied in the same run, and `generate:` files and hooks get the variables a script changed. Changes that were not in the list you confirmed are listed and asked about once: `n` leaves them for the next apply and goes on with the rest. A template that such a variable changed used to be written without being listed
- `mate apply` asks about every conflict right after you confirm the changes, before any script runs or file is written, so `[a]bort` leaves everything as it was. It asked while writing, with earlier files already in place
- Without a terminal to ask on, `mate apply` leaves conflicts alone, applies the rest and fails at the end, naming them. It stopped at the first one, with some files written
- `mate apply --dry-run` lists conflicts with `!` and counts them, instead of asking what to do with each
- sudo is used only for the steps you are denied, instead of wherever file modes suggested you would be. `#owner:root` now works on a file in your home directory, where the apply failed with `operation not permitted`, and a `#link` can be deployed to a directory only root can write to

### Fixed
- A secret that only a hook in `mate.yaml` uses is found and fetched. The hook always failed, and `mate secrets update` answered that no secrets were referenced
- `mate apply --source` on a new machine fetches the secrets that other sources use in their `.mate.yaml`. It failed, since every run reads those files
- Ctrl-C at the package prompt of `mate apply` stops the apply, and the hooks stay pending. It went on with the hooks and `#after` scripts
- `mate packages apply` without a terminal lists what it left undone and points to `-y`. It stopped at the first package manager with only `EOF`
- `mate packages apply --prune` no longer removes a declared package that moved between the AUR and the official repositories. One declared for `aur` was also reported as missing for good once it was in the repositories
- A package manager that fails to say what is installed is skipped with a warning that names it, and the others go on. `mate apply` and `mate status` skipped the packages of every manager, with only `exit status 2` for a reason. `mate packages apply` installs the rest and then fails
- When `brew list` fails, brew is skipped the same way. All of its packages were reported as missing, and `--prune` could remove one declared by an alias
- `mate packages list --all` and `mate packages apply --prune` work with an AUR helper installed and no AUR packages. They failed with `exit status 1`
- An `#onchange` script that was due but did not run is offered again on the next `mate apply`: after `[n]o`, with `--no-scripts`, without a terminal, or when an earlier script or package install failed. It was forgotten, since its changes were already in place
- `mate delete`, `mate clean` and `mate rename` keep a hook that failed or was skipped pending, so the next `mate apply` offers it. It was forgotten
- `mate delete`, `mate clean` and `mate rename` stop at a broken hook before they change anything. The files were already gone when they reported it
- `mate apply --dry-run --no-scripts` no longer prints headings for hooks and scripts it does not run
- `mate apply` runs the command of a `{{ cmd "…" }}` in `variables` once before it asks to apply, not twice
- When the age identity fails to load, an `#enc` include says why. It claimed that no age identity was configured
- `mate delete` and `mate rename` of a file for another profile leave a target alone that mate never deployed. A file you wrote there by hand was deleted or renamed
- `mate apply`, `mate status` and `mate diff` accept `./file`, `../file` and a directory with a trailing slash, as shell completion writes it. They answered `no files match`
- `mate clean` accepts a path relative to the current directory. It answered `not an orphan`
- `mate add` works when a `var_files` file is `#enc`. It failed, claiming that no age identity was configured
- `mate diff` always says how many files it could not read. It only did when there was nothing else to show, and counted files outside the given path or `--source`
- `mate apply --clean` no longer removes the target of a file that a `#before` script put back in the source
- When writing a file fails, `mate apply` no longer forgets the hooks of the files it had already written: they stay pending for the next apply. It also still prints the summary and names the files it left alone, as it now does when a package install or script fails
- The conflict prompt no longer offers `[i]mport` for a `generate:` entry, where it always failed
- `mate delete` and `mate rename` change the source last. When a target could not be changed, for example because sudo was refused, the source was already deleted or renamed; now it is untouched and the command can be run again
- `mate delete` and `mate rename` change every target of a file that a `targets` key deploys to several places. Only the first one was deleted or renamed
- `mate delete` and `mate rename` use sudo for a target you cannot change yourself
- `mate delete` and `mate rename` of another profile's variant of a file, such as `settings.json#profile:work`, no longer delete or rename the target your own profile deployed
- `mate rename` keeps a target you edited by hand marked as a conflict. The next `mate apply` overwrote the edit without asking
- `mate rename` works when the target is missing, and a rename that only changes the attributes of a file named by a `targets` key no longer moves its target
- One file you cannot read no longer stops `mate status`, `mate diff` and `mate apply` with only `exit status 1`. Status counts it as skipped; an apply that is refused sudo leaves it alone and fails at the end, naming it
- `mate apply --force` works for a file in a directory you cannot read when sudo asks for the password every time. The file was written, but the apply then failed reading it back
- Orphaned `#link` targets that point nowhere are listed by `mate status` and removed by `mate clean`
- `mate apply` no longer overwrites a target it cannot read without saying so. It asks for sudo before listing the changes, so such a target is listed and confirmed like any other. If sudo is refused, the target is left alone and the apply fails, naming it; `--force` still overwrites it
- Writing a file with sudo no longer changes the mode of the directory it goes in: deploying to `/root` turned a `0700` `/root` into `0755`. Directories with only an `#owner` or `#group` attribute keep their mode too
- An invalid `mode:` under `generate:`, or an invalid `perm:` in a `.mate.yaml`, is now an error. It was ignored, so a file with `mode: 0o600` was written as `0644`. If you used such a mode, write it as `600`: the next `mate apply` corrects files already deployed
- `mate packages apply --prune` and `mate packages list --all` no longer treat a declared package as an extra when it is installed under another name, such as `kubectl` for `kubernetes-cli` or `man` for `man-db`. With `--yes`, `--prune` removed it
- `#after#tmpl` scripts, and template scripts run by a hook, see the values a `#before` script wrote to a `var_files` file in the same `mate apply`. They rendered with the values from before it ran, while templated files already got the new ones
- `mate packages list`, `mate status` and the install prompts always list package managers in the same order: brew, pacman, aur, uv, npm. The order changed from run to run

## [0.8.0] - 2026-12-18

### Added
- `targets` keys in a source's `.mate.yaml` can name a nested directory or a single file: `skills/foo: .claude/skills/foo` maps one subtree, and `etc/keyd/default.conf: /etc/keyd/main.conf` deploys one file under another name. When several keys match, the longest wins and the file deploys only to its values. `mate add` of a file under a mapped path now puts it under its key, also for a key whose value is in your home directory, such as `.claude.shared: .claude.personal`, which used to land at `.claude.personal` in the source. `mate rename` refuses a file a key names exactly
- `mate init <repo>` sets up a new machine in one command: it clones the repository (`alice` is `github.com/alice/dotfiles`; any git URL or path works), registers it, offers to pin a profile when none is detected, and offers to run `mate apply`. `--ssh`, or an SSH URL, clones over HTTPS while there is no key yet and switches `origin` to SSH once it can be reached. `--dir`, `--branch` and `--apply` adjust it. `--yes` answers every prompt, including those of the apply, except for conflicts, and keeps existing credential files unless `--force` is given too
- `init:` in `mate.yaml` lists the packages `mate init` installs and the credential files it writes, such as the age key, before the first apply. Their templates read Bitwarden directly, logging in when needed, since the secrets cache needs the age key. `mate check` validates the section, and warns about one in a profile or a `.mate.yaml`, where it is ignored
- `#init` script frequency: the script runs on every `mate init`, `#before` the credential files are written or `#after` the remote is switched, and never during `mate apply`
- `mate apply` confirmation offers `[s]elect`: a checklist of the listed changes, all checked, where space toggles one and Enter applies the checked ones. Unchecked changes are skipped for this run, as are the `#onchange` scripts and hooks that match only them, and are offered again on the next apply
- `npm` package manager for Node CLI tools: `- claude-code: [npm: "@anthropic-ai/claude-code"]` in `packages:` installs it with `npm install -g`, and `mate packages list` shows its version and, with `-v`, its description. `--prune` lists undeclared global npm packages but never npm or corepack. A bare name never goes to npm
- `mate audit` lists what recent runs changed, newest first: files written, moved or removed, source edits, forgets, scripts, hooks, packages and the error a run ended with. Every run that changes something is recorded in the state database, with no log file needed; the newest 100 runs are kept. `-n` sets how many runs to list (default 10)
- `uv` package manager for Python CLI tools: `- ruff: uv` in `packages:` installs ruff with `uv tool install`, and `mate packages list` and `--prune` see what `uv tool list` reports. A bare name never goes to uv
- `mate apply` confirmation offers `[d]iff`: it shows the diff of the listed files through `$PAGER` (`less` by default), using `diff_tool` when set, then asks again. Enter still applies
- `mate apply --clean` also removes orphaned files: they are listed with a `-` marker under the apply's confirmation and removed after the files are written, running the hooks that match them. With a path or `--source`, only orphans inside that scope are removed
- Script tags: a `# Tags: update brew` comment near the top of a script tags it, and `mate scripts run --tags update` runs every script with that tag for the active profile, `before` scripts first, in order. `mate scripts list --tags update` lists only those scripts, and shows a `TAGS` column once a script has tags. Both take several tags (`--tags update,brew`) and match any of them

- A leading `_` is stripped from a source's name, so a source can hide from tools that load files from whichever directory holds them: `_mise.toml` deploys as `mise.toml`, so mise no longer loads it inside the repository. Directories work too. `mate add` writes a target that starts with `_` as `__name`

### Changed
- `mate init` in a directory that already has a config goes on to the `init:` steps and offers to apply, instead of only registering it. It now asks before registering, so without a terminal it needs `--yes` unless the directory is already registered
- **Breaking:** `mate secrets fetch` is now `mate secrets update`, with no `fetch` alias: it still re-reads every reference and rewrites the cache. Update scripts that call it; errors and `mate status` now say `mate secrets update`
- The log file records a secrets fetch that changed no secret at `debug`, not `info`, so an `info` log and `mate audit` list only fetches that changed something
- **Breaking:** a source whose name starts with `_` now deploys without it, so `_mate` deploys as `mate` and `__script` as `_script`. To keep a target's name, add one `_` to its source: rename `_mate` to `__mate` and `__script` to `___script`. Find them with `find <source_dir> -name '_*'`
- `mate apply`'s conflict prompt says why `[i]mport` is missing for a `#tmpl` or `#link` source, and where to make the change instead: `mate edit <target>` for a template, the source link for a `#link`

### Fixed
- `mate init` in an existing repository no longer replaces a different registered directory without asking
- The Homebrew cask no longer triggers Homebrew's `postflight` deprecation warning on every `brew` command: it clears the macOS quarantine flag with `postflight_steps`, applied from the next release
- `mate managed .` and `mate managed <directory>` list the managed files under that directory (target or source) instead of an empty table, and a name like `mate managed profile.d` matches any directory of that name in the target or source path
- `mate packages list --descriptions` shows descriptions for installed `uv` tools, read from each tool's package metadata
- `mate clean`, `mate apply` and other commands wait for the state database when another `mate` holds it, instead of failing with `database is locked (SQLITE_BUSY)`
- `mate scripts list` shows when a script last ran in local time; it showed UTC
- `mate apply` no longer reports a conflict, and `mate status` no longer lists one, for a file whose target already holds what the source would deploy (for `#tmpl` and `#enc`, the rendered content): it records the file as applied instead

## [0.7.0] - 2026-10-25

### Added
- `mate add -s <name>` offers to create the source when its directory does not exist yet, then adds the file to it. The config is not changed: mate warns that the new source must still be listed under `sources:` before it is deployed
- `mate unmanaged [dir]` lists the files under the current directory, or the given one, that no source deploys for any profile. Only files are listed, not directories, and paths are relative to the current directory so they can be passed to `mate add`
- Colored output: change markers (`+` `~` `!` `<`), `mate doctor`'s `[OK]`/`[WARN]`/`[ERROR]`, warnings, errors, script and hook progress, and section headers. Color is off when stdout is not a terminal, `NO_COLOR` is set, or `--no-color` is passed
- `--log-file <path>` appends an audit log of what each run changed: target files written, moved or removed, source-tree changes (add, edit, rename, encrypt, decrypt, import, delete), forgotten files, secrets fetched, scripts and hooks run, packages installed or uninstalled, and the error a run ended with. A run that changed nothing, including any `--dry-run`, leaves no line. `--log-level debug` adds every external command mate runs with its exit code, the config and profile resolved, each file's status, conflict answers, and which scripts and hooks were due. Both can also be set with `STATEMATE_LOG_FILE`/`STATEMATE_LOG_LEVEL` or `log_file`/`log_level` in `mate.yaml` or the local config. Command output and environment are never logged
- `-v`/`--verbose` on every command prints the same log records to stderr as they happen: `-v` for what changed, `-vv` for the debug detail too. It does not need a log file and does not change the file's level. `mate -v` no longer prints the version; use `mate --version`
- `#noconfirm` script attribute and `confirm: false` hook field: the script or hook runs during `mate apply` without asking, even when there is no terminal. `mate scripts list`, `mate hooks list` and `mate status` mark them `noconfirm`. Adding `#noconfirm` to an existing script renames it, so a `#once` script runs again
- A `targets` mapping in a source's `.mate.yaml` can list several paths, deploying the subdirectory to each of them: `targets: {.claude.shared: [.claude.personal, .claude.work]}`
- An `#onchange` script can name what triggers it in a `# Onchange:` comment near its top: `self` runs it when the script itself has changed since its last run (or has never run), and target patterns such as `/etc/keyd/*.conf` run it when a matching file in its source has pending changes. With the comment, other changes in the source no longer trigger the script; without it, nothing changes. An empty comment, a pattern that does not parse, or the comment on a script that is not `#onchange` stops `mate apply` with an error naming the script

### Changed
- **Breaking:** `variable_commands` is removed. A variable's value may now be a template instead, so `variable_commands: {key: "gpg ..."}` becomes `variables: {key: '{{ cmd "gpg ..." }}'}`. Template values are rendered in `variables`, `include`, `var_files` and profile variables, including list items and nested keys, so a list such as `gpg_keys` can come from commands too. A leftover `variable_commands` key is ignored, leaving those variables undefined
- **Breaking:** `{{ cmd "..." }}` now fails rendering, showing the command's stderr, when the command exits non-zero. Before, it returned an empty string, so a broken command deployed a file with the value missing. Append `|| true` to the command to accept a failure
- **Breaking:** the local config is renamed from `~/.config/statemate/mate.yaml` to `~/.config/statemate/config.yaml` (`config.yml` works too). The old file is not read anymore: until you rename it with `mv ~/.config/statemate/mate.yaml ~/.config/statemate/config.yaml`, its `source_dir`, profile and other overrides are ignored and `mate` looks for `mate.yaml` in the current directory
- **Breaking:** the `#encrypted`, `#template` and `#symlink` attributes are renamed to `#enc`, `#tmpl` and `#link`, and the long forms are no longer recognised. Scripts use `#tmpl` too. Rename existing sources, for example `ssh/.ssh/config#encrypted` to `ssh/.ssh/config#enc`; mate stops with "#encrypted was renamed to #enc" until they are. `mate encrypt` and `mate add --encrypt`/`--template` write the short forms, and a `var_files` or `include` entry named without a suffix finds the `#enc` file. Recorded script runs follow the rename, so `#once` scripts do not run again
- **Breaking:** `-v` now means log output on every command, so the per-command verbose flags are renamed or removed: `mate apply -V`/`--verbose` is now `-l`/`--list`, `mate packages status -v`/`--verbose` is now `-d`/`--descriptions`, and `mate scripts run -v` and `mate hooks run -v` are removed; with `-v` they log each script and hook they run, and `-vv` shows each hook command
- An unrecognised attribute in a file, directory or script name is now an error that names the file, and so is a `#perm:` mode that is not octal. Before, it was dropped silently, so a typo such as `config#templte` deployed an unrendered `config`
- When the age identity fails to load (a missing key file, or an `identity_command` that fails), `mate status`, `diff`, `check` and `eval` now report why, naming the `#enc` file that needed it: `<file> is #enc, but the age identity failed to load: <reason>`. Before, status and check said no identity was configured, and diff and eval failed even when nothing had to be decrypted
- `mate apply`, `status`, `diff`, `check`, `scripts list` and shell completion run `age.identity_command` fewer times, so an identity that prompts (a password manager, a hardware key) asks less often
- **Breaking:** `mate rename`, `mate encrypt`, `mate decrypt`, `mate delete` and `mate edit` take their file as a path, the way `mate edit` already did: absolute, under `~`, or relative to the current directory, and a relative path that is not there is also looked up in the source directory. It names the file by its source, with or without the attributes (`nvim/.config/nvim/init.lua` finds `init.lua#tmpl`), or by its target. rename, encrypt and decrypt no longer search for a bare name or a path suffix: `mate encrypt secrets.yaml` must become `mate encrypt nvim/secrets.yaml`. That search took the first file that matched, so `mate rename config ...` could rename a different file than the one meant
- `mate delete` also accepts the source file, and finds files from every source, not only the current profile's. When a target has a variant per profile, the commands above act on the current profile's and otherwise stop, listing the variants
- `mate rename` and `mate encrypt` now build the full template context to render `.mate.yaml`, which loads the age identity: an `identity_command` runs once more than before
- `mate status`, `diff` and `check` stop with an error naming the file when a `#tmpl` file cannot be rendered, such as a template error or a secret that is not cached. Before, they compared the unrendered template with the target and reported a change that `mate apply` then failed on. `mate diff` no longer notes "(secrets not cached)" per file and carries on; it fails with the same message as the other commands
- `mate diff` labels each side with the target and the source instead of a temporary file, shows a file that is not deployed yet as a normal diff against `/dev/null`, and reports a binary file under its `===` header. A `diff_tool` gets temporary files named after the target, so it can tell the file type from the extension
- Answering `[d]iff` to a conflict during `mate apply` uses `diff_tool` when it is set

- `mate hooks list` drops the STEPS column, which only counted a hook's `do:` entries. `mate hooks run <name> --dry-run` shows the steps themselves
- **Breaking:** `mate packages status` is renamed to `mate packages list`, matching `mate scripts list` and `mate hooks list`. Its flags are unchanged
- `mate packages list` sorts each manager's packages by name, with `--all` extras after the declared ones. Before, they were grouped by the source that declared them, and `mate apply` and `mate packages apply` listed missing packages in that order too
- **Breaking:** `packages:` is a list with one package per item, replacing the `brew:`, `pacman:`, `aur:` and `common:` lists. A bare name (`- ripgrep`) goes to the system manager, brew or else pacman, as `common` did. A name followed by managers is installed with exactly those, each optionally under another name: `- gnu-sed: brew`, `- gh: [brew, pacman: github-cli]`, `- tpack: [brew, aur: tpack-bin]`. The old lists stop with an error that shows the new form, and so do an unknown manager, a manager listed twice, or `pacman` and `aur` on one item. In TOML it is an array, `packages = ["ripgrep", {gnu-sed = "brew"}]`, written before the file's first table
### Fixed
- `mate diff`, and `[d]iff` at the conflict prompt, work for targets only readable with sudo, such as a root-owned file under `/etc`. Before, they printed `Permission denied`
- `[d]iff` at the conflict prompt shows what apply would write for a file generated by `.mate.yaml`, and the link text for a `#link`. Before, it diffed the source directory, or what the link points at
- A relative `targets` path such as `.config` now deploys under the global target base (normally `~`). Before, it produced a relative target path
- `mate check` marks an `#import` change with `<`, as `mate status` does, instead of leaving the marker blank
- On macOS, targets that can only be read with sudo are compared again. mate ran GNU `stat` options that macOS's `stat` rejects, so `mate status`, `diff`, `check` and `apply` reported every such target as skipped, even with `--sudo`. A symlink in such a target's place is now also recognised as one, on Linux too
- `mate rename`, `mate encrypt`, `mate decrypt` and `mate edit` read a templated `.mate.yaml` rendered, as every other command does. Unrendered, a `.mate.yaml` with template syntax was skipped, so its `targets` and `target_base` were ignored and a file given by its target path was not found
- `mate scripts list` no longer shows a source's `#onchange` scripts as pending when its only change is a `#tmpl` file that is already up to date. It compared the unrendered template with the deployed file, so it disagreed with `mate status` and `mate apply`

## [0.6.0] - 2026-10-17

### Added
- `mate doctor` reports `#encrypted` files that are not actually encrypted, in every source and for every profile, so a plaintext secret is caught before it is committed
- `STATEMATE_KEY_FILE` sets the path to the age private key, overriding `age.identity` and `age.identity_command` in `mate.yaml` and the local config
- `mate add <directory>` recursively adds its files, including hidden files, preserving their paths and applying `--for-profile`, `--encrypt`, and `--template` to each file. Files already in the selected source are left unchanged; files managed by another active source stop the command before copying. File symlinks are copied by content, while directory symlinks, empty directories, and configured source directories are skipped
- A source's `.mate.yaml` accepts `include`, like `mate.yaml`. Included packages count as that source's packages, and included variables are available to every template while the source is active, including the `.mate.yaml` itself. Paths are relative to the source directory. Previously the key was silently ignored

### Changed
- The Homebrew package is now a cask instead of a formula. `brew install subbeh/tap/statemate` works as before. `brew update` migrates an existing formula install, but Homebrew 7 only installs a trusted cask, so if it reports that the migration target is not trusted, run `brew uninstall --formula statemate`, `brew trust --cask subbeh/tap/statemate` and `brew install --cask subbeh/tap/statemate`
- `mate apply` now lists the files it is about to change and asks for confirmation before doing anything. Pass `--noconfirm` to skip the prompt (`--force` and `--dry-run` skip it too). Without a terminal the apply stops, so unattended runs must pass `--noconfirm` or `--force`
- `mate clean`, `mate delete` and `mate packages apply` accept `--noconfirm` as well, as an alias for their `--force` / `--yes` flag, so the same flag skips prompts on every command that asks
- Pressing Enter at a script or hook prompt (`[Y]es / [n]o / [a]ll / [q]uit`) now runs it, as `y` does. Before, Enter was ignored and the prompt waited for a letter

### Fixed
- A hook whose files `mate apply` wrote is no longer lost when the apply stops before the hook runs (Ctrl-C, `[q]uit`, a quit package prompt), the hook is skipped for lack of a terminal or by `--no-scripts`, or it fails. The hook stays pending: `mate status` lists it and the next `mate apply` offers it again, even when no file changed. Answering `[n]o` or running it with `mate hooks run` settles it
- `mate apply`, `mate status` and `mate diff` now tab-complete only files with pending changes, and the directories that hold them. Before, they offered every managed file, including files belonging to other profiles
- A directory given relative to the current directory now scopes `mate apply`, `status` and `diff`: `mate apply .config/nvim` run in `~` covers everything under `~/.config/nvim`. Before, it matched no files
- A secret missing from the cache, or a cache that was never fetched, now fails with just `secret not cached: bitwarden:<item>:<type>:<field> (run 'mate secrets fetch')` instead of an error buried under the source path, template position and function call. A missing age identity is reported the same way
- An `#onchange` script that fails is offered again on the next `mate apply` and shown as pending by `mate status`, until it succeeds or is marked done. Before, an `#after` script that failed was never retried, because the changes that triggered it had already been applied
- Hook match patterns now ignore source attributes such as `#template`, `#encrypted`, and `#perm:600` on files and directories, so patterns copied from source filenames match their deployed target paths
- `mate profile`'s `Sources:` list is now sorted alphabetically. It used to list the global `sources:` first and then each profile's own `sources:` appended in inheritance order, so e.g. profile-only sources appeared out of order at the end, making it easy to miss that one was actually included

## [0.5.0] - 2026-10-05

### Added
- New guides: [Organising Your Repository](docs/repository-layout.md), [Different Machines](docs/machines.md), [Encryption and Secrets](docs/encryption.md) (including creating an age key), [Managing System Files](docs/system-files.md), [Setting Up a New Machine](docs/new-machine.md), [Tips & Tricks](docs/tips.md) (Neovim, tmux, git, shell and status bar integration) and [Troubleshooting](docs/troubleshooting.md). Getting Started is rewritten end to end, and every reference guide was checked against the code and corrected
- Documentation is now published as a searchable website at https://subbeh.github.io/statemate/, built from the same `docs/` guides and command reference

### Changed
- Command help (`mate <command> --help`) corrected and filled in throughout. `mate cat` and `mate eval` no longer show examples using a `~/.statemate/files/` layout that does not exist. `mate clean` says that it only lists orphans until given paths or `--all`, `mate check` that it counts files only, `mate forget` that a file still in a source is tracked again on the next apply, `mate apply` describes the conflict prompt, the secret fetch and the package prompt, and `apply --force` lists everything it confirms. `mate init`, `profile`, `doctor`, `secrets` and `scripts run` describe what they actually do. Examples now appear in their own section. `mate init`'s next steps now say to create the source directory before `mate add`, which fails without one
- `mate packages apply --help` now describes what the command does: it installs missing packages, confirming each package manager separately unless `-y`/`--yes` is given, and only removes anything with `--prune`. Its summary used to read "Sync packages", which suggested it would also remove undeclared packages. `mate packages status --help` now lists every place packages are read from, including profiles reached through `extends` and a profile's own `include` files
- `mate add` marks a file for one profile with `--for-profile <name>` (adding `#profile:<name>`) instead of `--profile <name>`. Its own `--profile` hid the global `-p/--profile`, so `mate add -p work <file>` failed with "unknown shorthand flag: 'p'" and `add` could not be told which profile's sources to offer. `-p/--profile` now means what it does for every other command, the active profile, and no longer adds a suffix: if you scripted `mate add --profile <name>`, switch to `--for-profile <name>`

### Fixed
- `mate apply` on a fresh machine now works when a source's `.mate.yaml` uses secrets, such as `generate:` entries that write SSH keys from Bitwarden. That file is rendered while sources are scanned, which happened before apply fetched missing secrets, so the first apply failed with `error calling bitwarden: secrets cache not available: no secrets cache found` until `mate secrets fetch` was run by hand. Missing secrets are now fetched before scanning. Commands that never fetch, such as `mate status`, now say to run `mate secrets fetch` in that error
- A conflict during an unattended `mate apply` (cron, CI, `ssh host mate apply`) now fails with `conflict on <path> needs an answer, but there is no terminal to ask on (use --force to overwrite)` instead of a bare `Error: EOF`
- `mate doctor` now checks that your age keys work instead of whether the `age` program is installed. statemate has age built in and never runs that program, so the old "age not found (encryption unavailable)" warning was wrong whenever it appeared, while a missing or unreadable identity went unreported. Doctor now reports an identity that fails to load as an error, and warns when only one of the identity and recipients is configured
- An `editor` or `diff_tool` setting with arguments now works, as does `$VISUAL` / `$EDITOR`. `EDITOR="code --wait"` or `diff_tool: delta --side-by-side` was run as a single program of that whole name and failed with `executable file not found`, so options needed a wrapper script. The value is now run through `sh`, as git does with `$EDITOR`
- A command that fails while running — no `mate.yaml` found, conflicting targets, a broken hook — now prints only its error. Every such error was followed by the command's full usage and flag list, as if the command line had been mistyped, which pushed the actual message off the screen. A mistyped flag or a wrong number of arguments still shows the usage
- The command reference in `docs/commands/` now shows the examples, prompt tables and YAML snippets from each command's help as code blocks. They used to collapse into a single run-on paragraph, and placeholders such as `<path>` and `<source>/<name>` disappeared from the text
- Hooks now work in a scoped apply. `mate apply <path>` failed with `invalid hooks: hook "X": step 1: script "hello.sh" not found` as soon as any enabled hook had a `script:` step — after the files had already been written, so the run exited 1 with its work half done — and never loaded the hooks in a source's `.mate.yaml` at all. `mate apply --source <name>` failed the same way for a hook whose script lives in the repository root or in another source. Hooks are now loaded from every active source, and a `script:` step can name any script, whatever the scope; only the files the scoped run writes decide which hooks run. Scoping still keeps other sources' and repo-root scripts from running as `#before`/`#after` scripts
- `mate apply` now refuses to start when a hook is broken — a `script:` step that names no script, a `run:` template that does not parse, or a malformed hook in a source's `.mate.yaml` — as `mate check` already did. It used to notice only after fetching secrets, running `#before` scripts, writing every file and prompting for packages, then exit 1 with `invalid hooks: ...` and skip the `#after` scripts, leaving the run half done
- A profile now inherits the `packages:` of the profiles it `extends`, as it already inherited their sources and variables. Only the active profile's own list was read, so with `work` extending `base`, everything declared under `base` was never reported missing by `mate status`, never offered for install by `mate apply`, and absent from `mate packages status` — on a machine where `base` packages were installed by hand, nothing hinted they were being ignored. Packages pulled in through a profile's `include` files are inherited the same way. `mate packages status` labels each with the profile that declared it, such as `profile:base`
- `aur:` packages are no longer silently ignored on a machine that has `paru` but not `yay`. With `aur_helper` unset, the helper was assumed to be `yay` rather than detected as documented, so where only `paru` was installed the AUR manager counted as unavailable: `mate status` never reported AUR packages missing, `mate apply` never offered to install them, and `mate packages status` left them out without a word. `yay` and then `paru` are now looked for on `PATH`. `mate doctor` and `mate packages` also honour a configured `aur_helper` when checking which package managers are available, instead of always looking for `yay`
- `packages:` in a source's `.mate.yaml` is now rendered as a template, like the rest of that file. The package list was read from the raw file, so `{{ .Vars.editor }}` was taken literally as a package name, and a `{{ range }}` loop — which is not valid YAML until rendered — made the whole file fail to parse, silently dropping every package that source declared from `mate status`, `mate apply` and `mate packages`. A `.mate.yaml` that fails to render or parse is now reported: `mate packages status` and `mate packages apply` stop with an error naming the source, and `mate status` and `mate apply` print a warning and carry on without packages
- `mate apply` without a terminal to answer on (cron, CI, `< /dev/null`) now warns about the missing packages it did not install, as it already did for skipped scripts and hooks, listing each package manager and its packages and suggesting `--force`. The first install prompt that could not be answered silently abandoned the packages of every remaining manager, so an unattended run looked as if everything was installed
- `mate scripts run <name>` on a `#template` script now renders it with the same context `mate apply` uses. It used to render it without access to the secrets cache or your age identity, so `{{ bitwarden ... }}` failed with "secrets not configured (run 'mate secrets fetch')" even when the secret was cached, and a config with an encrypted `var_files` entry stopped every template script from running with "is encrypted but no age identity is configured"
- `mate secrets fetch`, `mate apply` and `mate status` now find the secrets used by `#template` scripts in a source's `.matescripts/` directory and by a source's `.mate.toml`. Only the repository-root `.matescripts/` (and not its subdirectories) and `.mate.yaml`/`.mate.yml` were scanned, so those secrets were never fetched and the script or generated file failed with "secret not cached" however often you ran `mate secrets fetch`. Discovery also now follows the active profile the way `mate apply` does: files and scripts marked `#profile:` for another profile are skipped, instead of having their secrets fetched — and the vault unlocked for them — on a machine that never deploys them
- A Homebrew versioned formula such as `node@20`, `python@3.12` or `openssl@3` is now treated as the package it names. The `@` was taken as a version separator, so `brew: [node@20]` checked for and installed plain `node`, then showed a `~` version mismatch forever, since the installed version was never just `20`. statemate never pinned versions — nothing after the `@` was passed to the package manager — so the separator only ever broke names that contain one
- `mate init` no longer wipes the local config (`~/.config/statemate/mate.yaml`) when it registers a repository. It rewrote the file with nothing but `source_dir:`, discarding the machine's `profile:`, `editor:`, hook overrides and anything else kept there. Now only `source_dir` is set, and the rest of the file, including comments and key order, is kept. A local config that does not parse is reported and left untouched instead of being replaced
- `mate init` on a fresh machine now asks `Register this directory as your dotfiles location? [Y/n]` and records the answer in the local config. The check for an existing registration fell back to the current directory when nothing was registered, which always matched, so the question never appeared and the new repository was never registered: running `mate` from anywhere else then failed to find its config. Running `mate init` in an existing repository likewise registered nothing when the local config held other settings but no `source_dir`, and reported the directory as already registered
- `mate init` recognises an existing `mate.yml`, the third config name every other command accepts, instead of creating a second config next to it
- Answers piped into `mate init`, such as `printf 'yaml\ny\n' | mate init`, now reach both the format and the registration prompt. The format prompt read ahead and swallowed the rest of the input, so the registration prompt failed with `EOF`
- `mate init` no longer overwrites an existing `README.md` with its setup template; it keeps the file and says so. The template it writes for a new repository now installs the AUR package by its real name, `statemate-bin` (with paru or yay), and clones into `~/dotfiles` like the rest of the documentation, instead of `yay -S statemate`, which does not exist, and `~/.dotfiles`
- Running `mate` from the root of an unregistered repository, or with a relative `--config mate.yaml`, now resolves the repository to an absolute path. It stayed relative, so `mate config source-dir` printed `.`, `{{ .SourceDir }}` rendered as `.` in templates, and scripts failed to start with `fork/exec .matescripts/...: no such file or directory`. Script runs and source paths recorded in the state database by such runs are converted on first use, so `once` and `onchange` scripts that already ran are not run again
- `mate --version` (and `-v`) now prints the version, the same line as `mate version`. It failed with "unknown flag: --version", which also broke the test in the Homebrew formula
- The `--config` help now describes where the config is actually looked for when the flag is not given: `$STATEMATE_DIR` if set, then the `source_dir` registered in the local config, then the current directory. It claimed only the current directory
- `mate add /etc/x -s <source>` no longer offers to give a source without a `.mate.yaml` a `target_base: /etc` when that source already holds files for your home directory. The new `target_base` applies to the whole source, so accepting it redirected those files on the next `mate apply` — `~/.zshrc` was deployed as `/etc/.zshrc`. It now refuses, as it already did for a source whose `.mate.yaml` exists but sets no `target_base`
- `mate profile` now reports the profile the other commands actually use when both `profile:` in the config and `$STATEMATE_PROFILE` are set. Every other command lets `profile:` win, as documented, but `mate profile` checked the environment variable first and so named a profile nothing else applied
- `mate decrypt` no longer deletes a file whose `#encrypted` attribute is not the last one. For `config#encrypted#template` only a trailing `#encrypted` was stripped, so the decrypted name was the same as the encrypted one: the plaintext was written over the ciphertext and the file was then removed, losing it entirely. The attribute is now removed wherever it appears (the file becomes `config#template`), and `mate decrypt` refuses to remove a file it has no new name for. `mate encrypt`, `mate edit` and encrypted `var_files` recognise `#encrypted` in any position the same way; `mate edit` previously matched any filename merely containing the text `#encrypted`
- A source's `.mate.yaml` that fails to parse or render now stops `mate status`, `mate diff`, `mate apply` and the other commands with an error naming the file, instead of being silently ignored. Ignoring it dropped its `target_base` and `targets`, so a source with `target_base: /` and a YAML typo deployed its files into your home directory. `mate add` also no longer offers to create a `.mate.yaml` over one it could not read. A source without a `.mate.yaml` is unaffected
- `perm:` in a source's `.mate.yaml` now sets the mode of files only, as documented. It was applied to the source's directories too, so `perm: "644"` created them without the execute bit and `mate apply` then failed with "permission denied" writing the files inside. Directories get the usual `0755` unless a `#perm:` or `#perm-r:` attribute says otherwise
- A `#symlink` pointing at a directory, or at a path that does not exist (yet), no longer makes `mate status`, `mate diff` and `mate apply` fail with "hashing file: read …: is a directory" or "no such file or directory". Change detection followed the link and hashed whatever it pointed at; it now compares the link text itself, which is all `#symlink` deploys. A target that is already a symlink with the same link text is up to date, one pointing elsewhere or replaced by a regular file is a conflict, and `mate diff` shows the old and new link instead of trying to diff their destinations. The conflict prompt no longer offers `[i]mport` for a `#symlink`, which would have written through the source link into its destination. Links applied by an earlier version are recognised as up to date without a conflict
- `mate rename` no longer drops a file's attributes or copies them into the target name. The new name was used verbatim for both, so `mate rename git/.gitconfig#template .gitconfig.local` turned the template into an ordinary file, and retyping the attribute deployed a literal `~/.gitconfig.local#template`. The target is now always named without attributes; a new name without attributes keeps the source's existing ones, and one with attributes replaces them, so `mate rename ssh/.ssh/config config#perm:600` changes only the attributes and leaves the target where it is. Adding or dropping `#encrypted` by renaming is refused, since it would not encrypt or decrypt the content — use `mate encrypt` or `mate decrypt`. A clash with an existing target is now reported before anything is renamed, instead of after the source had already moved
- `mate managed` now marks a `#profile:base` file as active under a profile that `extends: base`. The ACTIVE column compared the file's profile with the active profile alone, ignoring inheritance, so it showed such files as inactive while `mate apply` deployed them. Likewise, with no profile detected, `#profile:` files are now shown as active, matching what `mate apply` does

### Removed
- The `scripts:` key (`before_apply` / `after_apply`) in a source's `.mate.yaml` is no longer recognised. It was documented as a way to name scripts outside `.matescripts/`, but it never did anything: the listed scripts were never discovered, run, or shown in `mate scripts list`. Unknown keys are ignored, so a `.mate.yaml` that still has it keeps loading without an error. Move such scripts into the source's `.matescripts/` directory, where a `#before` or `#after` attribute in the filename sets when they run

### Security
- The secrets cache (`~/.local/state/statemate/secrets.age`) is now always age-encrypted. It was only encrypted when `age.identity` was set: with no `age:` block, or with the identity supplied by `age.identity_command`, `mate secrets fetch` and `mate apply` silently wrote every fetched secret to it as plain JSON. With `identity_command` the next read then failed with `parsing age header: unexpected intro: "{...`, an error that printed the start of the cache — the secret values — to the terminal. The cache is now encrypted to your identity whichever of `identity` or `identity_command` provides it, and without any age identity `mate secrets fetch` and `mate apply` refuse to fetch secrets, saying an identity is needed, instead of writing them in the clear. An unencrypted cache left by an earlier version is never read or shown: commands that need a secret report it as unencrypted, and the next `mate secrets fetch` or `mate apply` re-fetches and replaces it with an encrypted one, with a warning. If you used secrets without an `age:` block, add one and run `mate secrets fetch`
- The Bitwarden master password typed at the `mate secrets fetch` / `mate apply` prompt is no longer passed to `bw unlock` as a command-line argument, where any user on the machine could read it from the process list (`ps`) while the vault unlocked. It is now handed over through `bw unlock --passwordenv`, in a variable set only for that one `bw` process
- An `#encrypted` file is no longer deployed as ciphertext when no age identity is configured. Decryption was skipped silently, so `mate apply` wrote the `-----BEGIN AGE ENCRYPTED FILE-----` block as the target and `mate status` then reported it up to date. `mate status`, `mate diff`, `mate check` and `mate apply` now stop with "`<file>` is #encrypted but no age identity is configured". Importing into an `#encrypted` source (via `#import` or the conflict prompt's `[i]mport`) likewise fails when there are no `age.recipients` to re-encrypt with, instead of writing the plaintext target into the repository

## [0.4.0] - 2026-10-03

### Added
- Hooks: run commands or scripts after files matching a pattern are deployed or removed, such as `sudo systemctl daemon-reload` when a `*.service` file changes or `tmux source-file` when `.config/tmux/**/*.conf` does. Declare them under `hooks:` in `mate.yaml`, in the local config (which can replace or disable a repository hook by name), or in a source's `.mate.yaml` (matching only that source's files). A triggered hook runs once per `mate apply`, however many of its files changed, after packages and before `#after` scripts, and is confirmed like a script. `mate clean`, `mate delete` and `mate rename` trigger hooks too. `run:` steps are templates with the triggering paths in `.Files`, and `script:` steps run a script by its `mate scripts list` name. `mate hooks list` and `mate hooks run <name>` list and run hooks, `mate status` and `mate apply --dry-run` show the hooks that would run, and `mate doctor` warns about a hook that matches no managed file. See [docs/hooks.md](docs/hooks.md)

### Changed
- `mate apply --verbose` now lists each file it writes, marked `+` (new), `~` (modified) or `!` (overwritten conflict) like `--dry-run`, plus any empty directory it creates. It no longer prints a `skip:` line for every script that is not due, nor a "Running before/after scripts..." header with nothing under it, which on a typical run buried the changes among dozens of lines about scripts that did nothing. Scripts that do run are still shown
- Interactive prompts now take a single keypress instead of a letter followed by Enter: confirming a script or hook (`[y]es / [n]o / [s]kip / [a]ll / [q]uit`), installing missing packages during `mate apply`, and the `[y/N]` questions in `mate packages apply`, `mate clean`, `mate delete`, `mate init` and `mate secrets`. The conflict prompt in `mate apply` already worked this way. Enter still picks the default of a `[y/N]` or `[Y/n]` question, and Ctrl-C now aborts the conflict prompt instead of being ignored. Piped answers such as `yes | mate apply` keep working, one line per prompt

### Fixed
- `mate apply` no longer asks for your sudo password on every run when a source carries directory ownership attributes such as `etc#owner-r:root`. Existing directories that already had the requested owner, group and mode were re-created, chmodded and chowned via sudo anyway — so `mate status` reported "Everything is up to date" while `mate apply` still prompted. Directories are now only touched when their mode or ownership actually differs
- A source named both in the top-level `sources:` list and under the active profile's `sources:` is no longer scanned twice. Listing it in both places is a reasonable way to say "always, and explicitly here too", but the profile's entries were appended to the global list without removing repeats, so every file in that source was reported as conflicting with itself — `mate status` printed a "conflicting targets detected" warning naming the same source path on both sides, listed each file twice, and offered the source's scripts twice, while `mate apply` and `mate diff` refused to run at all on the bogus conflict
- `mate forget` now accepts a target path relative to the current directory, like the rest of the commands that take a path. Only a leading `~` was expanded, so `mate forget Library/Application\ Support/agent-manager/state.db` run from home failed with "no tracked files match" while the identical path written `~/Library/...` worked — the difference being invisible in the message, which echoed the path back unchanged. Glob patterns resolve the same way, so `mate forget 'app/state.db*'` now matches the sidecars of a tracked database
- `mate managed` now lists `import` in the ATTRIBUTES column. Every other attribute was shown, so a file such as `kubeconfig#import#encrypted` displayed only `encrypted` — indistinguishable from the attribute having been ignored, when in fact it was parsed and honoured all along
- A `targets:` mapping in a source's `.mate.yaml` that starts with `~` now deploys to your home directory instead of creating a literal `~` directory. `targets: { config: "~/Library/Application Support" }` — the natural spelling when the path comes from a variable such as `{{ .Vars.configHome }}` — left the `~` unexpanded, producing a relative target path that landed under whatever directory `mate` happened to be run from, so the same file was written to `$HOME/~/Library/Application Support/...` and again to `<dotfiles>/~/Library/Application Support/...`. `mate add` already expanded `~` when mapping a file into the source, so the file was filed in the right place and then deployed to the wrong one, and `mate status` kept reporting it as pending forever. Absolute mappings such as `etc: /etc` are unaffected
- A `generate:` directive whose `target` starts with `~` now writes to your home directory rather than to a literal `~` subdirectory of the target base, which had the same cause

## [0.3.1] - 2026-09-14

### Fixed
- `mate cat` now decrypts an age-encrypted file instead of printing the `-----BEGIN AGE ENCRYPTED FILE-----` block verbatim, and `mate eval` decrypts one before rendering it as a template instead of rendering the ciphertext. The check for the armor header compared a fixed 20-byte slice of the file against a 19-character string, so it never matched for any file long enough to be a real one — meaning neither command has ever decrypted anything
- A Homebrew package declared by an alias is no longer reported missing when it is installed. `kubectl` is an alias for the `kubernetes-cli` formula (as `az` is for `azure-cli`), and the alias is usually the name people know, but no `brew list` output mentions it — so `mate status` listed it under "Missing packages" on every run, `mate apply` offered to install it, and brew answered "already installed and up-to-date" without installing anything. Aliases are now resolved through the `opt/` symlink Homebrew creates for every alias of an installed formula, which costs no extra time on a run where nothing looks missing. `mate packages status -v` describes such a package under the formula it is installed as, instead of the `<unknown>` that contradicted the ✓ next to it
- Per-profile variants of the same target are no longer reported as conflicting. Two files such as `settings.json#profile:personal` and `settings.json#profile:work` are never deployed together, but the conflict check ran before profile filtering, so `mate status` warned about them, `mate apply` and `mate diff` refused to run, and `mate check` exited 1. Conflicts are now detected among the files the active profile actually deploys; a target claimed twice within one profile chain — a `#profile:base` variant next to a `#profile:work` one, under a profile that `extends: base` — is still a conflict
- `mate status` and `mate apply --dry-run` now report an empty directory a source declares but the target does not have, marked `+`, instead of printing "Everything is up to date" while the next `mate apply` silently created it. Mirroring a directory in a source is the only way to declare one that just has to exist — `~/.cache/ssh/controlmasters` for SSH ControlMaster sockets, a cache directory a program refuses to create itself — but directories were invisible to status unless they already existed with the wrong mode. Directories that hold files are still not listed separately, since they arrive with those files. The `mate apply` summary counts a directory it created, so it no longer reports "applied 1" where `--dry-run` promised 2. Documented in [docs/attributes.md](docs/attributes.md#empty-directories), including the `.gitkeep` + `ignore:` pairing needed because git cannot store an empty directory
- `mate diff` no longer fails with "is a directory" when a directory is among the pending changes (until now only reachable for a directory whose mode drifted from its `#perm:` attribute); it prints the target and `(directory)` instead
- Tab completion for `mate encrypt`, `mate decrypt`, `mate eval`, `mate rename` and `mate cat` now completes any file path, like `mate edit` already did. These commands accept a path relative to the current directory, but completion offered a precomputed list of managed files and suppressed the shell's own file completion — so a valid argument such as `../../../.mate/theme.yaml` could not be completed, and in a directory whose files were all already encrypted `mate encrypt` offered nothing at all. `mate cat` additionally completed with absolute paths from the source directory while ignoring the current directory
- `mate packages status -v` now shows `<unknown>` for a package the manager does not recognise, instead of an empty description that was indistinguishable from a package that simply publishes none (many font casks). This surfaces names that can never be installed — a typo such as `github-cli` for `gh`, or a package that only exists on another platform. Homebrew aliases are reported this way too, since only canonical names are matched: declare `node`, not `npm`
- `mate packages status -v` no longer leaves the whole DESCRIPTION column empty when a declared package does not exist. `brew info` fails outright if any single argument is not a known formula or cask, so one bad name — a Linux-only entry such as `man` or `sudo` in a shared `common:` list, or a typo like `github-cli` for `gh` — blanked the descriptions of every other package. Unresolvable names are now filtered out first, so only their own row is blank. The equivalent `pacman -Qi` failure (which exits non-zero whenever a queried package is not installed) had the same effect and is fixed too
- `mate packages status -v` now shows descriptions for Homebrew packages declared by their tap-qualified name (e.g. `hashicorp/tap/terraform`). `brew` reports these under the bare formula name, which never matched the declared spelling, so every tap package showed a blank description
- Homebrew packages from a tap (e.g. `hashicorp/tap/terraform`) are no longer reported as missing when they are installed. `brew list --formula` prints such a formula under its bare name (`terraform`) while `brew leaves` prints it fully qualified, so a package declared by its tap-qualified name never matched and `mate apply` offered to install it on every run — with `brew install` reporting it was already there, so it never converged. Either spelling is now accepted, in both the installed check and the `--all` extras listing (where the same mismatch also listed a declared package as an extra)

## [0.3.0] - 2026-08-18

### Fixed
- `mate apply --dry-run` now counts files it would import in its summary, instead of reporting them as "0 files would be applied"
- Importing a file (via `#import` or the conflict prompt's `[i]mport`) now reads targets requiring elevated access, instead of failing with "permission denied"
- Secret discovery now renders templates with the same functions as `mate apply`. A template using a function discovery did not know about failed to parse there and was skipped silently, so its secrets were never fetched and the apply failed on a cache miss
- `mate apply` can now record state for files it wrote via sudo. A root-owned or `0600` target (such as a rendered secret) is unreadable as the invoking user, so the apply failed on hashing the file it had just written successfully
- `mate apply` now uses sudo to create directories outside your writable tree, so a source mapping `targets: { etc: /etc }` no longer fails with `creating directory /etc/restic: permission denied`. Directory `owner`/`group` attributes are also applied now, which they previously were not. An existing directory with no perm/owner/group attribute is left completely untouched, so mapped roots like `/etc` are never chmodded
- `mate apply -s <source>` no longer fetches secrets or discovers scripts belonging to other sources. Secret discovery walks the source directories directly, so a scoped run could fail trying to fetch a secret referenced only by a source it was not applying
- `mate packages status` no longer shows AUR packages as extras under pacman (uses `-Qen` for native-only)
- `mate packages status` now detects virtual/provides packages as installed (e.g. `man` provided by `man-db`)
- `mate clean` now uses sudo to remove files requiring elevated access instead of failing with "permission denied"
- `mate status`, `mate diff`, and `mate check` now correctly detect permission errors on wrapped errors, and always attempt non-interactive sudo for restricted files
- Tab completion for `--source` now lists sources from all profiles, not just the detected one
- `mate edit` now works on `include`/`var_files` (e.g. `.matedata/secrets.yaml#encrypted`), which previously failed with "file not found"
- `mate edit` tab completion now offers real filesystem paths instead of a computed list that could suggest unopenable files
- `mate edit` preserves the original file permissions when re-encrypting, and writes the plaintext temp file as `0600`
- `mate add` source picker now lists profile-provided sources, not just the top-level `sources:` list. Previously the picker showed a different list than it indexed, so a selection could map to the wrong source

### Added
- **Full documentation in [`docs/`](docs/README.md)**, covering the file formats that command help cannot: [file attributes](docs/attributes.md), [configuration keys](docs/configuration.md), [templates](docs/templates.md), [secrets](docs/secrets.md), [scripts](docs/scripts.md), and [packages](docs/packages.md), plus a [concepts](docs/concepts.md) guide explaining how statemate decides a file changed. Previously the only reference for any of this was a section of README.md, and several features (`variable_commands`, `generate`, the `var` and `bitwardenAttachment` template functions, every script environment variable) were documented nowhere at all
- **`#import` file attribute** for files an application owns and rewrites, such as `~/.claude/settings.json`. When only the target changed, it is copied back into the source without prompting, instead of raising a conflict on every apply. A source edit still deploys normally, a missing target is still created (so it works for bootstrapping), and if *both* sides changed the conflict prompt still appears rather than silently discarding your edit. `mate status` marks a pending import with `<` (`<N` in `--short`) and `mate diff` shows the diff in the import direction. Cannot be combined with `#template`, which would overwrite the template with its rendered output
- Templates now have the [sprig](https://masterminds.github.io/sprig/) function library (~200 functions: `splitList`, `trimSuffix`, `upper`, `join`, `ternary`, `regexReplaceAll`, and so on). Previously only 9 functions existed, so a template using anything else failed with `function "splitList" not defined`. Statemate's own functions take precedence where a name collides — `env` still reads the rendering context rather than the live process environment, `default` still substitutes only for `nil` and `""` (sprig's also replaces `0` and `false`), and `indent` still leaves blank lines unpadded
- `mate apply` can now be scoped: `mate apply <path>` applies only matching files (no scripts, packages, or secret fetch), and `mate apply -s <source>` applies that source's files, runs its scripts, and prompts for its packages. Repo-root scripts are not run under `--source`, since they apply to the whole repository
- `--source`/`-s` flag for `mate status` and `mate diff` to limit output to a single source, matching the flag `mate add` already uses
- `mate config source-dir` prints the resolved source directory as a bare path, for use in scripts and editor integrations (`cd "$(mate config source-dir)"`)
- `mate status` now reports missing packages (declared in config but not installed), grouped by package manager
- `mate apply` now asks for confirmation before running each script, with `[y]es / [n]o / [s]kip / [a]ll / [q]uit`. `[n]o` skips this time only, so the script is offered again on the next apply; `[s]kip` marks it as done without running so it is not offered again. `[s]kip` is not offered for `always` scripts, whose runs are never recorded. A script marked as done still appears in `mate scripts list` and can be run manually with `mate scripts run`
- Scripts can describe themselves with a `# Description: <text>` comment in their first 10 lines. Descriptions are shown in the confirmation prompt, `mate scripts list`, and `mate status`
- `--no-scripts` flag for `mate apply` to skip all scripts (intended for automated runs)

### Changed
- **Documentation is now published in the repository and kept in sync automatically.** `docs/commands/` is generated from the command definitions and committed, so it is browsable on GitHub and cannot silently drift — CI and a pre-commit hook both fail when it is out of date. A test additionally fails when a new file attribute, config key, template function, script frequency, or environment variable is not documented at all. README.md is now a quick start that links into `docs/`
- **`mate status` and `mate apply` are much faster** — measured on real repos, 1.10s → 0.10s with brew (11x) and 1.15s → 0.48s with pacman/AUR (2.4x). Both commands computed the list of installed-but-undeclared packages and then discarded it: neither reports extras. That cost a `brew leaves` call (~1.0s, 95% of total runtime) on macOS, or `pacman -Qen` plus `paru -Qmtt` (~0.7s) on Arch. Extras are now only computed by the commands that report them
- `mate packages status` no longer counts extra packages unless `--all` is given (1.05s → 0.38s on Arch, 1.02s → 0.06s with brew). Without `--all` it prints a static `Use --all to also show packages not in config` hint instead of `(N extra brew packages not in config…)`, since producing the count is the expensive part
- **The positional argument to `mate status` and `mate diff` is now a file/path filter only.** Previously a bare word also prefix-matched a whole source, so `mate status nvim` filtered by source; use `mate status -s nvim` instead. A positional that names a source now errors with that suggestion rather than silently matching files
- `mate scripts list` column order is now `ORDER, NAME, SOURCE, FREQUENCY, TIMING, STATUS, DESCRIPTION`, leading with what identifies a script rather than how often it runs
- `mate scripts list` shows descriptions in a `DESCRIPTION` column instead of an unaligned line under each row, so there is one row per script. Long descriptions are truncated with `…` to fit the terminal; when the output is piped or redirected they are printed in full. Column widths now size to their content, and the `-` marker for profile-inactive scripts is gone since those rows already show `n/a`
- **`#onchange` scripts now trigger on changes to their source, not to the script itself.** A script in `<source>/.matescripts/` runs when `<source>` has pending changes (the files `mate status` lists); one in the repo-root `.matescripts/` runs when any source has pending changes. Editing an `#onchange` script no longer reruns it — use `mate scripts run <name>` to run it on demand. Previously `#onchange` compared the script's own content hash, so a script like `arch/.matescripts/00-env_reload.sh#onchange#after` only fired when you edited the reload script, which meant it effectively never ran
- `mate managed <path>` now matches exactly one file when given a path to an existing file (target or source), instead of every file with the same basename. Bare names that do not resolve to a file still match loosely, so `mate managed nvim` continues to list a whole source
- `mate apply --force` now also auto-confirms scripts, in addition to overwriting modified targets
- `mate apply` skips scripts with a warning when there is no terminal to confirm on. **Automated runs that relied on scripts executing must now pass `--force` (to run them) or `--no-scripts` (to skip silently)**
- `mate edit` resolves paths strictly like other CLI tools (absolute or relative to the current directory). Fuzzy suffix matching is no longer supported — `mate edit nvim/init.lua` must be run from the directory containing `nvim/`
- `mate edit` accepts any file under the source directory, and resolves target paths to their source file
- `mate edit` prints a reminder to run `mate apply` after editing a managed source file

### Removed
- **Man pages are no longer generated.** They were never shipped in any release archive, Homebrew formula, or AUR package, so `man mate` never worked for installed users, and their content only duplicated `mate <command> --help`. `make docs` now writes just the markdown command reference. Use `mate <command> --help` in the terminal, or read [`docs/`](docs/README.md)

## [0.2.1] - 2026-08-02

### Fixed
- `mate status`, `mate diff`, and `mate check` now render templates before comparing hashes — variable changes in include files are correctly detected as pending changes
- `mate apply` now re-renders templates when variables change, even if the source file is unchanged
- `mate apply` restores secret lookup after config reload (before-scripts no longer break templates with bitwarden calls)
- `mate status`, `mate diff`, and `mate check` no longer fail on permission-denied files — uses non-interactive sudo to check when possible, skips with a warning otherwise
- `mate status` and `mate apply` now detect and fix directory permission mismatches
- `mate apply` respects perm attributes on directories (previously hardcoded 0755)
- `mate add` now works with files under `targets` mappings (e.g. adding `/etc/...` to a source with `targets: { etc: /etc }`)
- `mate add` resolves existing attrs-suffixed directories (e.g. `etc#owner-r:root`) instead of creating plain duplicates
- `mate edit` resolves files relative to cwd and target paths

### Added
- `--sudo` flag for `mate status`, `mate diff`, and `mate check` to prompt for elevated access when checking restricted files
- AUR publishing via goreleaser (`statemate-bin` package)
- `#tmpl` as short alias for `#template` file suffix

### Changed
- Consolidated duplicate change-detection logic into single `computeChange` function (status/diff/check/apply all use the same path)

## [0.2.0] - 2026-07-22

### Fixed
- `mate status` and `mate apply` now detect permission mismatches — files with correct content but wrong permissions show as modified and get fixed on apply
- `perm-r`, `owner-r`, and `group-r` recursive attributes on directories now correctly propagate to child files
- Bitwarden provider now shows clear error messages when vault is locked or session is invalid instead of "unexpected end of JSON input"
- `mate encrypt` and `mate decrypt` now work with files outside the source tree (e.g. var_files in `.matedata/`)
- Encrypted var_files (`#encrypted` suffix) are now transparently decrypted during template rendering
- Tab completion now shows only files in the current directory tree with relative paths instead of all files with absolute paths
- Scripts now run correctly when not marked executable (falls back to shebang interpreter)
- Package install check separated from extras detection for accurate status
- Scripts respect profile inheritance for filtering

### Added
- `ignore` key in `mate.yaml` for gitignore-style patterns to exclude files from scanning (replaces `.mateignore` files)
- `ignore` key in per-source `.mate.yaml` for patterns scoped to that source only
- `#tmpl` as a short alias for `#template` file suffix
- Documented the `STATEMATE_DIR` environment variable, which overrides `source_dir` to point at a different dotfiles directory
- Per-source `target_base` in `.mate.yaml` to deploy files to a different root directory
- `.mate.yaml` files now support template rendering (use variables like `{{ .Vars.workspace }}`)
- `mate add` prompts to create/update `.mate.yaml` when adding files outside home directory
- `mate packages apply` now shows package manager output during install/uninstall
- `generate` directive in `.mate.yaml` to dynamically create files from templates
- `indent` template function for proper YAML multiline content formatting
- `daily`, `weekly`, and `monthly` script frequencies for interval-based execution
- Script profile attribute for per-profile execution
- `mate scripts list` shows source, profile, and timestamps
- `mate apply` fetches missing secrets before applying
- `mate apply` prompts to install missing packages during apply
- `mate scripts run` subcommand with execution logging

### Changed
- `mate profile` now shows the sources that apply to the active profile
- Profile inheritance now respected globally for file filtering

### Removed
- `.mateignore` files are no longer supported (use `ignore` in `mate.yaml` instead)

## [0.1.0] - 2026-07-07

Initial release.

### Features
- Stow-style multi-directory source management
- Profile-based configuration with auto-detection (hostname, OS, arch, user, command)
- Profile inheritance via `extends`
- Go text/template support for dynamic configuration
- Age encryption for sensitive files
- Declarative package management (brew, pacman, AUR)
- Lifecycle scripts with frequency control (once, always, onchange)
- File attributes via `#` suffixes (profile, perm, owner, group, encrypted, template, symlink)
- Secrets management with Bitwarden integration and age-encrypted cache
- `.mateignore` file support for excluding files
- Source-level configuration via `.mate.yaml`
- Shell completions (bash, zsh, fish, powershell)

### Commands
- `init` - Initialize a new statemate repository
- `apply` - Apply configuration to target
- `status` - Show pending changes
- `diff` - Show full unified diff
- `check` - Validate configuration
- `add` - Add file to source
- `forget` - Remove file from tracking
- `delete` - Delete file from source and target
- `rename` - Rename managed file
- `encrypt` - Encrypt a file in place
- `decrypt` - Decrypt a file in place
- `edit` - Edit file (with auto decrypt/encrypt)
- `eval` - Render template to stdout
- `cat` - Display file contents (with auto decrypt)
- `clean` - Remove orphaned files
- `managed` - List managed files
- `profile` - Show active profile
- `packages` - Manage system packages
- `scripts` - List and run scripts
- `secrets` - Manage secrets cache
- `doctor` - Check system health
