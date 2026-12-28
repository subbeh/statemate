package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/hooks"
	"github.com/subbeh/statemate/internal/packages"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/secrets"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/target"
	"github.com/subbeh/statemate/internal/util"
)

// Note: source import is still needed for source.Entry type

var statusCmd = &cobra.Command{
	Use:   "status [path]",
	Short: "Show what apply would change",
	Long: `Show pending changes that would be made on apply.

Reports files to be created, modified, or in conflict, plus orphaned files,
missing packages, pending scripts, the hooks the changes would trigger or that
an earlier apply left pending, and secrets that need fetching.

An empty directory in a source -- one with no files under it -- is reported until
it exists on the target. Directories that hold files are not listed separately;
they arrive with those files.

Markers: '+' new, '~' modified, '!' conflict, '<' will be imported into the
source (an '#import' file whose target changed).

A path limits the file report to that file, or to the files under that
directory; use --source to limit it to a single source. Orphans are limited the
same way. Packages, scripts and secrets are always reported in full.

--short prints one compact line for status bars, and nothing when there is
nothing to do. It covers files, orphans, scripts and secrets, not packages or
hooks, and runs no package manager. It cannot be combined with --json.`,
	Args:              cobra.MaximumNArgs(1),
	RunE:              runStatus,
	ValidArgsFunction: completePendingFiles,
}

func init() {
	rootCmd.AddCommand(statusCmd)
	statusCmd.Flags().Bool("short", false, "compact output for statuslines (format: +N ~N !N <N ?N *N sN)")
	statusCmd.Flags().Bool("sudo", false, "use sudo to check files requiring elevated access")
	addScopeFlag(statusCmd)
	supportJSON(statusCmd)
}

