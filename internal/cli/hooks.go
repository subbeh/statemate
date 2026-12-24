package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/tw"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/hooks"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/template"
)

var hooksCmd = &cobra.Command{
	Use:   "hooks",
	Short: "Manage hooks",
	Long: `List and run hooks.

A hook runs commands or scripts after files matching its patterns are written
by 'mate apply' or removed by 'mate clean', 'mate delete', or 'mate rename':

  hooks:
    systemd-reload:
      match: ["*.service", "*.timer"]
      do:
        - run: sudo systemctl daemon-reload

Each triggered hook runs once per command, however many files matched, after
packages and before #after scripts. Hooks are confirmed like scripts; --force
auto-confirms them and --no-scripts skips them.

Hooks declared in a source's .mate.yaml are named <source>/<name> and match
only that source's files. Patterns match target paths; source attributes such
as #tmpl and #perm:600 are ignored when included in a pattern.`,
}

var hooksListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all hooks",
	Long: `List every hook with where it is declared, its patterns, and its status.

SCOPE is 'repo' for mate.yaml, 'local' for the machine-local config, or the
source name. STATUS shows 'disabled' for a hook switched off with
'enabled: false', and 'n/a' when its profile is not active.`,
	Args: cobra.NoArgs,
	RunE: runHooksList,
}

var hooksRunCmd = &cobra.Command{
	Use:   "run <name>",
	Short: "Run a hook",
	Long: `Run a hook manually, ignoring its patterns.

There is no confirmation prompt, and no files triggered the run, so
STATEMATE_HOOK_FILES and .Files are empty. A successful run settles a hook that
mate apply left pending.`,
	Args:              cobra.ExactArgs(1),
	RunE:              runHooksRun,
	ValidArgsFunction: completeHooks,
}

func init() {
	rootCmd.AddCommand(hooksCmd)
	hooksCmd.AddCommand(hooksListCmd)
	hooksCmd.AddCommand(hooksRunCmd)

	hooksRunCmd.Flags().Bool("dry-run", false, "show what would be done without running")
}

// hookEnv is what the hooks subcommands share: the config, the active profile,
// every hook, and the files the profile manages.
type hookEnv struct {
	cfg          *config.Config
	profileName  string
	profileChain []string
	sourcePaths  []string
	set          hooks.Set
	files        []*source.Entry
	tmplCtx      *template.Context
}

func loadHookEnv(cmd *cobra.Command, opts ...config.LoadOption) (*hookEnv, error) {
	env, err := newEnv(cmd, opts...)
	if err != nil {
		return nil, err
	}
	cfg, sourcePaths := env.Config, env.SourcePaths

	// Scanning is what loads each source's .mate.yaml.
	p, err := env.Plan()
	if err != nil {
		return nil, err
	}

	all, err := scripts.NewDiscoverer(cfg.SourceDir(), sourcePaths).Discover()
	if err != nil {
		return nil, fmt.Errorf("discovering scripts: %w", err)
	}
	set, err := hooks.Collect(cfg, sourcePaths, env.Scanner.DirConfig, all)
	if err != nil {
		return nil, fmt.Errorf("invalid hooks: %w", err)
	}

	return &hookEnv{
		cfg:          cfg,
		profileName:  env.Profile,
		profileChain: env.Chain,
		sourcePaths:  sourcePaths,
		set:          set,
		files:        p.Tree.Files(),
		tmplCtx:      env.TmplCtx,
	}, nil
}

