# Setting Up a New Machine

Start with a repository you trust. Before you run `mate init`, review the
profile detection commands, templates, [`init:` settings](configuration.md#init)
and [`#init` scripts](scripts.md#init). Setup can run commands, install packages
and write credentials **before** it offers to apply your dotfiles.

For example, replace `alice` with your GitHub username if your repository is
called `dotfiles`. You can also pass a [Git URL](commands/mate_init.md).

```bash
brew install subbeh/tap/statemate          # or yay/paru -S statemate-bin
mate init alice                            # github.com/alice/dotfiles
```

To preview the first deployment, answer **no** when asked to apply. Then
[check the profile](#check-the-profile-first) and inspect the pending changes.
Declining leaves the setup steps already completed in place.

### Use a different repository name

A bare username selects the GitHub repository named `dotfiles`. To clone
`alice/machine-config` into `~/cfg`, use this command instead.

```bash
mate init alice/machine-config --dir ~/cfg
```

The repository name and local path are independent. Without `--dir` the
suggested directory is still `~/dotfiles`.

## What `mate init` does

Declining registration skips profile pinning. Setup can still install
packages, run scripts and write credentials.

| Step | |
|------|-|
| Clone | To `~/dotfiles`, or the directory you answer. Without credentials this works over HTTPS for a public repository |
| Register | Writes `source_dir` to the [local config](configuration.md#local-config), so `mate` works from any directory |
| Profile | Offers to pin one, when the config has profiles and none matches this machine |
| Packages | Installs what [`init:`](configuration.md#init) lists, such as the Bitwarden CLI |
| `#init#before` scripts | Run the [scripts](scripts.md#init) that provide credentials |
| Files | Writes the credential files `init:` lists, such as the age key and an SSH key |
| SSH remote | Switches the clone from HTTPS to its SSH URL, if that is what you asked for |
| `#init#after` scripts | Run what is left to do before the first apply |
| Apply | Offers to run `mate apply` |

A repository without `init:` or `#init` scripts skips those steps. You can run
the command again. It reuses the clone without pulling. Run it without
a repository, as `cd ~/dotfiles && mate init`, after cloning by hand or to repair
a machine.

### Telling it what to set up

```yaml
# mate.yaml
init:
  packages:
    - bitwarden-cli
  files:
    - target: ~/.config/statemate/key.txt
      content: '{{ bitwarden "statemate" "field" "age-key" }}'
    - target: ~/.ssh/id_ed25519
      content: '{{ bitwarden "github-ssh-key" "ssh" "private" }}'
```

This assumes the key is stored as a custom field `age-key` on a Bitwarden item
called `statemate`, as suggested in [Encryption](encryption.md). You are asked to
log in to Bitwarden when the first secret is needed, and the vault stays unlocked
for the apply. Anything a file cannot express goes in an
[`#init` script](scripts.md#init).

### Ending up with an SSH remote

```bash
mate init --ssh alice                           # git@github.com:alice/dotfiles.git
mate init git@git.example.com:alice/cfg.git     # any other host
```

A new machine has no SSH key yet, so `mate init` clones over HTTPS and switches
`origin` to the SSH URL once the key is in place. If the SSH URL cannot be reached
by then, `origin` stays on HTTPS, with a warning that has the command to switch it
later. That is common when the key is selected in an `~/.ssh/config` that the
first apply deploys: run `mate init` again afterwards.

A **private** repository cannot be read before there are credentials. `mate init`
then runs a plain `git clone` of the URL you gave, which can ask for them.

### Unattended

`mate init --yes alice` answers every question: it clones to `~/dotfiles` or
`--dir`, registers it, installs packages, runs scripts and applies. It does not
pin a profile, keeps files that `init:` lists and already exist unless you add
`--force`, and still asks about a target that conflicts. Without a terminal, such
a target is left alone and `mate init` fails at the end, naming it; having to log
in to Bitwarden stops `mate init`.

## By hand

To skip bootstrap, [install the binary](getting-started.md#install) and clone
your repository yourself. Replace `you` with your GitHub username.

```bash
git clone https://github.com/you/dotfiles.git ~/dotfiles
```

Review the clone before using it. In the [local config](configuration.md#local-config),
set `source_dir: "~/dotfiles"`. Running `mate init` in a clone would still run
the configured bootstrap steps.

If the repository uses an [age identity](encryption.md#3-back-up-the-private-key),
restore your backup to the configured path, unless a key is already there. For a key
kept in the custom field `age-key` of a Bitwarden item called `statemate`:

```bash
mkdir -p ~/.config/statemate
bw login
bw get item statemate | jq -r '.fields[] | select(.name=="age-key").value' \
  > ~/.config/statemate/key.txt
chmod 600 ~/.config/statemate/key.txt
```

If you use `identity_command`, check that the password manager is available instead.

## Check the profile first

Run `mate profile` and check the active profile and its sources. If the repository
uses profiles but none is active, all `#profile:` variants are eligible and variants
for the same target conflict. Fix the [detection rules](machines.md) or pin the
profile for this machine in the local config.

```yaml
# ~/.config/statemate/config.yaml (written by mate init)
source_dir: "~/dotfiles"
profile: work
```

Once the sources look right, preview the deployment in a private terminal.
Diffs can contain sensitive values.

```bash
mate secrets update       # skip if no template uses a secret
mate status               # list pending file changes
mate diff ~/.zshrc        # inspect one target, or omit the path for all
mate apply --dry-run -l   # preview the run, including hook steps
```

`mate status` reads the secrets cache. Fetching first matters when a source's
`.mate.yaml` needs a secret to render. A full `mate apply` fetches missing
secrets itself.

## What the first apply does

When the preview looks right, run `mate apply`. The
[order of an apply](concepts.md#the-order-of-an-apply) matters when a script creates
files or a package provides a command for a hook.

1. **Missing secrets** referenced by templates are fetched from your password manager.
   You are asked for your Bitwarden master password if that vault is locked.
2. **Conflicts** are asked about. Any target that already exists with different
   content, such as the default `~/.zshrc` the OS ships, is one, because there is
   no record of which side is newer. Answer `[d]` to compare and `[o]` to
   overwrite.
3. **`#before` scripts** marked `#once` run, asking unless marked `#noconfirm`, and
   then the **files** are written.
4. **Packages** missing on this machine are offered for install, one
   confirmation per package manager.
5. **Hooks** triggered by the written files run.
6. **`#after` scripts** marked `#once` run, such as changing the login shell or
   installing editor plugins.

`mate scripts list` shows the scripts that are still pending.

Every `#once` script is recorded in this machine's state database, so it is not
offered again. Answering `[s]kip` marks one as done without running it.

## `--force` in scripts

`mate apply --force` answers every prompt with yes: it **overwrites every conflicting
file without a backup**, can replace targets unreadable even with sudo, runs every
pending script and hook, and installs every missing package. That suits a machine with
nothing on it worth keeping. On a machine you have used, run a plain `mate apply` and
answer the prompts.

Without a terminal, pending file changes that require confirmation stop
the run. `--noconfirm` lets the file changes proceed, including imports.
Unresolved conflicts are left in place and cause the run to fail at the end.

**Scripts marked `#noconfirm` and hooks with `confirm: false` can still run.**
Steps that need a prompt, including package installs, are skipped with a
warning. Add `--no-scripts` to skip scripts and hooks explicitly.
