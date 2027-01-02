# Statemate

Keep dotfiles, packages and setup scripts for Linux and macOS in one Git
repository. Statemate's command-line tool, `mate`, uses profiles to choose what
belongs on each machine and shows you which files changed on either side.

[Documentation](https://subbeh.github.io/statemate/) ·
[Track your first file](docs/getting-started.md) ·
[Set up another machine](docs/new-machine.md) ·
[Compare tools](docs/comparison.md)

## See what changed

Suppose you edited your shell configuration in Git and an app rewrote its
settings on your laptop. Here's how to read an example `mate status` report.

```text
  TARGET                         SOURCE
~ ~/.zshrc                       zsh
! ~/.gitconfig                   git
< ~/.config/editor/settings.json editor
```

- **`~`** The repository has an update for your shell. Review it with `mate diff`.
- **`!`** Your local Git configuration differs unexpectedly. Compare both copies
  before choosing which to keep.
- **`<`** You marked the editor settings with [`#import`](docs/attributes.md#import).
  The local edit will flow back into the repository on the next apply.

## Installation

Choose one installation method.

| Method | Command or download |
|--------|---------------------|
| Homebrew on macOS or Linux | `brew install subbeh/tap/statemate` |
| Arch Linux (AUR) | `yay -S statemate-bin` or `paru -S statemate-bin` |
| Go 1.26+ | `go install github.com/subbeh/statemate/cmd/mate@latest` |
| Prebuilt binary | Extract `mate` from the [release archive](https://github.com/subbeh/statemate/releases/latest) for your OS and architecture into a directory on your `PATH`. |

## Try it with one file

Start in a new directory. Choose YAML in `mate init` and register the repository.
If you already use Statemate, keep your current registration and follow the
[guide to adding files](docs/commands/mate_add.md).

```bash
mkdir ~/dotfiles && cd ~/dotfiles && mate init
```

Check that `mate config source-dir` points to the new repository.
Create a directory called `demo` with `mkdir demo`. In the generated `mate.yaml`,
replace `sources: []` with this line.

```yaml
sources: [demo]
```

Create a sample file and copy it into the repository. Stop if the sample
directory already exists.

```bash
mkdir ~/.mate-demo && echo 'theme=light' > ~/.mate-demo/config
mate add --source demo ~/.mate-demo/config
mate status
mate diff
```

The two copies match, so expect `Everything is up to date` and `No changes`.
[Record the first version and preview an edit](docs/getting-started.md#the-apply-cycle).

## Build your setup

[See how two laptops and a server share one repository](docs/machine-config.md).


- [Profiles](docs/machines.md) and [templates](docs/templates.md) let you share
  a Git configuration while changing the email address on your work laptop.
- [Encryption](docs/encryption.md) protects private files in Git.
  [Secrets](docs/secrets.md) let templates use values from a password manager.
- Keep [packages](docs/packages.md), [scripts](docs/scripts.md) and
  [hooks](docs/hooks.md) alongside each tool's configuration.
- Explore the author's [dotfiles](https://github.com/subbeh/dotfiles), the
  [command reference](docs/commands/mate.md) or [shell completions](docs/tips.md#completion).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). In short: `make test` and `make lint` must
pass, user-visible changes need a CHANGELOG entry, and `make docs` regenerates the
command reference when help text changes.

## License

MIT