func runHooksList(cmd *cobra.Command, args []string) error {
	env, err := loadHookEnv(cmd)
	if err != nil {
		return err
	}
	if len(env.set) == 0 {
		fmt.Println("No hooks configured")
		return nil
	}

	var data [][]string
	for _, h := range env.set {
		status := ""
		switch {
		case !h.IsEnabled():
			status = "disabled"
		case !h.ActiveFor(env.profileChain):
			status = "n/a"
		case !h.Confirms():
			status = "noconfirm"
		}
		data = append(data, []string{
			h.Name,
			h.Scope(),
			strings.Join(h.Match, ", "),
			h.Profile,
			status,
			h.Description,
		})
	}

	// Same layout rules as 'mate scripts list': the description is trimmed to
	// the terminal and printed in full when piped.
	headers := []string{"NAME", "SCOPE", "MATCH", "PROFILE", "STATUS", "DESCRIPTION"}
	if term.IsTerminal(int(os.Stdout.Fd())) {
		if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
			truncateDescriptions(data, descriptionBudget(data, headers, w))
		}
	}

	table := tablewriter.NewTable(os.Stdout,
		tablewriter.WithHeader(headers),
		tablewriter.WithRowAutoWrap(tw.WrapTruncate),
		tablewriter.WithAlignment(tw.Alignment{
			tw.AlignLeft, tw.AlignLeft, tw.AlignLeft, tw.AlignLeft,
			tw.AlignLeft, tw.AlignLeft,
		}),
		tablewriter.WithRendition(tw.Rendition{
			Borders: tw.BorderNone,
			Settings: tw.Settings{
				Separators: tw.SeparatorsNone,
				Lines:      tw.LinesNone,
			},
		}),
	)
	_ = table.Bulk(data)
	_ = table.Render()
	return nil
}

func runHooksRun(cmd *cobra.Command, args []string) error {
	dryRun, _ := cmd.Flags().GetBool("dry-run")

	env, err := loadHookEnv(cmd)
	if err != nil {
		return err
	}

	h := env.set.Get(args[0])
	switch {
	case h == nil:
		return fmt.Errorf("hook not found: %s (see 'mate hooks list')", args[0])
	case !h.IsEnabled():
		return fmt.Errorf("hook %s is disabled", h.Name)
	case !h.ActiveFor(env.profileChain):
		return fmt.Errorf("hook %s requires profile %q", h.Name, h.Profile)
	}

	db, err := plan.OpenState(env.cfg)
	if err != nil {
		return fmt.Errorf("opening state database: %w", err)
	}
	defer func() { _ = db.Close() }()

	tmplCtx := env.tmplCtx
	executor := scripts.NewExecutor(db, tmplCtx, dryRun).WithConfirmation(true, false)
	runner := hooks.NewRunner(executor, tmplCtx, hooks.Options{
		DryRun:       dryRun,
		Force:        true,
		ProfileChain: env.profileChain,
	})
	if err := runner.RunOne(h); err != nil {
		return fmt.Errorf("hook %s failed: %w", h.Name, err)
	}
	// Running it by hand settles a hook an apply left pending.
	if dryRun {
		return nil
	}
	return db.ClearPendingHook(h.Name)
}

// collectHooks discovers every script of the given sources and collects the
// hooks against them, returning both. Hook script steps and run templates are
// only checked once scripts are discovered, so commands call this before they
// change anything: a broken hook then stops the command up front rather than
// failing it with its work half done.
func collectHooks(cfg *config.Config, sourcePaths []string, scanner *source.Scanner) (hooks.Set, scripts.Scripts, error) {
	all, err := scripts.NewDiscoverer(cfg.SourceDir(), sourcePaths).Discover()
	if err != nil {
		return nil, nil, fmt.Errorf("discovering scripts: %w", err)
	}
	set, err := hooks.Collect(cfg, sourcePaths, scanner.DirConfig, all)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid hooks: %w", err)
	}
	return set, all, nil
}

// hookChanges turns the entries a command wrote into hook changes, noting which
// source each came from so source hooks only see their own files.
func hookChanges(entries []*source.Entry, sourcePaths []string) []hooks.Change {
	changes := make([]hooks.Change, 0, len(entries))
	for _, e := range entries {
		changes = append(changes, hooks.Change{
			Path:      e.TargetPath,
			SourceDir: hooks.OwningSource(e.SourcePath, sourcePaths),
		})
	}
	return changes
}

// recordPendingHooks records the hooks that a change triggers as pending right
// away: the change is made and will not trigger them again, however the run ends.
func recordPendingHooks(set hooks.Set, profileChain []string, db *state.DB, change hooks.Change) error {
	triggered := set.Trigger([]hooks.Change{change}, profileChain)
	if len(triggered) == 0 {
		return nil
	}
	pending, err := db.PendingHooks()
	if err != nil {
		return fmt.Errorf("reading pending hooks: %w", err)
	}
	for _, t := range triggered {
		if err := db.SetPendingHook(t.Name, append(pending[t.Name], t.Files...)); err != nil {
			return fmt.Errorf("recording pending hook %s: %w", t.Name, err)
		}
	}
	return nil
}

