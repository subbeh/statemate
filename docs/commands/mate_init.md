# mate init

Set up this machine from a repository, or start a new one

## Synopsis

Clone a statemate repository and set up this machine from it, or start a new
repository in the current directory.

With a repo, mate init clones it first. The repo is one of:

```
alice                      https://github.com/alice/dotfiles.git
alice/cfg                  https://github.com/alice/cfg.git
git@host:owner/repo.git    any git URL: https, ssh, file, or user@host:path
/path/to/repo              a local path, starting with /, . or ~
```

A new machine has no credentials yet, so an SSH repo is cloned over HTTPS
first, and origin is switched to the SSH URL once the steps below have set up
a key that can reach it. If it cannot be reached, origin stays on HTTPS with a
warning. A repo that HTTPS cannot read without credentials is cloned from its
own URL, where git may ask for them. An existing clone of the same repo is used
as it is, without a pull.

In a clone, or run without a repo in a directory that has a mate.yaml, mate.yml
or mate.toml, mate init then:

1. registers the directory as source_dir in the local config
   (~/.config/statemate/config.yaml), so mate works from any directory
2. offers to pin a profile there when none is detected
3. installs the packages under init: in mate.yaml
4. runs the #init#before scripts
5. writes the files under init:, such as the age key
6. switches origin to the SSH URL
7. runs the #init#after scripts
8. offers to run mate apply

It can be run again at any time to repair a machine. Templates in init: and in
#init scripts read secrets straight from the password manager, logging in when
needed, because the secrets cache needs the age key.

In a directory without a config, it writes a commented mate.yaml (or
mate.toml), writes a README.md with setup instructions unless one exists, runs
git init unless the directory is already inside a git repository, and offers to
register the directory.

Without a terminal, mate init stops at the first question. --yes answers them
all: the default clone directory, registering, packages and scripts, and then
an apply that asks about nothing but conflicts. It pins no profile, and keeps
files under init: that already exist unless --force is given too.

```
mate init [repo] [flags]
```

## Examples

```
  mate init alice
  mate init --ssh alice
  mate init git@git.example.com:me/dotfiles.git --dir ~/src/dotfiles
  cd ~/dotfiles && mate init
```

## Options

```
      --apply           run mate apply at the end without asking
      --branch string   branch to clone (default: the remote's default branch)
      --dir string      directory to clone into (default ~/dotfiles)
  -f, --force           with --yes, also overwrite existing files under init:
      --format string   config format of a new repository: yaml or toml
  -h, --help            help for init
      --ssh             use an SSH remote for the user[/repo] shorthand
  -y, --yes             answer yes to every prompt, but keep existing files and ask about conflicts
```

## Options inherited from parent commands

```
  -c, --config string      config file (default: mate.yaml in $STATEMATE_DIR if set, else in the local config's source_dir, else in the current directory)
      --json               print JSON instead of text (status, managed, packages list, scripts list and profile only)
      --log-file string    append a log of what mate changes to this file, and at debug what it decides and runs (also STATEMATE_LOG_FILE, or log_file in the config)
      --log-level string   log level: debug, info, warn or error (default info; also STATEMATE_LOG_LEVEL, or log_level in the config)
      --no-color           disable colored output (also off when stdout is not a terminal or NO_COLOR is set)
  -p, --profile string     override auto-detected profile
  -v, --verbose count      print log records to stderr: -v for info (what changed), -vv for debug
```

## SEE ALSO

* [mate](mate.md)	 - Statemate - system configuration management

