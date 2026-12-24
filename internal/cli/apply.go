package cli

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/hooks"
	"github.com/subbeh/statemate/internal/packages"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/secrets"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/target"
	"github.com/subbeh/statemate/internal/template"
	"github.com/subbeh/statemate/internal/util"
	"golang.org/x/term"
)

var applyCmd = &cobra.Command{
	Use:   "apply [path]",
	Short: "Apply configuration to target",
	Long: `Apply files from source directories to their targets.

With no argument, applies everything. Otherwise the run is narrowed:

  mate apply <path>        apply matching files only -- no scripts, no
                           packages, no secret fetch; hooks still run
  mate apply -s <source>   apply that source's files, run its scripts, and
                           prompt for its packages

The positional argument is always a file or path filter, and a directory
covers every file under it, relative to the current directory or not; --source
is the only way to select a source. Repo-root scripts are not run under --source, since
they apply to the whole repository.

Before anything runs, the files about to change are listed (with the markers
of 'mate status') and the apply asks to proceed: [Y]es (Enter also applies),
[n]o, [d]iff, which shows the diff of the listed files through $PAGER (less
by default, using 'diff_tool' when set) and asks again, or [s]elect. --noconfirm
skips the list and the question; --force and --dry-run do too. Without a terminal
to ask on, the apply stops: pass --noconfirm for automated runs.

[s]elect opens a checklist of the listed changes, all checked: space toggles one
and Enter applies the checked ones. Unchecked changes are skipped for this run
and offered again on the next apply; #onchange scripts and hooks run as if they
were not there. Other scripts and packages are not affected.

Scripts due to run are confirmed individually before executing:

  [Y]es    run the script (Enter also runs it)
  [n]o     skip this time; ask again on the next apply
  [s]kip   mark as done without running, so it is not offered again
           (not available for 'always' scripts, whose runs are never recorded)
  [a]ll    run this and auto-confirm the rest
  [q]uit   abort the apply

A script marked as done still appears in 'mate scripts list' and can be run
manually with 'mate scripts run'.

Use --force to auto-confirm all scripts, or --no-scripts to skip them entirely
(useful for automated runs). Without a terminal to prompt on, scripts are
skipped with a warning.

Hooks run for the files this apply wrote, after packages and before #after
scripts, and are confirmed the same way (without [s]kip). A failed hook does
not stop the others, but the apply exits non-zero. A hook that did not run, or
failed, stays pending and is offered again on the next apply; [n]o settles it.
See 'mate hooks'.

Missing secrets are fetched before anything is written, and missing packages
are offered for install after the files are written.

A target changed outside mate is a conflict, and is confirmed on its own:
[o]verwrite, [i]mport into the source, [s]kip, [d]iff, or [a]bort. --force
overwrites without asking; --dry-run still asks.

A file marked '#import' is not prompted about when only its target changed: the
target is treated as authoritative and copied back into the source. Use it for
files an application rewrites, such as ~/.claude/settings.json. If the source
changed too, the conflict prompt still appears.

--clean also removes orphaned files (see 'mate clean'): they are listed with a
'-' marker before the apply asks to proceed, and removed after the files are
written, so hooks matching them run with the others. With a path or --source,
only orphans whose target or recorded source falls inside it are removed.`,
	Args:              cobra.MaximumNArgs(1),
	RunE:              runApply,
	ValidArgsFunction: completePendingFiles,
}

var (
	dryRun    bool
	force     bool
	noScripts bool
	noConfirm bool
	list      bool
	clean     bool

	// assumeYes confirms everything but conflicts, for mate init --yes.
	assumeYes bool
)

func init() {
	rootCmd.AddCommand(applyCmd)
	applyCmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be done without making changes")
	applyCmd.Flags().BoolVar(&force, "force", false, "overwrite conflicting targets and auto-confirm scripts, hooks and package installs")
	applyCmd.Flags().BoolVar(&noScripts, "no-scripts", false, "skip all scripts")
	applyCmd.Flags().BoolVar(&noConfirm, "noconfirm", false, "apply without listing the changes and asking first")
	applyCmd.Flags().BoolVar(&clean, "clean", false, "also remove orphaned files")
	applyCmd.Flags().BoolVarP(&list, "list", "l", false, "list every file written, and with --dry-run the files and steps of each hook")
	addScopeFlag(applyCmd)
}

