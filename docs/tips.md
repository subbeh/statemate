# Tips & Tricks

Integrations that make statemate disappear into your daily workflow. Most of
these come from a [real dotfiles repository](https://github.com/Subbeh/dotfiles)
managed with statemate; follow the links for the complete files.

## Edit the source, not the target

Every deployed file is overwritten by the next `mate apply`, so an edit made to
`~/.zshrc` directly is either lost or turns into a conflict. `mate edit` takes the
*target* path and opens the *source* for you:

```bash
mate edit ~/.zshrc                 # opens zsh/.zshrc in the repository
mate edit ~/.ssh/config            # decrypts, opens, re-encrypts on save
```

If you edited the target anyway, `mate apply` asks about the conflict and offers
`[i]mport`, which copies your edit back into the source.

## Shell

### Completion

`mate completion` prints a completion script for bash, zsh, fish, or PowerShell:

```bash
# ~/.zshrc
source <(mate completion zsh)

# ~/.bashrc
source <(mate completion bash)

# fish
mate completion fish | source
```

Completion is context-aware: `mate apply`, `diff` and `status` complete the
files with pending changes and the directories holding them, `mate clean`
completes orphans, `mate scripts run` and `mate hooks run` complete script and
hook names, and `--source` / `--profile` complete from your configuration. With an
[`identity_command`](configuration.md#age), encrypted files are always offered,
pending or not, since comparing them would run it.

### Reload every open shell after a change

A [hook](hooks.md) can signal running shells when their configuration changes, so
open terminals pick up a new alias without being restarted:

```yaml
# mate.yaml
hooks:
  shell-reload:
    match:
      - ".config/zsh/**"
      - ".zshenv"
    do:
      - run: pkill -USR2 -u "$USER" zsh || true
```

```zsh
# .zshrc — re-source the configuration when SIGUSR2 arrives
TRAPUSR2() { source "${ZDOTDIR:-$HOME}/.zshrc" }
```

The `|| true` keeps the hook from failing when no zsh is running.

## Neovim

Three problems come up when editing a statemate repository in Neovim, and an
autocommand plugin solves each of them. The complete version is
[`plugin/statemate.lua`](https://github.com/Subbeh/dotfiles/blob/main/nvim/.config/nvim/plugin/statemate.lua).

### Filetype detection for source files

Neovim reads `settings.json#profile:work#enc` as a file with the extension
`json#profile:work#enc`, so highlighting and LSP stop working. Strip the
attributes and detect again:

```lua
vim.api.nvim_create_autocmd({ "BufReadPost", "BufNewFile" }, {
  pattern = "*#*",
  callback = function(args)
    local name = vim.fs.basename(args.file):gsub("#.*$", "")
    local ft = vim.filetype.match({ filename = name, buf = args.buf })
    if ft then
      vim.bo[args.buf].filetype = ft
    end
  end,
})
```

Only the basename is stripped, so attributes on a parent directory
(`etc#owner-r:root/`) are left alone.

### Offer the source when a deployed file is opened

Opening `~/.ssh/config` is almost always a mistake when the file is managed.
`mate managed <path>` resolves a target to its source, so a `BufReadPost`
autocommand can ask which one you meant:

```
statemate: managed file, edit which?
1: source: config#enc
2: target: ~/.ssh/config
```

The plugin runs `mate managed` on the opened path and switches the buffer to the
source if you pick it. It skips files whose `ACTIVE` column is empty, since their
source belongs to a profile that is not in use.

### Edit `#enc` files in place

`BufReadCmd` and `BufWriteCmd` autocommands on `*#enc*` can decrypt with
`age --decrypt --identity <key>` on read and re-encrypt with
`age --armor --recipient <key>…` on write, reading the recipients from
`mate.yaml`. Disable the swap file, undo file, and backups for those buffers so
the plaintext never reaches the disk.

Use `--armor`: statemate writes armored ciphertext, and matching it keeps
`git diff` readable whichever tool last wrote the file.

## Git

### Readable diffs for encrypted files

Encrypted sources are ciphertext, so `git diff` and `git log -p` show nothing
useful. A textconv filter decrypts them for display only; the files stay
encrypted on disk and in the repository:

```gitattributes
# .gitattributes in the repository
*#enc* diff=age
```

```ini
# ~/.gitconfig
[diff "age"]
    textconv = age --decrypt --identity ~/.config/statemate/key.txt
```

For files encrypted with gpg, use `textconv = gpg --quiet --decrypt`.

The pattern ends in `*` because `#enc` need not be the last attribute
(`settings.json#enc#import`). Tools that use git's diff machinery, such as
lazygit and tig, pick this up too.

If age warns about "a future quantum computer" here, the file is encrypted to a
classic key. See [Changing keys](encryption.md#changing-keys).

## Diffs with an external tool

`diff_tool` in `mate.yaml` replaces the built-in `diff -u`:

```yaml
diff_tool: difft
```

statemate runs the tool as `<tool> <old> <new>` through `sh`, so the setting may
include options (`diff_tool: delta --side-by-side`). The output is captured
rather than shown on the terminal, so the tool cannot detect the terminal's
width. A wrapper that reads the width from the terminal itself:

```sh
#!/bin/sh
# ~/.local/bin/mate-diff
cols=$( (stty size < /dev/tty) 2>/dev/null | cut -d' ' -f2 )
exec delta --side-by-side --width="${cols:-160}" "$1" "$2"
```

```yaml
diff_tool: mate-diff
```

The two files are temporary copies named after the target (`mate-123-config.toml`),
so a tool that picks a syntax from the extension still can. The `[d]iff` answer to
a conflict during `mate apply` uses the tool too, and `mate diff --tool <name>`
overrides the setting for one run.

## Status in your status bar

`mate status --short` prints one compact line meant for status bars, and nothing
at all when everything is up to date:

```
~2 !1 *1
```

| Token | Meaning |
|-------|---------|
| `+N` | new files |
| `~N` | modified files |
| `!N` | conflicts |
| `<N` | pending imports |
| `?N` | orphans |
| `*N` | pending scripts |
| `sN` | secrets needing a fetch |

It exits non-zero when it cannot run at all, such as when the configuration does
not load, so a status bar can tell "clean" from "broken". Every run scans your
sources, so poll it every few seconds rather than continuously.

### tmux

A status-line segment, colouring each token:

```bash
#!/usr/bin/env bash
# ~/.local/bin/tmux-statemate
status=$(mate status --short 2>/dev/null) || exit 0
[[ -z "$status" ]] && exit 0
for token in $status; do
  case "$token" in
    !*) printf '#[fg=red]%s ' "$token" ;;
    ~*) printf '#[fg=blue]%s ' "$token" ;;
    *)  printf '#[fg=default]%s ' "$token" ;;
  esac
done
```

```tmux
set -g status-interval 10
set -ag status-right '#(tmux-statemate)'
```

And a key binding that runs `mate apply` in a popup, after confirming:

```tmux
bind . confirm-before -p "Run mate apply?" \
  "display-popup -E 'mate apply --list; read -n 1 -s -r -p \"Press any key\"'"
```

The full versions are
[`__statemate_status`](https://github.com/Subbeh/dotfiles/blob/main/statemate/.local/bin%23perm-r:755/__statemate_status)
and
[`50-statemate.conf`](https://github.com/Subbeh/dotfiles/blob/main/statemate/.config/tmux/config.d/50-statemate.conf).

### Waybar

The same script can emit JSON for a Waybar custom module, with the full
`mate status` as the tooltip:

```json
"custom/statemate": {
  "exec": "_statemate_status waybar",
  "return-type": "json",
  "interval": 10,
  "on-click": "mate apply"
}
```

```bash
# the waybar branch of the script
if [[ -z "$status" ]]; then
  jq -cn '{text: "", class: "clean", tooltip: "statemate: up to date"}'
else
  jq -cn --arg t "$status" --arg tip "$(mate status 2>/dev/null)" \
    '{text: $t, class: "dirty", tooltip: $tip}'
fi
```

## Notify when something changes

Without a status bar, `mate notify` can tell you that there is something to apply.
It checks once for what `mate status --short` reports, and sends one desktop
notification when there is something to do and the previous run found nothing. The
first run only records the status. Later runs stay quiet until everything has been
up to date again.

It uses `notify-send` on Linux and `osascript` on macOS. When a run fails, it exits
non-zero, sends nothing and does not count as the previous run.

An `#always` script is pending on every run, so in a repository that has one, there
is always something to do and `mate notify` never sends anything.

Run it from a timer, which you can deploy like any other file. The timer does not
read your shell's startup files, so set what `mate` needs from them, such as
`STATEMATE_DIR` or a longer `PATH`, in the unit or agent itself. Use the path that
`command -v mate` prints.

### Linux: systemd user timer

```ini
# systemd/.config/systemd/user/mate-notify.service
[Unit]
Description=Notify when statemate has something to apply

[Service]
Type=oneshot
ExecStart=%h/.local/bin/mate notify
```

```ini
# systemd/.config/systemd/user/mate-notify.timer
[Unit]
Description=Run mate notify every 15 minutes

[Timer]
OnStartupSec=5min
OnUnitActiveSec=15min

[Install]
WantedBy=timers.target
```

After `mate apply`, enable it once:

```bash
systemctl --user daemon-reload
systemctl --user enable --now mate-notify.timer
journalctl --user -u mate-notify    # why a run failed
```

### macOS: launchd agent

launchd does not expand `~`, so this one is a template:

```xml
<!-- launchd/Library/LaunchAgents/statemate.notify.plist#tmpl#profile:macos -->
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>statemate.notify</string>
  <key>ProgramArguments</key>
  <array>
    <string>{{ .HomeDir }}/.local/bin/mate</string>
    <string>notify</string>
  </array>
  <key>StartInterval</key>
  <integer>900</integer>
  <key>StandardErrorPath</key>
  <string>{{ .HomeDir }}/Library/Logs/mate-notify.log</string>
</dict>
</plist>
```

The first line only names the file: leave it out, since `<?xml` must come first.
After `mate apply`, load the agent once:

```bash
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/statemate.notify.plist
```

## Read `mate` from a script

`mate status`, `mate managed`, `mate packages list`, `mate scripts list` and
`mate profile` print JSON with `--json`, so a script need not parse the tables:

```bash
mate status --json | jq '.changes | length'            # number of pending changes
mate managed ~/.ssh/config --json | jq -r '.[].source' # its source file
mate profile --json | jq -r .profile
```

Paths are absolute, and every key is always there: an empty list is `[]`, and a
value that is not set is `""`. The source of a file from `generate:` is its
source directory.

What the text output warns about on stderr is part of the JSON: `mate status`
has `conflicts`, `orphans`, `skipped` (files that need `--sudo` to check) and
`warnings`, and `mate packages list` has an `error` for each package manager.
When a command fails it prints nothing on stdout, and the exit code is the same
as without `--json`.

Any other command fails with `--json is not supported by '<command>'`. The keys
may still change between releases.

## One palette, every tool

Variables can be nested, and an [`include`](configuration.md#include) file can hold
nothing but variables. Together they make a single theme file that feeds every
application's colours:

```yaml
# .mate/theme.yaml
variables:
  color:
    bg:
      default: 1a1e24
      dark: 15181e
    fg:
      default: d7d7d7
```

```yaml
# mate.yaml
include:
  - .mate/theme.yaml
```

```gotemplate
# kitty/.config/kitty/theme.conf#tmpl
background #{{ .Vars.color.bg.default }}
foreground #{{ .Vars.color.fg.default }}
```

Changing a colour in one place redeploys every template that uses it on the next
`mate apply`. Renaming or removing a key breaks every template that refers to it.
Run `grep -r 'color.bg.dark'` first, and `mate eval` the templates you touched.
