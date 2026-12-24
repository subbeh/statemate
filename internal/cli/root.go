package cli

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/secrets"
)

var version = "dev"

// bold marks section headers. Like every color, it is dropped when stdout is
// not a terminal, NO_COLOR is set, or --no-color is passed.
var bold = color.New(color.Bold).SprintFunc()

var rootCmd = &cobra.Command{
	Use:     "mate",
	Version: version,
	Short:   "Statemate - system configuration management",
	Long: `Statemate manages your dotfiles, system configuration, and packages declaratively.

Features:
  - Multi-directory source management, one directory per application
  - Profile-based configuration with auto-detection
  - Template rendering with Go text/template
  - Age or gpg encryption for sensitive files
  - Declarative package management (brew, pacman, the AUR via yay or paru, apt, dnf, uv tools, npm globals, and cargo installs)
  - System file management with permission control

Use "mate [command] --help" for more information about a command.`,
	// By the time this runs, flags and arguments have been parsed and validated,
	// so any later error is a runtime one -- no config, a conflict, a broken hook
	// -- and the usage block would only bury it. Flag and argument errors happen
	// earlier and still print the usage.
	//
	// Runtime errors are printed by Execute rather than cobra, so they can be
	// shortened first.
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		cmd.SilenceErrors = true
		if noColor, _ := cmd.Flags().GetBool("no-color"); noColor {
			color.NoColor = true
		}
		if err := checkJSON(cmd); err != nil {
			return err
		}
		return openLog(cmd)
	},
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version information",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Printf("mate version %s\n", version)
	},
}

func SetVersion(v string) {
	version = v
	rootCmd.Version = v
}

func Execute() error {
	// A command that only groups others prints its help without running
	// PersistentPreRunE, so --json is rejected here.
	var groupErr error
	help := rootCmd.HelpFunc()
	rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if asked, _ := cmd.Flags().GetBool("help"); !asked && !cmd.Runnable() {
			if groupErr = checkJSON(cmd); groupErr != nil {
				return
			}
		}
		help(cmd, args)
	})
	defer rootCmd.SetHelpFunc(help)

	cmd, err := rootCmd.ExecuteC()
	if groupErr != nil {
		err, cmd.SilenceErrors = groupErr, true
	}
	if err != nil && cmd.SilenceErrors {
		slog.Error("failed", "err", err)
		cmd.PrintErrln(color.RedString("Error:"), errorMessage(err))
	}
	if err := auditLog.save(); err != nil {
		cmd.PrintErrln(color.YellowString("Warning:"), "recording audit log:", err)
	}
	return err
}

// errorMessage shortens errors whose wrapping only buries the fix. A missing
// secret is reported from deep inside template rendering, behind the file, the
// template line and the function call, when all that matters is which secret it
// is and that 'mate secrets update' caches it. A missing identity likewise only needs
// its own message.
func errorMessage(err error) string {
	var notCached *secrets.NotCachedError
	if errors.As(err, &notCached) {
		return notCached.Error()
	}
	if errors.Is(err, secrets.ErrNoIdentity) {
		return secrets.ErrNoIdentity.Error()
	}
	return err.Error()
}

func RootCmd() *cobra.Command {
	return rootCmd
}

func init() {
	rootCmd.PersistentFlags().StringP("config", "c", "", "config file (default: mate.yaml in $STATEMATE_DIR if set, else in the local config's source_dir, else in the current directory)")
	rootCmd.PersistentFlags().StringP("profile", "p", "", "override auto-detected profile")
	rootCmd.PersistentFlags().CountP("verbose", "v", "print log records to stderr: -v for info (what changed), -vv for debug")
	rootCmd.PersistentFlags().Bool("no-color", false, "disable colored output (also off when stdout is not a terminal or NO_COLOR is set)")
	rootCmd.PersistentFlags().Bool("json", false, "print JSON instead of text (status, managed, packages list, scripts list and profile only)")
	rootCmd.PersistentFlags().String("log-file", "", "append a log of what mate changes to this file, and at debug what it decides and runs (also STATEMATE_LOG_FILE, or log_file in the config)")
	rootCmd.PersistentFlags().String("log-level", "", "log level: debug, info, warn or error (default info; also STATEMATE_LOG_LEVEL, or log_level in the config)")
	rootCmd.AddCommand(versionCmd)
	// --version (which the Homebrew formula test runs) prints exactly what
	// `mate version` does.
	rootCmd.SetVersionTemplate("mate version {{.Version}}\n")

	_ = rootCmd.RegisterFlagCompletionFunc("profile", completeProfiles)
}
