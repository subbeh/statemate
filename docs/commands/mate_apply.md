# mate apply

Apply configuration to target

## Synopsis

Apply files from source directories to their targets.

With no argument, applies everything. Otherwise the run is narrowed:

```
mate apply <path>        apply that file, or the files under that directory
                         -- no scripts, no packages, no secret fetch; hooks
                         still run
mate apply -s <source>   apply that source's files, run its scripts, and
                         prompt for its packages
```

A path is a path like any other: absolute, under ~, or relative to the current
directory, and a relative path that is not there is also looked up in the source
directory. It names files by where they are deployed or by their source. A bare
name is not searched for, and --source is the only way to select a source.
Repo-root scripts are not run under --source, since they apply to the whole
repository.

Before anything runs, the files about to change are listed (with the markers
of 'mate status') and the apply asks to proceed: [Y]es (Enter also applies),
[n]o, [d]iff, which shows the diff of the listed files through $PAGER (less
by default, using 'diff_tool' when set) and asks again, or [s]elect. --noconfirm
skips the list and the question; --force and --dry-run do too. Without a terminal
to ask on, the apply stops: pass --noconfirm for automated runs.

[s]elect opens a checklist of the listed changes, all checked: space toggles one
and Enter applies the checked ones. Unchecked changes are skipped for this run
and offered again on the next apply; #onchange scripts and hooks run as if they
were not there. Other scripts and packages are not affected.

Scripts due to run are confirmed individually before executing:

```
[Y]es    run the script (Enter also runs it)
[n]o     skip this time; ask again on the next apply
[s]kip   mark as done without running, so it is not offered again
         (not available for 'always' scripts, whose runs are never recorded)
[a]ll    run this and auto-confirm the rest
[q]uit   abort the apply
```

A script marked as done still appears in 'mate scripts list' and can be run
manually with 'mate scripts run'.

Use --force to auto-confirm all scripts, or --no-scripts to skip them entirely
(useful for automated runs). Without a terminal to prompt on, scripts are
skipped with a warning. An #onchange script that was due but did not run stays
pending, and the next full apply offers it again.

Hooks run for the files this apply wrote, after packages and before #after
scripts, and are confirmed the same way. A failed hook does not stop the
others, but the apply exits non-zero. A hook that did not run, or failed, stays
pending and is offered again on the next apply; [s]kip settles it. See
'mate hooks'.

Any other step that fails stops the apply. The files written until then stay,
their hooks stay pending, and the next apply goes on from there.

Missing secrets are fetched before anything is written. Missing packages are
offered for install after the files are written, once per package manager and
with the same question as scripts (without [s]kip). When one manager fails, the
others still install before the apply stops.

#before scripts may change variables or source files, so the sources are read
again after them. Changes that were not listed before are then listed, with the
same question: [n]o leaves them for the next apply and goes on with the rest.
--clean removes only the orphans listed at the start.

A target changed outside mate is a conflict, and is confirmed on its own:
[o]verwrite, [i]mport into the source, [s]kip, [d]iff, or [a]bort. These
questions come before any script runs or file is written, so [a]bort changes
nothing. --force overwrites without asking, and --dry-run only lists conflicts.
Without a terminal to ask on, a conflict is left alone and the rest is applied,
but the apply exits non-zero.

A file marked '#import' is not prompted about when only its target changed: the
target is treated as authoritative and copied back into the source. Use it for
files an application rewrites, such as ~/.claude/settings.json. If the source
changed too, the conflict prompt still appears.

--clean also removes orphaned files (see 'mate clean'): they are listed with a
'-' marker before the apply asks to proceed, and removed after the files are
written, so hooks matching them run with the others. With a path or --source,
only orphans whose target or recorded source falls inside it are removed.

```
mate apply [path] [flags]
```

## Options

```
      --clean           also remove orphaned files
      --dry-run         show what would be done without making changes
      --force           overwrite conflicting targets and auto-confirm scripts, hooks and package installs
  -h, --help            help for apply
  -l, --list            list every file written, and with --dry-run the files and steps of each hook
      --no-scripts      skip all scripts
      --noconfirm       apply without listing the changes and asking first
  -s, --source string   limit to a single source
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