func runApply(cmd *cobra.Command, args []string) error {
	env, err := newEnv(cmd)
	if err != nil {
		return err
	}
	// apply deploys #enc files and fetches secrets, so an identity that fails to
	// load stops it up front rather than at the first file that needs it.
	if err := env.CheckDecrypt(); err != nil {
		return fmt.Errorf("setting up encryption: %w", err)
	}
	cfg, profileName, profileChain, enc, tmplCtx := env.Config, env.Profile, env.Chain, env.Enc, env.TmplCtx
	sourcePaths := env.SourcePaths

	// Narrow the run before anything is applied, so every later phase (secrets,
	// files, scripts, packages, orphans) sees the same scope.
	scope, err := scopeFrom(cmd, args)
	if err != nil {
		return err
	}

	// Fetch missing secrets before scanning: a source's .mate.yaml is rendered
	// during the scan, and one that generates files from secrets fails to
	// render on a fresh machine whose cache does not have them yet. Discovery
	// reads .mate.yaml unrendered, so it does not depend on the cache itself.
	//
	// A file-scoped run deploys files and nothing else, so it does not reach
	// out to fetch secrets. Source scope still does, since its templates may
	// need them.
	if env.Secrets != nil && scope.Path == "" {
		if err := fetchMissingSecrets(cfg, env.Secrets, enc, profileName, scope.FilterSourcePaths(sourcePaths), dryRun, list); err != nil {
			return err
		}
	}

	p, err := env.Plan()
	if err != nil {
		return err
	}
	defer func() { _ = p.Close() }()

	if p.Tree.HasConflicts() {
		printConflicts(p.Tree, color.RedString("Error:"))
		return fmt.Errorf("resolve conflicts before applying")
	}

	// Orphans come from the full tree: once narrowed, every file outside the
	// scope would look orphaned.
	var orphans []string
	if clean {
		if orphans, err = p.Orphans(); err != nil {
			return err
		}
	}

	if err := p.Narrow(scope); err != nil {
		return err
	}
	tree := p.Tree

	// Narrow the source paths too. Secret discovery walks these directly, so
	// leaving them unfiltered would make a scoped run fetch secrets for
	// templates it is never going to render.
	//
	// Hooks are the exception: they are collected from every active source,
	// since a script: step may name a script anywhere in the repository and a
	// source's own hooks live in its .mate.yaml. Only the files the scoped run
	// writes decide which of them trigger.
	allSourcePaths := sourcePaths
	sourcePaths = scope.FilterSourcePaths(sourcePaths)

	// Collect hooks before fetching secrets, running scripts, or writing files,
	// so a broken hook stops the apply before it has done anything. Every
	// script is discovered, so hooks can resolve their script: steps, but only
	// those the scope allows run as #before/#after scripts.
	hookSet, discovered, err := collectHooks(cfg, allSourcePaths, env.Scanner)
	if err != nil {
		return err
	}
	allScripts := scopedScripts(discovered, scope)

	db, err := p.DB()
	if err != nil {
		return err
	}
	if orphans, err = scopedOrphans(orphans, scope, db, allSourcePaths, cfg.SourceDir()); err != nil {
		return err
	}

	// Compute pending changes before applying anything, so #onchange scripts see
	// the same set whether they run #before or #after -- once apply has written
	// the files there are no pending changes left to detect.
	pending, err := p.Changes(false)
	if err != nil {
		return err
	}
	// Ask for sudo now, so targets only root can read are listed and confirmed too.
	if !dryRun && len(pending.Skipped) > 0 {
		if pending, err = p.Changes(true); err != nil {
			return err
		}
	}

	if !dryRun && !noConfirm && !force && !assumeYes && (len(pending.Changes) > 0 || len(orphans) > 0) {
		printChanges(pending.Changes)
		for _, o := range orphans {
			fmt.Printf("%s %s\n", color.RedString("-"), util.ShortenPath(o))
		}
		ok, selection, err := confirmApply(pending.Changes, orphans, tmplCtx, enc, cfg.DiffTool)
		if errors.Is(err, util.ErrInterrupted) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("no terminal to confirm on; use --noconfirm to apply without asking")
		}
		if !ok {
			return nil
		}
		if selection != nil {
			tree = tree.Select(selection)
			pending.Changes = slices.DeleteFunc(pending.Changes, func(c *target.Change) bool { return !selection[c.Entry.TargetPath] })
			orphans = slices.DeleteFunc(orphans, func(o string) bool { return !selection[o] })
		}
	}

	executor := scripts.NewExecutor(db, tmplCtx, dryRun).
		WithConfirmation(force || assumeYes, noScripts).
		WithChangedSources(changedSources(pending.Changes))

	beforeScripts := allScripts.Automatic().ByProfile(profileChain).ByTiming(scripts.TimingBefore)
	beforeScripts.Sort()

	if len(beforeScripts) > 0 {
		if dryRun {
			fmt.Println(bold("Running before scripts..."))
		}
		res, err := executor.Execute(beforeScripts)
		if err != nil {
			return err
		}
		warnSkippedScripts(res)

		// Reload config and template context after before scripts
		// (scripts may generate var_files like secrets)
		if !dryRun {
			if err := env.Reload(); err != nil {
				return err
			}
			cfg = env.Config
		}
	}

	applier := target.NewApplier(db, tmplCtx, enc, dryRun, force, list)
	applier.DiffTool = cfg.DiffTool
	result, err := applier.Apply(tree)
	if err != nil {
		return err
	}

	// The files are written now, so the hooks they trigger will not trigger
	// again. Record them as pending before anything else can stop the apply --
	// a package prompt, a hook prompt, Ctrl-C -- and offer the hooks an earlier
	// apply left pending alongside them.
	pendingHooks, err := db.PendingHooks()
	if err != nil {
		return fmt.Errorf("reading pending hooks: %w", err)
	}
	// Orphans go once the files are written, so their hooks run with the
	// others. A failed removal does not stop the apply, which still fails.
	changed := hookChanges(result.Written, allSourcePaths)
	var removed int
	var cleanErr error
	for _, o := range orphans {
		if dryRun {
			fmt.Printf("Would remove %s\n", util.ShortenPath(o))
			changed = append(changed, orphanChange(db, o, allSourcePaths))
			continue
		}
		c, err := removeOrphan(db, o, allSourcePaths)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s %v\n", color.RedString("Error:"), err)
			cleanErr = errors.Join(cleanErr, err)
			continue
		}
		changed = append(changed, c)
		removed++
	}
	triggered := hookSet.WithPending(hookSet.Trigger(changed, profileChain), pendingHooks, profileChain)
	if !dryRun {
		for _, t := range triggered {
			if err := db.SetPendingHook(t.Name, t.Files); err != nil {
				return fmt.Errorf("recording pending hook %s: %w", t.Name, err)
			}
		}
	}

	if err := promptMissingPackages(cfg, profileName, sourcePaths, tmplCtx, dryRun, force || assumeYes, scope); err != nil {
		return err
	}

	hookRunner := hooks.NewRunner(executor, tmplCtx, hooks.Options{
		DryRun:       dryRun,
		Verbose:      list,
		Force:        force || assumeYes,
		NoScripts:    noScripts,
		ProfileChain: profileChain,
	})
	hookDB := db
	if dryRun {
		hookDB = nil // a dry run neither records nor clears pending hooks
	}
	hookRes, err := runTriggeredHooks(hookRunner, triggered, hookDB, list || dryRun)
	if err != nil {
		return err
	}

	afterScripts := allScripts.Automatic().ByProfile(profileChain).ByTiming(scripts.TimingAfter)
	afterScripts.Sort()

	if len(afterScripts) > 0 {
		if dryRun {
			fmt.Println(bold("Running after scripts..."))
		}
		res, err := executor.Execute(afterScripts)
		if err != nil {
			return err
		}
		warnSkippedScripts(res)
	}

	if dryRun {
		fmt.Printf("\nDry run: %d files would be applied", result.Applied)
		if result.Imported > 0 {
			fmt.Printf(", %d imported", result.Imported)
		}
		if len(orphans) > 0 {
			fmt.Printf(", %d removed", len(orphans))
		}
		fmt.Printf(", %d unchanged\n", result.Skipped)
		if n := len(result.Unreadable); n > 0 {
			fmt.Fprintf(os.Stderr, "%s %d file(s) skipped (permission denied, apply asks for sudo)\n", color.YellowString("Warning:"), n)
		}
	} else {
		parts := []string{}
		if result.Applied > 0 {
			parts = append(parts, fmt.Sprintf("applied %d", result.Applied))
		}
		if result.Imported > 0 {
			parts = append(parts, fmt.Sprintf("imported %d", result.Imported))
		}
		if removed > 0 {
			parts = append(parts, fmt.Sprintf("removed %d", removed))
		}
		if result.Skipped > 0 {
			parts = append(parts, fmt.Sprintf("%d unchanged", result.Skipped))
		}
		if len(parts) == 0 {
			fmt.Println("Nothing to do")
		} else {
			fmt.Println(color.GreenString(strings.Join(parts, ", ")))
		}
	}

	var unreadErr error
	if !dryRun && len(result.Unreadable) > 0 {
		unreadErr = fmt.Errorf("not applied, since the current content could not be read even with sudo (use --force to overwrite): %s", strings.Join(result.Unreadable, ", "))
	}

	// A failed hook does not stop the other hooks or the #after scripts, but
	// the run still fails.
	return errors.Join(cleanErr, unreadErr, hookRes.Err())
}

