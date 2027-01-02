# Two laptops and a server

Suppose you use a Linux laptop at home, a Mac at work and a Linux server.
All three need a shell configuration. Both laptops need Neovim, but only
the Mac should use the work settings.

This example uses multiple parents in `extends`. If your release only accepts
one parent, see [Different Machines](machines.md#define-the-profiles) for a
single-parent layout.

## Choose what each machine inherits

Use a fresh directory for this example. The name `machine-config` is arbitrary.
You can inspect the repository without changing your registered directory.

```text
machine-config/
  mate.yaml
  shell/.config/shell/settings#tmpl
  editor/.mate.yaml
  editor/.config/nvim/init.lua
```

Save this as `mate.yaml`. The two Linux machines inherit the same platform
settings, but only the laptops inherit the editor source.

```yaml
sources: [shell]
profiles:
  workstation:
    sources: [editor]
  linux:
    variables:
      platform: linux
  macos:
    variables:
      platform: darwin
  personal:
    extends: [workstation, linux]
    variables:
      role: personal
  work:
    extends: [workstation, macos]
    variables:
      role: work
  server:
    extends: linux
    variables:
      role: server
```

Create the directories with `mkdir -p shell/.config/shell editor/.config/nvim`.
Save the next two lines in `shell/.config/shell/settings#tmpl`. A shell startup
file can source the rendered file at `~/.config/shell/settings`.

```sh
export MACHINE_PLATFORM="{{ .Vars.platform }}"
export MACHINE_ROLE="{{ .Vars.role }}"
```

Put the package next to the files that use it. Save this as `editor/.mate.yaml`.

```yaml
packages:
  - neovim
```

In `editor/.config/nvim/init.lua`, enable line numbers.

```lua
vim.opt.number = true
```

## Preview all three machines

From the repository root, use `--config` to select this file for one command.
The profiles have no detection rules, so select a machine explicitly.

```bash
mate --config "$PWD/mate.yaml" --profile personal profile
mate --config "$PWD/mate.yaml" --profile personal managed
mate --config "$PWD/mate.yaml" --profile work eval shell/.config/shell/settings#tmpl
mate --config "$PWD/mate.yaml" --profile server managed
```

| Profile | Rendered platform and role | Active targets |
|---------|----------------------------|----------------|
| `personal` | `linux`, `personal` | Shell settings and Neovim config |
| `work` | `darwin`, `work` | Shell settings and Neovim config |
| `server` | `linux`, `server` | Shell settings only |

Read the `ACTIVE` column in `mate managed`. It marks selected files with `*`
even though the list includes files from other profiles.

The server has no Neovim declaration from this source. Switching to that
profile leaves an existing installation in place. Review [extras](packages.md#commands)
before pruning and [orphans](concepts.md#orphans) before deleting files.

For daily use, add [detection rules](machines.md#how-detection-picks-one) or
pin the machine profile in the [local config](configuration.md#local-config).

## Extend the setup

- **An app writes its own preferences.** A tracked `settings.json#import`
  can copy local changes back to the repository. With [`#enc`](attributes.md#enc)
  too, the source stays encrypted. Keep independent settings in separate
  files. [Multiple targets](configuration.md#targets) still share one source.
- **The editor needs setup.** Put a [lifecycle script](scripts.md) in
  `editor/.matescripts/` to keep it with the editor profile selection.
  Use a [hook](hooks.md) when a particular file change should trigger a command.
- **A new machine needs credentials.** Review [bootstrap steps](new-machine.md)
  before cloning with `mate init`. They can run before the first deployment prompt.
