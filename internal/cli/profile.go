package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/profile"
)

var profileCmd = &cobra.Command{
	Use:   "profile",
	Short: "Show active profile",
	Long: `Show the active profile, how it was chosen, and the sources it resolves to.

The profile is chosen by the first of: --profile, 'profile:' in the local
config or mate.yaml, $STATEMATE_PROFILE, and automatic detection.`,
	RunE: runProfile,
}

func init() {
	rootCmd.AddCommand(profileCmd)
	supportJSON(profileCmd)
}

// detectedBy names how the profile was chosen in --json, apart from the wording
// of the text output.
var detectedBy = map[string]string{
	profileFlagSource:      "flag",
	profile.SourceConfig:   "config",
	profile.SourceEnv:      "env",
	profile.SourceDetected: "detection",
}

const profileFlagSource = "--profile flag"

func runProfile(cmd *cobra.Command, args []string) error {
	cfgPath, _ := cmd.Flags().GetString("config")

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	profileFlag, _ := cmd.Flags().GetString("profile")

	var profileName string
	var source string

	// Same precedence as every other command (--profile, then profile.Detect),
	// so this reports the profile they actually use.
	if profileFlag != "" {
		profileName = profileFlag
		source = profileFlagSource
	} else {
		profileName, source = profile.DetectWithSource(cfg)
	}

	sources := profile.ResolveSources(cfg, profileName)
	sort.Strings(sources)

	if wantsJSON(cmd) {
		payload := profileJSON{
			Profile:    profileName,
			Chain:      []string{},
			DetectedBy: detectedBy[source],
			Sources:    cfg.ResolveSourcePaths(sources),
		}
		if profileName != "" {
			payload.Chain = profile.InheritanceChain(cfg, profileName)
		}
		return printJSON(payload)
	}

	if profileName != "" {
		chain := profile.InheritanceChain(cfg, profileName)
		fmt.Printf("Profile: %s\n", profileName)
		if ancestors := chain[:len(chain)-1]; len(ancestors) > 0 {
			fmt.Printf("Extends: %s\n", strings.Join(ancestors, ", "))
		}
		fmt.Printf("Source:  %s\n", source)
		if source == profile.SourceDetected {
			printDetectionReason(cfg, profileName)
		}
	} else {
		fmt.Println("Profile: (none)")
		fmt.Println("Source:  no profile matched")

		if len(cfg.Profiles) > 0 {
			fmt.Println("\n" + bold("Configured profiles:"))
			for name := range cfg.Profiles {
				fmt.Printf("  - %s\n", name)
			}
		}
	}

	if len(sources) > 0 {
		fmt.Println("\n" + bold("Sources:"))
		for _, s := range sources {
			fmt.Printf("  - %s\n", s)
		}
	}

	return nil
}

func printDetectionReason(cfg *config.Config, profileName string) {
	p, ok := cfg.Profiles[profileName]
	if !ok || p.Detection == nil {
		return
	}

	fmt.Println("\n" + bold("Matched because:"))
	d := p.Detection

	hostname, _ := os.Hostname()
	username := os.Getenv("USER")
	if username == "" {
		username = os.Getenv("USERNAME")
	}

	if d.Hostname != nil {
		fmt.Printf("  hostname: %s matches %v\n", hostname, d.Hostname)
	}
	if d.User != nil {
		fmt.Printf("  user: %s matches %v\n", username, d.User)
	}
	if d.OS != "" {
		fmt.Printf("  os: %s\n", d.OS)
	}
	if d.Arch != "" {
		fmt.Printf("  arch: %s\n", d.Arch)
	}
	if d.Command != "" {
		fmt.Printf("  command: %s (exit 0)\n", d.Command)
	}
}
