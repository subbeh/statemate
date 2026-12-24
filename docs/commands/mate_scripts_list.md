# mate scripts list

List all scripts

## Synopsis

List all discovered scripts and their status, including tags and descriptions.

With --tags, list only the scripts whose "# Tags:" comment names any of the tags.

```
mate scripts list [flags]
```

## Examples

```
  mate scripts list
  mate scripts list --tags update,brew
```

## Options

```
  -h, --help           help for list
      --tags strings   list only scripts whose # Tags: comment names any of these tags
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

* [mate scripts](mate_scripts.md)	 - Manage scripts