// scopedOrphans keeps the orphans inside the scope, matched by their target and
// the source the state database recorded for them.
func scopedOrphans(orphans []string, scope plan.Scope, db *state.DB, sourcePaths []string, sourceDir string) ([]string, error) {
	if scope.IsZero() {
		return orphans, nil
	}
	var kept []string
	for _, o := range orphans {
		fe, err := db.GetFile(o)
		if err != nil {
			return nil, err
		}
		e := &source.Entry{TargetPath: o}
		if fe != nil {
			e.SourcePath = fe.SourcePath
			if e.SourceDir = hooks.OwningSource(fe.SourcePath, sourcePaths); e.SourceDir != "" {
				e.RelPath, _ = filepath.Rel(e.SourceDir, fe.SourcePath)
			}
		}
		if scope.Matches(e, sourceDir) {
			kept = append(kept, o)
		}
	}
	return kept, nil
}

func fetchMissingSecrets(cfg *config.Config, mgr *secrets.Manager, enc *encrypt.AgeEncryptor, profileName string, sourcePaths []string, dryRun, list bool) error {
	templateFiles := discoverTemplateFiles(cfg, profileName, sourcePaths)
	if len(templateFiles) == 0 {
		return nil
	}

	var decryptFn func([]byte) ([]byte, error)
	var ctxOpts []template.ContextOption
	if enc != nil && enc.CanDecrypt() {
		decryptFn = enc.Decrypt
		ctxOpts = append(ctxOpts, template.WithDecrypt(enc.Decrypt))
	}

	tmplCtx, err := template.NewContext(cfg, profileName, ctxOpts...)
	if err != nil {
		return nil
	}

	items := secrets.DiscoverByRendering(templateFiles, tmplCtx, decryptFn)
	if len(items) == 0 {
		return nil
	}

	cached := mgr.ListCached()
	var missing []secrets.FetchItem
	for _, item := range items {
		if cached == nil {
			missing = append(missing, item)
		} else if _, ok := cached[item.Key.String()]; !ok {
			missing = append(missing, item)
		}
	}

	if len(missing) == 0 {
		return nil
	}

	if dryRun {
		fmt.Printf("Would fetch %d missing secrets\n", len(missing))
		return nil
	}

	fmt.Printf("Fetching %d missing secrets...\n", len(missing))
	result, err := mgr.Fetch(missing)
	if err != nil {
		return fmt.Errorf("fetching secrets: %w", err)
	}

	if list {
		fmt.Printf("Fetched %d secrets (%d changed, %d unchanged)\n",
			result.Total, result.Changed, result.Unchanged)
	}

	return nil
}

