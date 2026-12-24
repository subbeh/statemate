# mate diff

Show pending changes

## Synopsis

Show full unified diff of pending changes.

A path limits the diff to that file, or to the files under that directory; use
--source to limit it to a single source.

Use --tool to specify an external diff tool (e.g., delta, difft, vimdiff), or
set 'diff_tool' in config. The tool is run as '&lt;tool> &lt;old> &lt;new>' and its
output is captured, so it may include arguments but cannot be interactive.

```
mate diff [path] [flags]
```

## Options

```
  -h, --help            help for diff
  -s, --source string   limit to a single source
      --sudo            use sudo to check files requiring elevated access
  -t, --tool string     external diff tool to use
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

