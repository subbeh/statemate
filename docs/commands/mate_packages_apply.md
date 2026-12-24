# mate packages apply

Install missing packages

## Synopsis

Install packages that are declared but not installed.

Each package manager's install is confirmed separately, as in 'mate apply':
Enter or [y]es installs, [n]o goes on to the next manager, [a]ll installs the
rest without asking, and [q]uit stops. When one manager fails, the others still
install and the command exits non-zero.

Use --prune to also remove installed packages that are not in config, once
everything is installed. Removals are asked about separately, and only [y]es
removes: Enter and an earlier [a]ll do not.

Use -y/--yes (or --noconfirm) to confirm both installs and removals. Without a
terminal to ask on, nothing is changed without it.

```
mate packages apply [flags]
```

## Options

```
  -h, --help        help for apply
      --noconfirm   same as --yes
      --prune       remove packages not in config (dangerous)
  -y, --yes         auto-confirm all changes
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

* [mate packages](mate_packages.md)	 - Manage packages

