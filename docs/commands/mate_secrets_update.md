# mate secrets update

Update the secrets cache from providers

## Synopsis

Find every secret reference in templates, scripts and hooks, fetch the values
from Bitwarden, 1Password, KeePassXC or the command that a reference names, and
store them in the encrypted cache.

Every reference is fetched again, not only missing ones. With a pattern, only
the item or command with exactly that name is fetched, or every one that starts
with a prefix ending in '*'.

When some references are not in the vault, or their command fails, mate names
them all and fails. The other secrets are cached, and a failed one keeps the
value it had.

Needs an age or gpg key to encrypt the cache with. Bitwarden references also need
the bw CLI, logged in. A locked Bitwarden vault is unlocked for you. 1Password
references need the op CLI, and KeePassXC ones keepassxc-cli and
keepassxc.database in the config.

```
mate secrets update [pattern] [flags]
```

## Examples

```
  mate secrets update
  mate secrets update 'github*'
```

## Options

```
  -h, --help   help for update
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

* [mate secrets](mate_secrets.md)	 - Manage secrets

