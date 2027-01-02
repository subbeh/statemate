# One repository for your machine configuration

Manage dotfiles, install tools and run setup scripts across Linux and macOS.
Use Statemate profiles to choose what belongs on each machine. Preview
changes with `mate` and decide which local edits to keep.

**[Track your first file →](getting-started.md)**

**[Set up another machine →](new-machine.md)**

## Which copy changed?

```text
$ mate status
  TARGET               SOURCE
! ~/.mate-demo/config  demo
```

The `!` means there's a conflict. For example, you might have two different
copies before Statemate has recorded the first version. Run `mate diff` to
compare the file on this machine with the copy in the repository.

```diff
-theme=light
+theme=dark
```

Here the local file uses the light theme. The repository proposes dark.
During an interactive apply, you can keep the local edit by importing it,
overwrite it with the repository version, or skip the file while you decide.

## Start here

**[Two laptops and a server](machine-config.md)** shows how to share a shell
configuration across all three while keeping desktop tools off the server.


| Guide | What you'll learn |
|-------|-------------------|
| [Getting Started](getting-started.md) | Install `mate`, track a sample file and preview an edit |
| [Concepts](concepts.md) | How sources map to targets and how Statemate detects changes |
| [Comparison](comparison.md) | How Statemate differs from chezmoi, yadm, GNU Stow and Dotbot |

## How-to guides

| Guide | Contents |
|-------|----------|
| [Organising Your Repository](repository-layout.md) | A layout that scales: one source per tool, packages and scripts alongside |
| [Different Machines](machines.md) | Profiles, per-machine files, and templates |
| [Encryption and Secrets](encryption.md) | Creating an age key or using gpg, encrypting files, Bitwarden secrets |
| [Managing System Files](system-files.md) | `/etc`, ownership, sudo, and reloading services |
| [Setting Up a New Machine](new-machine.md) | One command with `mate init <repo>`, and the first apply |
| [Tips & Tricks](tips.md) | Neovim, tmux, git, shell, and status bar integration |
| [Troubleshooting](troubleshooting.md) | `mate doctor`, common errors, and surprises |

## Reference

| Reference | Contents |
|-----------|----------|
| [Configuration](configuration.md) | `mate.yaml`, `.mate.yaml`, profiles, local overrides |
| [File Attributes](attributes.md) | `#tmpl`, `#enc`, `#import`, `#perm:`, and the rest |
| [Templates](templates.md) | Variables and functions available when rendering |
| [Secrets](secrets.md) | Password manager references and the encrypted cache |
| [Scripts](scripts.md) | Lifecycle scripts, frequency, timing |
| [Hooks](hooks.md) | Commands run when files matching a pattern change |
| [Packages](packages.md) | System packages, uv tools, npm globals and cargo installs |
| [Command Reference](commands/mate.md) | Every command and flag |

## Quick reference

```bash
mate init                  # create or register a repository
mate init <repo>           # set up this machine from a repository
mate add ~/.zshrc          # bring a file under management
mate edit ~/.zshrc         # edit its source
mate status                # what would change
mate diff                  # how it would change
mate apply                 # review and apply changes
mate doctor                # check the setup
```

Status markers, as shown by `mate status`:

| Marker | `--short` | Meaning |
|--------|-----------|---------|
| `+` | `+N` | new: the target does not exist yet |
| `~` | `~N` | modified: the source changed since the last apply |
| `!` | `!N` | conflict: the target changed unexpectedly |
| `<` | `<N` | will be imported into the source (see [`#import`](attributes.md#import)) |
| | `?N` | orphaned: tracked, but no longer in any source |
| | `*N` | pending scripts |
| | `sN` | secrets needing a fetch |