// runTriggeredHooks runs triggered hooks and reports hooks that were skipped.
// The returned error is set only when the user quits; failed hooks are in the
// result, so the caller can finish its work before failing.
//
// The hooks were recorded as pending beforehand, and one that ran or was declined
// is cleared here. The rest stay pending and are offered again on the next apply.
func runTriggeredHooks(runner *hooks.Runner, triggered []*hooks.Triggered, db *state.DB, announce bool) (*hooks.Result, error) {
	if len(triggered) == 0 {
		return nil, nil
	}
	if announce {
		fmt.Println(bold("Running hooks..."))
	}

	// Report what was skipped even when the user quit part-way.
	res, err := runner.Run(triggered)
	for _, name := range slices.Concat(res.Done, res.Declined) {
		if clearErr := db.ClearPendingHook(name); clearErr != nil {
			return res, errors.Join(err, clearErr)
		}
	}
	for _, name := range res.Declined {
		fmt.Printf("  skipped hook %s; run it later with 'mate hooks run %s'\n", name, name)
	}
	if len(res.SkippedNoTTY) > 0 {
		fmt.Fprintf(os.Stderr, "\n%s %d hook(s) skipped (no terminal to confirm on):\n", color.YellowString("Warning:"), len(res.SkippedNoTTY))
		for _, s := range res.SkippedNoTTY {
			fmt.Fprintf(os.Stderr, "  - %s\n", s)
		}
		fmt.Fprintln(os.Stderr, "They stay pending and are offered again on the next apply.")
		fmt.Fprintln(os.Stderr, "Run them with 'mate hooks run <name>', or pass --force next time.")
	}
	return res, err
}

// removalHooks are the hooks for files that clean, delete, or rename change on
// disk. Those commands have no --no-scripts, so --force alone decides whether
// hooks are confirmed.
type removalHooks struct {
	env     *plan.Env
	db      *state.DB
	set     hooks.Set
	changes []hooks.Change
}

// newRemovalHooks collects the hooks. Call it after the sources are scanned and
// before anything is changed, so that a broken hook stops the command up front.
func newRemovalHooks(env *plan.Env, db *state.DB) (*removalHooks, error) {
	set, _, err := collectHooks(env.Config, env.SourcePaths, env.Scanner)
	if err != nil {
		return nil, err
	}
	return &removalHooks{env: env, db: db, set: set}, nil
}

// note records a change on disk that has just been made.
func (r *removalHooks) note(c hooks.Change) error {
	r.changes = append(r.changes, c)
	return recordPendingHooks(r.set, r.env.Chain, r.db, c)
}

// run runs the hooks the changes triggered. Other pending ones wait for an apply.
func (r *removalHooks) run(force bool) error {
	chain, tmplCtx := r.env.Chain, r.env.TmplCtx
	triggered := r.set.Trigger(r.changes, chain)
	pending, err := r.db.PendingHooks()
	if err != nil {
		return fmt.Errorf("reading pending hooks: %w", err)
	}
	maps.DeleteFunc(pending, func(name string, _ []string) bool {
		return !slices.ContainsFunc(triggered, func(t *hooks.Triggered) bool { return t.Name == name })
	})

	executor := scripts.NewExecutor(r.db, tmplCtx, false).WithConfirmation(force, false)
	runner := hooks.NewRunner(executor, tmplCtx, hooks.Options{Force: force, ProfileChain: chain})
	res, err := runTriggeredHooks(runner, r.set.WithPending(triggered, pending, chain), r.db, false)
	if err != nil {
		return err
	}
	return res.Err()
}

func completeHooks(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	env, err := loadHookEnv(cmd, config.WithoutIdentityCommand())
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var names []string
	for _, h := range env.set {
		if strings.HasPrefix(h.Name, toComplete) {
			names = append(names, h.Name)
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