// confirmApply asks whether to apply the listed changes. [d]iff pages their
// diff and asks again; Enter applies, any other key cancels. [s]elect applies
// too, and returns whether each listed target was checked.
func confirmApply(changes []*target.Change, orphans []string, tmplCtx *template.Context, enc *encrypt.AgeEncryptor, diffTool string) (bool, map[string]bool, error) {
	for {
		fmt.Print("\nApply these changes? [Y/n/d/s] ")
		key, err := util.ReadKey()
		if err != nil {
			fmt.Println()
			return false, nil, err
		}
		switch key {
		case 'y', 'Y':
			fmt.Println("y")
			return true, nil, nil
		case '\n':
			fmt.Println()
			return true, nil, nil
		case 'd', 'D':
			fmt.Println("d")
			if err := pageDiffs(changes, tmplCtx, enc, diffTool); err != nil {
				fmt.Fprintf(os.Stderr, "%s %v\n", color.RedString("Error:"), err)
			}
		case 's', 'S':
			fmt.Println("s")
			selection, err := selectChanges(changes, orphans)
			if errors.Is(err, util.ErrInterrupted) {
				return false, nil, err
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s %v\n", color.RedString("Error:"), err)
				continue
			}
			return true, selection, nil
		default:
			fmt.Println("n")
			return false, nil, nil
		}
	}
}

