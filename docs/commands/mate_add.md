# mate add

Add a file or directory to source

## Synopsis

Add an existing file or directory to the source directory.

Files are copied into a source, keeping their paths relative to the target base,
and the originals stay in place. Directories are added recursively, including
hidden files. Files already in the chosen source are skipped; a file
managed by another source stops the command before any files are copied.
File symlinks are copied as ordinary files using their contents; directory
symlinks, configured source directories, and empty directories are not added.
Unreadable files, broken symlinks, and special files stop the command.

The source is the one named with --source, else 'default_source' from the
config, else one you pick from a list of the configured sources. The source must
already be listed under 'sources:' and exist as a directory. A named source
whose directory does not exist yet is offered for creation: mate creates the
directory and adds the file, but you still list it under 'sources:' yourself.

A file outside your home directory, such as one under /etc, needs a source that
maps that location (see 'targets:' in a source's .mate.yaml); for a source
without a .mate.yaml, mate offers to create one.

--for-profile marks each file #profile:&lt;name>, so it is only deployed for that
profile. --encrypt and --template also apply to every added file.
The global --profile only selects the active profile, which decides the
sources you can add to, as it does for every other command.

```
mate add <path> [flags]
```

## Examples

```
  mate add ~/.config/nvim/init.lua
  mate add ~/.config/nvim
  mate add --for-profile work ~/.gitconfig
  mate add --encrypt ~/.ssh/config
```

## Options

```
      --encrypt              encrypt each file when adding
      --for-profile string   deploy added files only for this profile (adds #profile:<name>)
  -h, --help                 help for add
  -s, --source string        target source directory
      --template             mark each file as template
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

