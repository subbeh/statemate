# mate notify

Send a desktop notification when there is something to apply

## Synopsis

Check once for what 'mate status --short' reports, and send one desktop
notification when there is something to do and the previous run found nothing.

It sends nothing on the first run, while there is still something to do, or when
everything is up to date again. Run it from a timer, such as a systemd user timer
or a launchd agent. An '#always' script is pending on every run, so with one there
is always something to do and no notification is ever sent.

The notification goes through notify-send on Linux and osascript on macOS. A run
that fails, also because that program is missing or fails, exits non-zero and
does not count as the previous run.

```
mate notify [flags]
```

## Options

```
  -h, --help   help for notify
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

