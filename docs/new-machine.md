# Setting Up a New Machine

With statemate, a new machine needs the `mate` binary and one command:

```bash
brew install subbeh/tap/statemate          # or yay/paru -S statemate-bin
mate init alice                            # github.com/alice/dotfiles
```

`mate init` clones the repository, sets up what it needs to be applied, such as
your age key, and offers to run the first `mate apply`.

## What `mate init` does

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

A repository without `init:` or `#init` scripts skips those steps. Only run it on
a repository you trust: like every other command, it runs the commands the config's
templates and profile detection contain.

Every step asks first, and the whole command can be run again: it uses the clone
that is there without pulling, and asks before it replaces a file. Run it without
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

The same without `init:`, if `mate init` does not fit or you want to see each step:

```bash
# 1. Install mate
brew install subbeh/tap/statemate          # or yay/paru -S statemate-bin

# 2. Restore the age key (skip if you don't use encryption)
mkdir -p ~/.config/statemate
bw login
bw get item statemate | jq -r '.fields[] | select(.name=="age-key").value' \
  > ~/.config/statemate/key.txt
chmod 600 ~/.config/statemate/key.txt

# 3. Clone the repository
git clone https://github.com/you/dotfiles.git ~/dotfiles
cd ~/dotfiles

# 4. Register it. This offers to apply; answer no to check first
mate init

# 5. Fetch secrets, check, then apply
mate profile
mate secrets update          # skip if no template uses a secret
mate status
mate apply
```

`mate status` only reads the secrets cache, so fetching first matters when a
source's `.mate.yaml` uses a secret, which would otherwise fail to render.
`mate apply` fetches missing secrets itself.

Step 2 assumes the key is stored as a custom field `age-key` on a Bitwarden
item called `statemate`, as suggested in [Encryption](encryption.md). Adapt it
to wherever you keep yours.

## Check the profile first

`mate profile` should name the profile you expect for this machine. If none
matches, `#profile:` files are not filtered and every variant is deployed (see
[Different Machines](machines.md)). Fix the detection rules, or pin the profile
for this machine in the local config:

```yaml
# ~/.config/statemate/config.yaml (written by mate init)
source_dir: "~/dotfiles"
profile: work
```

## What the first apply does

The first `mate apply` on a new machine is the biggest it will ever be:

1. **Secrets** referenced by templates are fetched from your password manager.
   You are asked for your Bitwarden master password if that vault is locked.
2. **Conflicts** are asked about. Any target that already exists with different
   content, such as the default `~/.zshrc` the OS ships, is one, because there is
   no record of which side is newer. Answer `[d]` to compare and `[o]` to
   overwrite.
3. **`#before` scripts** marked `#once` run, each confirmed first, and then the
   **files** are written.
4. **Packages** missing on this machine are offered for install, one
   confirmation per package manager.
5. **Hooks** triggered by the written files run.
6. **`#after` scripts** marked `#once` run, such as changing the login shell or
   installing editor plugins.

`mate apply --dry-run` shows all of it beforehand, and `mate scripts list` shows
the scripts that are still pending.

Every `#once` script is recorded in this machine's state database, so it is not
offered again. Answering `[s]kip` marks one as done without running it.

## `--force` in scripts

`mate apply --force` answers every prompt with yes: it **overwrites every
conflicting file without a backup**, runs every pending script and hook, and
installs every missing package. That suits a machine with nothing on it worth
keeping. On a machine you have used, run a plain `mate apply` and answer the
prompts.

Without a terminal, for example in CI or under `ssh host 'mate apply'`, the
apply stops at its confirmation of the pending file changes. Pass `--noconfirm`
to skip it; scripts, hooks and package installs are then skipped with a warning,
and conflicts are left alone and fail the apply at the end. Pass `--force` or `--no-scripts` to decide
explicitly.
