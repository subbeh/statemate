package cli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/util"
)

var initCmd = &cobra.Command{
	Use:   "init [repo]",
	Short: "Set up this machine from a repository, or start a new one",
	Long: `Clone a statemate repository and set up this machine from it, or start a new
repository in the current directory.

With a repo, mate init clones it first. The repo is one of:

  alice                      https://github.com/alice/dotfiles.git
  alice/cfg                  https://github.com/alice/cfg.git
  git@host:owner/repo.git    any git URL: https, ssh, file, or user@host:path
  /path/to/repo              a local path, starting with /, . or ~

A new machine has no credentials yet, so an SSH repo is cloned over HTTPS
first, and origin is switched to the SSH URL once the steps below have set up
a key that can reach it. If it cannot be reached, origin stays on HTTPS with a
warning. A repo that HTTPS cannot read without credentials is cloned from its
own URL, where git may ask for them. An existing clone of the same repo is used
as it is, without a pull.

In a clone, or run without a repo in a directory that has a mate.yaml, mate.yml
or mate.toml, mate init then:

  1. registers the directory as source_dir in the local config
     (~/.config/statemate/config.yaml), so mate works from any directory
  2. offers to pin a profile there when none is detected
  3. installs the packages under init: in mate.yaml
  4. runs the #init#before scripts
  5. writes the files under init:, such as the age key
  6. switches origin to the SSH URL
  7. runs the #init#after scripts
  8. offers to run mate apply

It can be run again at any time to repair a machine. Templates in init: and in
#init scripts read secrets straight from the password manager, logging in when
needed, because the secrets cache needs the age key.

In a directory without a config, it writes a commented mate.yaml (or
mate.toml), writes a README.md with setup instructions unless one exists, runs
git init unless the directory is already inside a git repository, and offers to
register the directory.

Without a terminal, mate init stops at the first question. --yes answers them
all: the default clone directory, registering, packages and scripts, and then
an apply that asks about nothing but conflicts. It pins no profile, and keeps
files under init: that already exist unless --force is given too.`,
	Example: `  mate init alice
  mate init --ssh alice
  mate init git@git.example.com:me/dotfiles.git --dir ~/src/dotfiles
  cd ~/dotfiles && mate init`,
	Args: cobra.MaximumNArgs(1),
	RunE: runInit,
}

var (
	initFormat string
	initDir    string
	initBranch string
	initSSH    bool
	initApply  bool
	initYes    bool
	initForce  bool
)

func init() {
	rootCmd.AddCommand(initCmd)
	initCmd.Flags().StringVar(&initFormat, "format", "", "config format of a new repository: yaml or toml")
	initCmd.Flags().StringVar(&initDir, "dir", "", "directory to clone into (default ~/dotfiles)")
	initCmd.Flags().StringVar(&initBranch, "branch", "", "branch to clone (default: the remote's default branch)")
	initCmd.Flags().BoolVar(&initSSH, "ssh", false, "use an SSH remote for the user[/repo] shorthand")
	initCmd.Flags().BoolVar(&initApply, "apply", false, "run mate apply at the end without asking")
	initCmd.Flags().BoolVarP(&initYes, "yes", "y", false, "answer yes to every prompt, but keep existing files and ask about conflicts")
	initCmd.Flags().BoolVarP(&initForce, "force", "f", false, "with --yes, also overwrite existing files under init:")
}

const defaultConfigYAML = `# Statemate configuration
# See: https://github.com/subbeh/statemate

# Source directories to manage
# Each directory's contents are deployed relative to target_base
# Example: sources: [nvim, zsh, git] will look for nvim/, zsh/, git/ in this directory
sources: []

# Default source for 'mate add' (optional)
# default_source: ""

# Default target for deployed files (default: $HOME)
target_base: "~"

# Profiles for machine-specific configuration
# profiles:
#   work:
#     detection:
#       hostname: "work-*"
#     packages:
#       - slack
#
#   personal:
#     detection:
#       hostname: ["macbook-*", "desktop-*"]

# Age encryption for sensitive files
# age:
#   identity: "~/.config/statemate/key.txt"
#   recipients:
#     - "age1..."

# Template variables
# variables:
#   email: "you@example.com"
#   editor: "nvim"

# Global packages (installed regardless of profile)
# packages:
#   - fd
#   - ripgrep

# Run by 'mate init' on a new machine, before the first apply
# init:
#   packages:
#     - bitwarden-cli
#   files:
#     - target: ~/.config/statemate/key.txt
#       content: '{{ bitwarden "statemate" "field" "age-key" }}'
`

const defaultConfigTOML = `# Statemate configuration
# See: https://github.com/subbeh/statemate

# Source directories to manage
# Each directory's contents are deployed relative to target_base
# Example: sources = ["nvim", "zsh", "git"] will look for nvim/, zsh/, git/ in this directory
sources = []

# Default source for 'mate add' (optional)
# default_source = ""

# Default target for deployed files (default: $HOME)
target_base = "~"

# Global packages (installed regardless of profile)
# packages = ["fd", "ripgrep"]

# Profiles for machine-specific configuration
# [profiles.work]
# packages = ["slack"]
# [profiles.work.detection]
# hostname = "work-*"

# [profiles.personal]
# [profiles.personal.detection]
# hostname = ["macbook-*", "desktop-*"]

# Age encryption for sensitive files
# [age]
# identity = "~/.config/statemate/key.txt"
# recipients = ["age1..."]

# Template variables
# [variables]
# email = "you@example.com"
# editor = "nvim"

# Run by 'mate init' on a new machine, before the first apply
# [init]
# packages = ["bitwarden-cli"]
# [[init.files]]
# target = "~/.config/statemate/key.txt"
# content = '{{ bitwarden "statemate" "field" "age-key" }}'
`

