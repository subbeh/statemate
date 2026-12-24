# mate delete

Delete file from source and target

## Synopsis

Delete a managed file from the source and the target, and stop tracking it.

Give the target path, meaning the deployed file, or the source file. It is a
path like any other: absolute, under ~, or relative to the current directory,
and a relative path that is not there is also looked up in the source
directory. The file may come from any source, not only the current profile's.
Every target of the file is deleted as well unless --keep-target is given, and
the deletion is confirmed unless --force (or --noconfirm) is. A target that
another source file deployed, such as the variant for another profile, stays.
So does one that mate never deployed, when the file is not for this profile.

The source is deleted last. If a target cannot be removed, the source is still
there and the command can be run again.

Hooks matching a removed target run afterwards (see 'mate hooks'); --force
also confirms them. Nothing runs with --keep-target.

```
mate delete <path> [flags]
```

## Examples

```
  mate delete ~/.config/nvim/init.lua
  mate delete --keep-target ~/.zshrc
```

## Options

```
  -f, --force         don't prompt for confirmation
  -h, --help          help for delete
      --keep-target   keep the target file, only delete source
      --noconfirm     same as --force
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

