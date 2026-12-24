package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/secrets"
)

var secretsCmd = &cobra.Command{
	Use:   "secrets",
	Short: "Manage secrets",
	Long:  "Update and inspect the secrets referenced in templates, scripts and hooks",
	// Runnable with NoArgs so a removed subcommand such as 'fetch' fails instead of printing help and exiting 0.
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
}

var secretsUpdateCmd = &cobra.Command{
	Use:   "update [pattern]",
	Short: "Update the secrets cache from providers",
	Long: `Find every secret reference in templates, scripts and hooks, fetch the values
from Bitwarden, 1Password, KeePassXC or the command that a reference names, and
store them in the encrypted cache.

Every reference is fetched again, not only missing ones. With a pattern, only
the item or command with exactly that name is fetched, or every one that starts
with a prefix ending in '*'.

When some references are not in the vault, or their command fails, mate names
them all and fails. The other secrets are cached, and a failed one keeps the
value it had.

Needs an age or gpg key to encrypt the cache with. Bitwarden references also need
the bw CLI, logged in. A locked Bitwarden vault is unlocked for you. 1Password
references need the op CLI, and KeePassXC ones keepassxc-cli and
keepassxc.database in the config.`,
	Example: `  mate secrets update
  mate secrets update 'github*'`,
	Args: cobra.MaximumNArgs(1),
	RunE: runSecretsUpdate,
}

var secretsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List referenced secrets and cache status",
	Long:  "List every secret reference found in templates, scripts and hooks, with whether the cache holds it.",
	RunE:  runSecretsList,
}

var secretsStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show secrets that need fetching",
	Long:  "List the secret references the cache does not hold yet. 'mate apply' fetches these before deploying.",
	RunE:  runSecretsStatus,
}

func init() {
	rootCmd.AddCommand(secretsCmd)
	secretsCmd.AddCommand(secretsUpdateCmd)
	secretsCmd.AddCommand(secretsListCmd)
	secretsCmd.AddCommand(secretsStatusCmd)
}

func runSecretsUpdate(cmd *cobra.Command, args []string) error {
	mgr, items, err := setupSecrets(cmd)
	if err != nil {
		return err
	}

	if len(items) == 0 {
		fmt.Println("No secrets referenced in templates")
		return nil
	}

	var pattern string
	if len(args) > 0 {
		pattern = args[0]
	}

	if pattern != "" {
		var filtered []secrets.FetchItem
		for _, item := range items {
			if matchSecretsPattern(item.Item, pattern) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}

	fmt.Printf("Fetching %d secrets...\n", len(items))

	green := color.New(color.FgGreen).SprintFunc()
	dim := color.New(color.Faint).SprintFunc()
	mgr.SetProgress(func(key secrets.CacheKey, changed bool) {
		if changed {
			fmt.Printf("  %s %s\n", green("✓"), key.Label())
		} else {
			fmt.Printf("  %s %s\n", dim("·"), key.Label())
		}
	})

	result, err := mgr.Fetch(items)
	if result != nil {
		fmt.Printf("Fetched %d secrets (%d changed, %d unchanged)\n",
			result.Total, result.Changed, result.Unchanged)
	}
	return err
}

func runSecretsList(cmd *cobra.Command, args []string) error {
	mgr, items, err := setupSecrets(cmd)
	if err != nil {
		return err
	}

	if len(items) == 0 {
		fmt.Println("No secrets referenced in templates")
		return nil
	}

	if _, err := mgr.Missing(items); err != nil {
		return err
	}
	cached := mgr.ListCached()

	cyan := color.New(color.FgCyan).SprintFunc()
	green := color.New(color.FgGreen).SprintFunc()
	yellow := color.New(color.FgYellow).SprintFunc()

	maxItem := len("ITEM")
	maxType := len("TYPE")
	maxField := len("FIELD")
	for _, item := range items {
		if len(item.Item) > maxItem {
			maxItem = len(item.Item)
		}
		if len(item.Type) > maxType {
			maxType = len(item.Type)
		}
		if len(item.Field) > maxField {
			maxField = len(item.Field)
		}
	}

	fmt.Printf("%-*s  %-*s  %-*s  %-16s  %s\n", maxItem, "ITEM", maxType, "TYPE", maxField, "FIELD", "LAST FETCHED", "STATUS")
	for _, item := range items {
		fetched := "-"
		var status string
		if cached != nil {
			if cv, ok := cached[item.Key.String()]; ok {
				fetched = cv.FetchedAt.Format("2006-01-02 15:04")
				status = green("cached")
			} else {
				status = yellow("missing")
			}
		} else {
			status = cyan("no cache")
		}

		fmt.Printf("%-*s  %-*s  %-*s  %-16s  %s\n", maxItem, item.Item, maxType, item.Type, maxField, item.Field, fetched, status)
	}

	return nil
}

func runSecretsStatus(cmd *cobra.Command, args []string) error {
	mgr, items, err := setupSecrets(cmd)
	if err != nil {
		return err
	}

	if len(items) == 0 {
		fmt.Println("No secrets referenced in templates")
		return nil
	}

	missing, err := mgr.Missing(items)
	if err != nil {
		return err
	}

	if len(missing) == 0 {
		fmt.Println(color.GreenString("All secrets are cached"))
		return nil
	}

	fmt.Println(bold("Secrets needing fetch:"))
	for _, item := range missing {
		fmt.Printf("  %s\n", item.Key.Label())
	}
	fmt.Printf("\nRun 'mate secrets update' to fetch %d secrets\n", len(missing))

	return nil
}

func setupSecrets(cmd *cobra.Command) (*secrets.Manager, []secrets.FetchItem, error) {
	env, err := newEnv(cmd)
	if err != nil {
		return nil, nil, err
	}
	if env.Secrets == nil {
		return nil, nil, fmt.Errorf("cannot tell where the secrets cache is (set secrets_cache or $HOME)")
	}

	refs := env.References(plan.Scope{})
	for _, err := range refs.Skipped {
		fmt.Fprintf(os.Stderr, "%s not looking for secrets in %v\n", color.YellowString("Warning:"), err)
	}
	return env.Secrets, refs.Items, nil
}

func matchSecretsPattern(item, pattern string) bool {
	if strings.HasSuffix(pattern, "*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return strings.HasPrefix(item, prefix)
	}
	return item == pattern
}
