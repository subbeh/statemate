# mate rename

Rename a managed file

## Synopsis

Rename a managed file in both source and target.

This renames every target of the file and then the source file, and updates
tracking. If a target cannot be renamed, the source keeps its name and the
command can be run again. A target you edited by hand is renamed as it is, and
still shows as a conflict. A target that another source file deployed, such as
the variant for another profile, stays. So does one that mate never deployed,
when the file is not for this profile.

&lt;source> names the file by its source, with or without the attributes, or by
its target. It is a path like any other: absolute, under ~, or relative to the
current directory, and a relative path that is not there is also looked up in
the source directory. A bare file name is not searched for.

Attributes belong to the source file only; the target is always named
without them. If &lt;new-name> has no attributes, the source keeps the ones it
already has. If it has any, they replace the source's attributes, so give the
full set. #enc cannot be added or dropped this way, since that would
not change the content: use 'mate encrypt' or 'mate decrypt'.

Hooks matching the old or the new target path run afterwards, with a
confirmation prompt (see 'mate hooks').

```
mate rename <source> <new-name> [flags]
```

## Examples

```
  mate rename nvim/.config/nvim/init.lua init.vim
  mate rename ~/.zshrc .zshrc.bak
  mate rename git/.gitconfig#tmpl .gitconfig.local
      (source becomes .gitconfig.local#tmpl, target .gitconfig.local)
  mate rename ssh/.ssh/config config#perm:600
      (changes only the attributes; the target keeps its name)
```

## Options

```
  -h, --help   help for rename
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

