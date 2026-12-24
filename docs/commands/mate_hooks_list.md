# mate hooks list

List all hooks

## Synopsis

List every hook with where it is declared, its patterns, and its status.

SCOPE is 'repo' for mate.yaml, 'local' for the machine-local config, or the
source name. STATUS shows 'disabled' for a hook switched off with
'enabled: false', and 'n/a' when its profile is not active.

```
mate hooks list [flags]
```

## Options

```
  -h, --help   help for list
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

* [mate hooks](mate_hooks.md)	 - Manage hooks