func runStatus(cmd *cobra.Command, args []string) error {
	short, _ := cmd.Flags().GetBool("short")
	asJSON := wantsJSON(cmd)
	if short && asJSON {
		return errors.New("cannot combine --short with --json; use one or the other")
	}

	env, err := newEnv(cmd)
	if err != nil {
		return err
	}
	cfg, profileName, sourcePaths, tmplCtx := env.Config, env.Profile, env.SourcePaths, env.TmplCtx

	p, err := env.Plan()
	if err != nil {
		return err
	}
	defer func() { _ = p.Close() }()
	tree := p.Tree

	if tree.HasConflicts() && !asJSON {
		printConflicts(tree, color.YellowString("Warning:"))
		fmt.Fprintln(os.Stderr)
	}

	db, err := p.DB()
	if err != nil {
		return err
	}

	useSudo, _ := cmd.Flags().GetBool("sudo")
	result, err := p.Changes(useSudo)
	if err != nil {
		return err
	}
	changes := result.Changes

	discoverer := scripts.NewDiscoverer(cfg.SourceDir(), sourcePaths)
	allScripts, err := discoverer.Discover()
	if err != nil {
		return fmt.Errorf("discovering scripts: %w", err)
	}

	profileChain := env.Chain
	pendingScripts, err := scripts.PendingScripts(
		allScripts.Automatic().ByProfile(profileChain), db, changedSources(result.Changes))
	if err != nil {
		return fmt.Errorf("checking pending scripts: %w", err)
	}

	var pendingSecrets int
	if env.Secrets != nil {
		missing, err := env.Secrets.Missing(env.References(plan.Scope{}).Items)
		if err != nil && !errors.Is(err, secrets.ErrUnreadableCache) {
			return err
		}
		pendingSecrets = len(missing)
	}

	// Missing packages are informational only -- a package manager being
	// unavailable should never fail status. A failure is still reported, since
	// a broken .mate.yaml would otherwise make the packages section vanish.
	type missingPkgs struct {
		manager  string
		packages []string
	}
	var pendingPackages []missingPkgs
	// --short prints no packages, and asking the package managers is slow.
	var syncResults []packages.SyncResult
	warnings := []string{}
	if !short {
		syncResults, err = packages.ComputeSync(cfg, profileName, sourcePaths,
			packages.WithDirConfigRenderer(plan.DirConfigRenderer(tmplCtx)))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("not checking packages: %v", err))
		}
	}
	for _, r := range syncResults {
		if r.Err != nil {
			warnings = append(warnings, uncheckedMessage(r))
		}
	}
	if !asJSON {
		for _, w := range warnings {
			fmt.Fprintf(os.Stderr, "%s %s\n", color.YellowString("Warning:"), w)
		}
	}
	for _, r := range syncResults {
		if missing := r.Missing(); len(missing) > 0 {
			pendingPackages = append(pendingPackages, missingPkgs{manager: r.Manager, packages: missing})
		}
	}

	scope, err := scopeFrom(cmd, args)
	if err != nil {
		return err
	}
	if err := p.Narrow(scope, true); err != nil {
		return err
	}

	var filteredChanges []*target.Change
	for _, c := range changes {
		if p.Covers(c.Entry) {
			filteredChanges = append(filteredChanges, c)
		}
	}
	orphans, err := p.Orphans()
	if err != nil {
		return err
	}

	// Hooks follow from the files apply would write: not imports (the target
	// is the source of truth) and not mode-only fixes.
	hookSet, err := hooks.Collect(cfg, sourcePaths, env.Scanner.DirConfig, allScripts)
	if err != nil {
		return fmt.Errorf("invalid hooks: %w", err)
	}
	var written []*source.Entry
	for _, c := range filteredChanges {
		if c.Status != target.StatusImport && !c.PermOnly {
			written = append(written, c.Entry)
		}
	}
	// Plus the hooks an earlier apply triggered but did not run.
	leftPending, err := db.PendingHooks()
	if err != nil {
		return fmt.Errorf("reading pending hooks: %w", err)
	}
	pendingHooks := hookSet.WithPending(hookSet.Trigger(hookChanges(written, sourcePaths), profileChain), leftPending, profileChain)

	if asJSON {
		payload := statusJSON{
			Changes:   []changeJSON{},
			Orphans:   orEmpty(orphans),
			Conflicts: []conflictJSON{},
			Scripts:   []pendingScriptJSON{},
			Hooks:     []pendingHookJSON{},
			Packages:  []missingPackagesJSON{},
			Secrets:   pendingSecretsJSON{Pending: pendingSecrets},
			Skipped:   orEmpty(result.Skipped),
			Warnings:  warnings,
		}
		for _, c := range filteredChanges {
			payload.Changes = append(payload.Changes, changeJSON{
				Target:     c.Entry.TargetPath,
				Source:     c.Entry.SourcePath,
				SourceName: extractSourceDir(c.Entry),
				Status:     c.Status.String(),
			})
		}
		for _, c := range tree.Conflicts {
			payload.Conflicts = append(payload.Conflicts, conflictJSON{Target: c.TargetPath, Sources: c.Sources})
		}
		slices.SortFunc(payload.Conflicts, func(a, b conflictJSON) int { return strings.Compare(a.Target, b.Target) })
		for _, s := range pendingScripts {
			payload.Scripts = append(payload.Scripts, pendingScriptJSON{
				Name:        s.Name,
				Frequency:   s.Frequency.String(),
				Timing:      s.Timing.String(),
				NoConfirm:   s.NoConfirm,
				Description: s.Description,
			})
		}
		for _, h := range pendingHooks {
			payload.Hooks = append(payload.Hooks, pendingHookJSON{
				Name:        h.Name,
				Files:       orEmpty(h.Files),
				NoConfirm:   !h.Confirms(),
				Description: h.Description,
			})
		}
		for _, m := range pendingPackages {
			payload.Packages = append(payload.Packages, missingPackagesJSON{Manager: m.manager, Missing: m.packages})
		}
		return printJSON(payload)
	}

	if short {
		return printShortStatus(filteredChanges, orphans, pendingScripts, pendingSecrets)
	}

	if len(filteredChanges) == 0 && len(orphans) == 0 && len(pendingScripts) == 0 &&
		len(pendingHooks) == 0 && pendingSecrets == 0 && len(pendingPackages) == 0 {
		fmt.Println(color.GreenString("Everything is up to date"))
		return nil
	}

	printChanges(filteredChanges)

	if len(orphans) > 0 {
		fmt.Fprintf(os.Stderr, "\n%s orphaned files (no longer in source):\n", color.YellowString("Warning:"))
		for _, o := range orphans {
			fmt.Fprintf(os.Stderr, "  - %s\n", util.ShortenPath(o))
		}
		fmt.Fprintln(os.Stderr, "Run 'mate forget <path>' to remove from tracking, or delete the target file.")
	}

	if len(pendingScripts) > 0 {
		fmt.Println("\n" + bold("Pending scripts:"))
		for _, s := range pendingScripts {
			timing := "before"
			if s.Timing == scripts.TimingAfter {
				timing = "after"
			}
			noconfirm := ""
			if s.NoConfirm {
				noconfirm = ", noconfirm"
			}
			fmt.Printf("  %s (%s, %s%s)\n", s.Name, s.Frequency, timing, noconfirm)
			if s.Description != "" {
				fmt.Printf("      %s\n", s.Description)
			}
		}
	}

	if len(pendingHooks) > 0 {
		fmt.Println("\n" + bold("Pending hooks:"))
		for _, h := range pendingHooks {
			noconfirm := ""
			if !h.Confirms() {
				noconfirm = ", noconfirm"
			}
			fmt.Printf("  %s (%s%s)\n", h.Name, hooks.FileCount(len(h.Files)), noconfirm)
			if h.Description != "" {
				fmt.Printf("      %s\n", h.Description)
			}
		}
	}

	if len(pendingPackages) > 0 {
		fmt.Println("\n" + bold("Missing packages:"))
		for _, p := range pendingPackages {
			fmt.Printf("  %s: %s\n", p.manager, strings.Join(p.packages, ", "))
		}
	}

	if pendingSecrets > 0 {
		fmt.Printf("\n%s\n  %d secrets need refresh (run 'mate secrets update')\n", bold("Secrets:"), pendingSecrets)
	}

	if len(result.Skipped) > 0 {
		fmt.Fprintf(os.Stderr, "\n%s %d file(s) skipped (permission denied, use --sudo to check)\n", color.YellowString("Warning:"), len(result.Skipped))
	}

	return nil
}

