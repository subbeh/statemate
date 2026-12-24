package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/util"
)

// newEnv resolves the Env from the command's --config and --profile flags.
func newEnv(cmd *cobra.Command, opts ...config.LoadOption) (*plan.Env, error) {
	cfgPath, _ := cmd.Flags().GetString("config")
	profileName, _ := cmd.Flags().GetString("profile")
	return plan.NewEnv(cfgPath, profileName, opts...)
}

// loadConfig resolves the config and profile like newEnv, for commands that also
// have to work when a var_files file cannot be decrypted.
func loadConfig(cmd *cobra.Command) (*config.Config, string, error) {
	cfgPath, _ := cmd.Flags().GetString("config")
	profileName, _ := cmd.Flags().GetString("profile")
	return plan.LoadConfig(cfgPath, profileName)
}

// printConflicts lists the targets that more than one source deploys, headed
// by label.
func printConflicts(tree *source.Tree, label string) {
	fmt.Fprintf(os.Stderr, "%s conflicting targets detected\n", label)
	for _, c := range tree.Conflicts {
		fmt.Fprintf(os.Stderr, "  %s defined in:\n", util.ShortenPath(c.TargetPath))
		for _, s := range c.Sources {
			fmt.Fprintf(os.Stderr, "    - %s\n", util.ShortenPath(s))
		}
	}
}