const defaultReadme = `# Dotfiles

Managed with [statemate](https://github.com/subbeh/statemate).

## Setup on a new machine

1. Install statemate:
   ` + "```" + `sh
   # Homebrew (macOS/Linux)
   brew install subbeh/tap/statemate

   # Arch Linux (AUR)
   paru -S statemate-bin    # or: yay -S statemate-bin
   ` + "```" + `

2. Clone this repository:
   ` + "```" + `sh
   git clone <your-repo-url> ~/dotfiles
   cd ~/dotfiles
   ` + "```" + `

3. Register and apply:
   ` + "```" + `sh
   mate init    # Register this directory
   mate apply   # Deploy configuration
   ` + "```" + `
`

func runInit(cmd *cobra.Command, args []string) error {
	var repo repoURL
	if len(args) > 0 {
		var err error
		if repo, err = enterClone(args[0]); err != nil {
			return err
		}
	} else if initDir != "" || initBranch != "" || initSSH {
		return fmt.Errorf("--dir, --branch and --ssh need a repository to clone")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	// The same names, in the same order, that every other command looks for.
	for _, name := range []string{"mate.yaml", "mate.yml", "mate.toml"} {
		if _, err := os.Stat(name); err == nil {
			return bootstrapMachine(cmd, repo, cwd, name)
		}
	}

	if err := scaffoldRepo(cwd); err != nil {
		return err
	}
	return switchRemote(repo, cwd, initYes)
}

// enterClone clones the repository arg names and makes it the current directory.
func enterClone(arg string) (repoURL, error) {
	repo, err := parseRepo(arg, initSSH)
	if err != nil {
		return repo, err
	}

	dir := cmp.Or(util.ShortenPath(initDir), "~/dotfiles")
	if !initYes {
		fmt.Printf("Clone to [%s]: ", dir)
		line, err := util.ReadLine()
		if err != nil {
			fmt.Println()
			return repo, promptErr(err)
		}
		dir = cmp.Or(strings.TrimSpace(line), dir)
	}
	if dir, err = util.AbsPath(dir); err != nil {
		return repo, err
	}

	if err := cloneRepo(repo, initBranch, dir); err != nil {
		return repo, err
	}
	return repo, os.Chdir(dir)
}

func scaffoldRepo(cwd string) error {
	format := initFormat
	if format == "" && initYes {
		format = "yaml"
	}
	if format == "" {
		fmt.Print("Config format [yaml/toml] (default: yaml): ")
		input, err := util.ReadLine()
		if err != nil {
			fmt.Println()
			return promptErr(err)
		}
		format = strings.TrimSpace(strings.ToLower(input))
		if format == "" {
			format = "yaml"
		}
	}

	var configPath, content string
	switch format {
	case "yaml", "yml":
		configPath = "mate.yaml"
		content = defaultConfigYAML
	case "toml":
		configPath = "mate.toml"
		content = defaultConfigTOML
	default:
		return fmt.Errorf("unknown format %q, use yaml or toml", format)
	}

	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}

	fmt.Printf("Created %s\n", filepath.Join(cwd, configPath))

	// init is often run in a repository that already has a README of its own,
	// so never replace one.
	if _, err := os.Stat("README.md"); err == nil {
		fmt.Printf("Kept existing %s\n", filepath.Join(cwd, "README.md"))
	} else {
		if err := os.WriteFile("README.md", []byte(defaultReadme), 0644); err != nil {
			return fmt.Errorf("writing README: %w", err)
		}
		fmt.Printf("Created %s\n", filepath.Join(cwd, "README.md"))
	}

	if err := initGitRepo(); err != nil {
		return err
	}

	if _, err := registerSourceDir(cwd); err != nil {
		return err
	}

	fmt.Println("\n" + bold("Next steps:"))
	fmt.Printf("  1. Create a source directory and list it in %s:\n", configPath)
	fmt.Println("       mkdir zsh      and set      sources: [zsh]")
	fmt.Println("  2. Add files: mate add ~/.zshrc")
	fmt.Println("  3. Check status: mate status")
	fmt.Println("  4. Apply changes: mate apply")

	return nil
}

// registerSourceDir offers to make cwd the registered repository, and reports
// whether it is.
func registerSourceDir(cwd string) (bool, error) {
	// Ask the local config directly: resolving the source dir the way other
	// commands do falls back to the current directory when nothing is
	// registered, which always equals cwd here and so hid the prompt on exactly
	// the machines that needed it.
	existingSourceDir := config.LocalSourceDir()
	if existingSourceDir == cwd {
		return true, nil
	}

	prompt, defaultYes := "\nRegister this directory as your dotfiles location? [Y/n]: ", true
	if existingSourceDir != "" {
		fmt.Printf("\nLocal config already points to: %s\n", util.ShortenPath(existingSourceDir))
		prompt, defaultYes = "Update to this directory instead? [y/N]: ", false
	}
	ok, err := initConfirm(prompt, defaultYes)
	if err != nil || !ok {
		return false, err
	}
	if err := config.SaveLocalSourceDir(cwd); err != nil {
		return false, fmt.Errorf("saving local config: %w", err)
	}
	fmt.Printf("Saved to %s\n", util.ShortenPath(config.LocalConfigPath()))
	return true, nil
}

func initGitRepo() error {
	cmd := util.Command("git", "rev-parse", "--is-inside-work-tree")
	if err := cmd.Run(); err == nil {
		return nil
	}

	cmd = util.Command("git", "init")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("initializing git repository: %w", err)
	}
	fmt.Println("Initialized git repository")
	return nil
}