// selectChanges asks which changes to apply, and returns whether each listed
// target was checked.
func selectChanges(changes []*target.Change, orphans []string) (map[string]bool, error) {
	var options []huh.Option[string]
	for _, c := range changes {
		options = append(options, huh.NewOption(fmt.Sprintf("%s (%s)", util.ShortenPath(c.Entry.TargetPath), c.Status), c.Entry.TargetPath))
	}
	for _, o := range orphans {
		options = append(options, huh.NewOption(util.ShortenPath(o)+" (remove)", o))
	}

	selection := make(map[string]bool, len(options))
	for _, o := range options {
		selection[o.Value] = false
	}
	checked, err := runChecklist(options)
	if err != nil {
		return nil, err
	}
	for _, t := range checked {
		selection[t] = true
	}
	return selection, nil
}

// runChecklist shows the options, all checked, and returns the values left
// checked. Tests replace it, since it needs a terminal.
var runChecklist = func(options []huh.Option[string]) ([]string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return nil, errors.New("[s]elect needs a terminal")
	}

	checked := make([]string, len(options))
	for i, o := range options {
		checked[i] = o.Value
	}

	keys := huh.NewDefaultKeyMap()
	keys.MultiSelect.Toggle.SetHelp("space", "toggle")
	keys.MultiSelect.Submit.SetHelp("enter", "apply")
	theme := huh.ThemeFunc(func(isDark bool) *huh.Styles {
		s := huh.ThemeBase(isDark)
		if color.NoColor {
			s.Help = huh.Styles{}.Help
		}
		return s
	})

	// huh's own height leaves out the title line, which hides the last option.
	err := huh.NewForm(huh.NewGroup(
		huh.NewMultiSelect[string]().Title("Changes to apply").Options(options...).Value(&checked).Height(len(options)+1),
	)).WithKeyMap(keys).WithTheme(theme).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return nil, util.ErrInterrupted
	}
	return checked, err
}

// pageDiffs shows the diffs through $PAGER (less by default) when stdout is a
// terminal, and prints them otherwise.
func pageDiffs(changes []*target.Change, tmplCtx *template.Context, enc *encrypt.AgeEncryptor, diffTool string) error {
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		return writeDiffs(os.Stdout, changes, tmplCtx, enc, diffTool)
	}
	var buf bytes.Buffer
	if err := writeDiffs(&buf, changes, tmplCtx, enc, diffTool); err != nil {
		return err
	}
	pager := os.Getenv("PAGER")
	if pager == "" {
		pager = "less"
	}
	cmd := util.UserCommand(pager)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = &buf, os.Stdout, os.Stderr
	// As git does: keep colors, and print a diff that fits the screen without paging.
	if _, ok := os.LookupEnv("LESS"); !ok {
		cmd.Env = append(os.Environ(), "LESS=FRX")
	}
	return cmd.Run()
}

