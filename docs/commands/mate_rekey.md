# mate rekey

Replace the age or gpg key

## Synopsis

Replace the key that #enc files are encrypted to, and re-encrypt them all.

Give the new key as an age public key or a full gpg fingerprint; moving from one
tool to the other works too. mate must be able to decrypt with the new key on this
machine: an age key has to be in the identity file, next to the old one, or be
printed by identity_command along with it. A gpg key has to be in the keyring or
on a card.

With --generate, mate creates a post-quantum age key and adds it to the identity
file. With identity_command it only writes the key to a new file, and says how to
go on.

This changes the recipients in mate.yaml, every #enc file in the repository and
in the sources, var_files and includes outside it, and the secrets cache. With
several recipients it asks which one to replace.

Every file is decrypted and encrypted again in memory first, so when one fails,
nothing has changed. Then mate says what it will change and asks before it does;
--yes skips that question, and is needed without a terminal.

After an interruption every file can still be read, and running the same command
again finishes the job. The old key is never deleted, and nothing is committed.

```
mate rekey [key] [flags]
```

## Examples

```
  mate rekey --generate
  mate rekey --generate --dry-run
  mate rekey 0123456789ABCDEF0123456789ABCDEF01234567
```

## Options

```
      --dry-run    list the files that would be re-encrypted, and change nothing
      --generate   create a post-quantum age key and switch to it
  -h, --help       help for rekey
  -y, --yes        make the changes without asking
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

