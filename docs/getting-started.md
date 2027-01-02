# Getting Started

Track a sample file, preview a change and learn which copy to edit.
You'll need Git and a terminal on Linux or macOS. Already have a Statemate
repository? [Set up another machine](new-machine.md) instead.

## Install

Choose one installation method.

| Method | Command or download |
|--------|---------------------|
| Homebrew on macOS or Linux | `brew install subbeh/tap/statemate` |
| Arch Linux (AUR) | `yay -S statemate-bin` or `paru -S statemate-bin` |
| Go 1.26+ | `go install github.com/subbeh/statemate/cmd/mate@latest` |
| Prebuilt binary | Extract `mate` from the [release archive](https://github.com/subbeh/statemate/releases/latest) for your OS and architecture into a directory on your `PATH`. |

The binary is called `mate`. Check it with `mate version`.

## Create a repository

Statemate keeps your configuration in an ordinary git repository, usually
`~/dotfiles`:

```bash
mkdir ~/dotfiles && cd ~/dotfiles && mate init
```

`mate init` asks for a config format (press Enter for YAML), then:

- writes a commented `mate.yaml`
- writes a `README.md` with setup instructions, unless you already have one
- runs `git init`, unless the directory is already in a git repository
- offers to **register** the directory: answer `y`

```
Register this directory as your dotfiles location? [Y/n]: y
Saved to ~/.config/statemate/config.yaml
```

Registering writes `source_dir: "~/dotfiles"` to the
[local config](configuration.md#local-config), which is what lets every `mate`
command work from any directory. Before adding files, run `mate config source-dir` and check that
the result matches `pwd`. If it points elsewhere, check `STATEMATE_DIR` first.
It takes precedence over registration. If a repository was already registered,
the prompt to replace it defaults to no. A new configuration without profiles
normally shows `(none)` in `mate profile`.

## Create a source

A **source** is a directory in your repository. By default, its contents
mirror paths under your home directory. From `~/dotfiles`, run `mkdir demo`.
Open `mate.yaml` and replace `sources: []` with this line.

```yaml
sources: [demo]
```

## Add your first file

Create a sample configuration. Stop if the directory already exists so you
don't accidentally add a real file.

```bash
mkdir ~/.mate-demo && echo 'theme=light' > ~/.mate-demo/config
```

Copy it into the source and compare the two files.

```bash
mate add --source demo ~/.mate-demo/config
mate status
mate diff
```

`mate add` leaves the original file (the **target**) in place.

| Copy | Path |
|------|------|
| Source in Git | `~/dotfiles/demo/.mate-demo/config` |
| Target on this machine | `~/.mate-demo/config` |

Expect `Everything is up to date` and `No changes`. If you see other changes,
check `mate config source-dir` and `mate profile` before continuing.

## The apply cycle

Run `mate apply` once while the copies still match. This records the starting
version. If you edit one copy before this step, Statemate sees two different
files without a record of which changed and reports a conflict (`!`).

Now run `mate edit ~/.mate-demo/config`. It opens the **source** in your editor.
Change `theme=light` to `theme=dark`, save and close the editor.

```bash
mate status
mate diff
```

Look for `~` beside the target, meaning the source changed. In the diff,
the minus line shows the current target and the plus line shows the proposed
replacement.

```diff
-theme=light
+theme=dark
```

Run `mate apply` and confirm the change. Check that `cat ~/.mate-demo/config`
prints `theme=dark` and `mate status` reports everything is up to date.

`mate apply --dry-run` walks the whole run, including scripts and packages,
without writing anything, and `-l` lists every file written.

Before writing, apply lists the changes and asks to proceed. Answer `s` to pick
from a checklist instead: space toggles a change, Enter applies the checked ones.
The unchecked ones are skipped this time, along with the `#onchange` scripts and
hooks that match only them, and are offered again on the next apply.

If a deployed file was changed behind statemate's back, apply stops and asks what
to do:

```
Conflict: /home/you/.mate-demo/config
  Target has been modified since last apply
  [o]verwrite, [i]mport, [s]kip, [d]iff, [a]bort:
```

`[i]mport` copies the change back into the repository. See
[Concepts](concepts.md) for how statemate tells which side changed.

## Add your own files

When you're finished with the sample, `mate delete ~/.mate-demo/config`
removes **both copies** after confirmation. Remove the empty sample directories
and replace `demo` in your sources list with the tools you use.

For example, run `mkdir zsh` in the repository and set
`sources: [zsh]`. If you have a `~/.zshrc`, run
`mate add --source zsh ~/.zshrc`. Without `--source`, Statemate uses
[`default_source`](configuration.md#keys) or asks you to choose.
See [Organising Your Repository](repository-layout.md) for larger setups.

### Optional directory example

To add a whole directory, first create a second source with `mkdir nvim` and
set `sources: [zsh, nvim]`. This example copies hidden files and nested
directories too.

```bash
mate add ~/.config/nvim --source nvim
```

The directory structure stays relative to the target base: this puts the files
under `nvim/.config/nvim/` in your repository. `--for-profile`, `--encrypt`, and
`--template` apply to every added file. File permissions are copied and the
original files stay in place.

Files already managed by the selected source are left unchanged. If any file
belongs to a different active source, the command reports an error before
copying any files. Adding an individual managed file still reports an error.
File symlinks are copied as ordinary files containing the linked file's contents;
directory symlinks are skipped. Empty directories and configured source
directories are also skipped, so adding a parent of your source cannot copy it
into itself. Broken symlinks, unreadable files, and special files cause an error.
If reading or writing a file fails during copying, files already added remain
in the source; correct the error and run the command again.

## Set up a second machine

Create an empty private Git repository on your hosting service. In
`~/dotfiles`, stage the files you want to share. For the shell example, run
`git add mate.yaml zsh/.zshrc` and inspect `git diff --cached` for credentials
or machine-specific values. If you added Neovim, stage and review its files
too. Git leaves empty source directories out of a clone. [Protect secrets](encryption.md) before committing.

Once you've reviewed the changes, replace `YOUR-USER` with your GitHub
username or use your own remote URL.

```bash
git commit -m "Track shell configuration"
git remote add origin https://github.com/YOUR-USER/dotfiles.git
git push -u origin HEAD
```

On the other machine, follow [Setting Up a New Machine](new-machine.md)
to review bootstrap steps, select a profile and preview the first deployment.

## Next steps

- **Different files on different machines:** [Different Machines](machines.md)
- **Values that vary per machine:** [Templates](templates.md)
- **Private keys and tokens:** [Encryption and Secrets](encryption.md)
- **Install packages declaratively:** [Packages](packages.md)
- **Run something after applying:** [Scripts](scripts.md) and [Hooks](hooks.md)
- **Files under `/etc`:** [Managing System Files](system-files.md)
- **Editor, shell and status bar integration:** [Tips & Tricks](tips.md)
- **Something not working:** `mate doctor`, then [Troubleshooting](troubleshooting.md)