// warnSkippedScripts reports scripts that were due but could not be confirmed
// because there was no terminal to prompt on.
func warnSkippedScripts(res *scripts.ExecuteResult) {
	if res == nil || len(res.SkippedNoTTY) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "\n%s %d script(s) skipped (no terminal to confirm on):\n", color.YellowString("Warning:"), len(res.SkippedNoTTY))
	for _, s := range res.SkippedNoTTY {
		fmt.Fprintf(os.Stderr, "  - %s\n", s)
	}
	fmt.Fprintln(os.Stderr, "Use --force to run them, or --no-scripts to silence this warning.")
}

func promptMissingPackages(cfg *config.Config, profileName string, sourcePaths []string, tmplCtx *template.Context, dryRun bool, autoConfirm bool, scope plan.Scope) error {
	// A file-scoped run touches files only.
	if scope.Path != "" {
		return nil
	}

	// Packages never fail an apply whose files are already written, but a
	// broken .mate.yaml must not make them disappear without a word.
	results, err := packages.ComputeSync(cfg, profileName, sourcePaths,
		packages.WithDirConfigRenderer(plan.DirConfigRenderer(tmplCtx)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n%s skipping packages: %v\n", color.YellowString("Warning:"), err)
		return nil
	}

	return installMissingPackages(results, cfg, dryRun, autoConfirm, scope)
}

func installMissingPackages(results []packages.SyncResult, cfg *config.Config, dryRun bool, autoConfirm bool, scope plan.Scope) error {
	skippedNoTTY, err := installMissing(results, cfg, dryRun, autoConfirm, scope)
	if errors.Is(err, util.ErrInterrupted) {
		return nil
	}
	if err != nil {
		return err
	}
	warnSkippedPackages(skippedNoTTY)
	return nil
}

// installMissing returns the installs that could not be confirmed because no
// answer could be read, as under cron or CI. Once stdin has failed every later
// prompt would too, so the rest are recorded without asking.
func installMissing(results []packages.SyncResult, cfg *config.Config, dryRun bool, autoConfirm bool, scope plan.Scope) (skippedNoTTY []string, err error) {
	for _, result := range results {
		// Under --source, install only what that source declares. Filter the
		// statuses (which carry the contributing source) rather than the names.
		missing := missingNames(scopedPackages(result.Statuses, scope))
		if len(missing) == 0 {
			continue
		}

		manager, err := packages.GetManager(result.Manager, cfg.AURHelper)
		if err != nil {
			continue
		}

		if dryRun {
			fmt.Printf("\nMissing %s packages: %s\n", result.Manager, strings.Join(missing, ", "))
			continue
		}

		if len(skippedNoTTY) > 0 {
			skippedNoTTY = append(skippedNoTTY, result.Manager+": "+strings.Join(missing, ", "))
			continue
		}

		fmt.Printf("\nMissing %s packages: %s\n", result.Manager, strings.Join(missing, ", "))
		if !autoConfirm {
			ok, err := util.Confirm("Install? [y/N] ", false)
			if errors.Is(err, util.ErrInterrupted) {
				return nil, err
			}
			if err != nil {
				skippedNoTTY = append(skippedNoTTY, result.Manager+": "+strings.Join(missing, ", "))
				continue
			}
			if !ok {
				continue
			}
		}

		if err := manager.Install(missing); err != nil {
			return nil, fmt.Errorf("installing packages: %w", err)
		}
		slog.Info("installed", "manager", manager.Name(), "packages", missing)
	}

	return skippedNoTTY, nil
}

// warnSkippedPackages reports package installs that could not be confirmed
// because there was no terminal to prompt on, matching warnSkippedScripts.
func warnSkippedPackages(skipped []string) {
	if len(skipped) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "\n%s %d package install(s) skipped (no terminal to confirm on):\n", color.YellowString("Warning:"), len(skipped))
	for _, s := range skipped {
		fmt.Fprintf(os.Stderr, "  - %s\n", s)
	}
	fmt.Fprintln(os.Stderr, "Use --force to install them.")
}