// printChanges lists file changes with their markers, as status and apply show them.
func printChanges(changes []*target.Change) {
	if len(changes) == 0 {
		return
	}
	maxTargetLen := 0
	for _, c := range changes {
		targetDisplay := util.ShortenPath(c.Entry.TargetPath)
		if len(targetDisplay) > maxTargetLen {
			maxTargetLen = len(targetDisplay)
		}
	}

	fmt.Printf("  %-*s  %s\n", maxTargetLen, "TARGET", "SOURCE")
	for _, c := range changes {
		targetDisplay := util.ShortenPath(c.Entry.TargetPath)
		sourceDir := extractSourceDir(c.Entry)
		fmt.Printf("%s %-*s  %s\n", c.Status.Marker(), maxTargetLen, targetDisplay, sourceDir)
	}
}

func printShortStatus(changes []*target.Change, orphans []string, pending scripts.Scripts, pendingSecrets int) error {
	var added, modified, conflicts, imports int
	for _, c := range changes {
		switch c.Status {
		case target.StatusNew:
			added++
		case target.StatusModified:
			modified++
		case target.StatusConflict:
			conflicts++
		case target.StatusImport:
			imports++
		}
	}

	// No changes = no output (for statusline to hide)
	if added == 0 && modified == 0 && conflicts == 0 && imports == 0 &&
		len(orphans) == 0 && len(pending) == 0 && pendingSecrets == 0 {
		return nil
	}

	var parts []string
	if added > 0 {
		parts = append(parts, fmt.Sprintf("+%d", added))
	}
	if modified > 0 {
		parts = append(parts, fmt.Sprintf("~%d", modified))
	}
	if conflicts > 0 {
		parts = append(parts, fmt.Sprintf("!%d", conflicts))
	}
	if imports > 0 {
		parts = append(parts, fmt.Sprintf("<%d", imports))
	}
	if len(orphans) > 0 {
		parts = append(parts, fmt.Sprintf("?%d", len(orphans)))
	}
	if len(pending) > 0 {
		parts = append(parts, fmt.Sprintf("*%d", len(pending)))
	}
	if pendingSecrets > 0 {
		parts = append(parts, fmt.Sprintf("s%d", pendingSecrets))
	}

	fmt.Println(strings.Join(parts, " "))
	return nil
}

func extractSourceDir(entry *source.Entry) string {
	return filepath.Base(entry.SourceDir)
}

// changedSources collects the sources with pending changes, and their targets,
// which is what schedules #onchange scripts.
func changedSources(changes []*target.Change) scripts.ChangedSources {
	var changed scripts.ChangedSources
	for _, c := range changes {
		changed.Add(c.Entry.SourceDir, c.Entry.TargetPath)
	}
	return changed
}
