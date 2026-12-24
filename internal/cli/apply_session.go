package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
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
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/target"
	"github.com/subbeh/statemate/internal/util"
)

// applyOptions is what one run of mate apply was asked to do.
type applyOptions struct {
	dryRun    bool
	force     bool
	noScripts bool
	noConfirm bool
	list      bool
	clean     bool
	// yes confirms everything but conflicts, for mate init --yes.
	yes bool
}

func (o applyOptions) autoConfirm() bool { return o.force || o.yes }

// applySession is one run of mate apply, from the first question to the summary.
type applySession struct {
	applyOptions
	env   *plan.Env
	scope plan.Scope

	plan    *plan.Plan
	db      *state.DB
	pending *target.ComputeResult
	orphans []string
	// listed holds each target listed as a change, and whether to apply it.
	listed map[string]bool
	// allSources are the profile's sources, sources those inside the scope.
	allSources, sources []string
	hookSet             hooks.Set
	// scripts may run by themselves in this scope. due also has the ones it leaves
	// out, which stay pending for a full apply.
	scripts, due scripts.Scripts
	applier      *target.Applier
	gate         *scripts.Gate
	executor     *scripts.Executor

	// result is nil until files are written.
	result  *target.ApplyResult
	removed int
	changed []hooks.Change
	// errs are failures that do not stop the run but do fail it.
	errs []error
}

func applyWith(cmd *cobra.Command, args []string, opts applyOptions) error {
	env, err := newEnv(cmd)
	if err != nil {
		return err
	}
	scope, err := scopeFrom(cmd, args)
	if err != nil {
		return err
	}
	gate := &scripts.Gate{DryRun: opts.dryRun, Force: opts.autoConfirm()}
	return (&applySession{applyOptions: opts, env: env, scope: scope, gate: gate}).run()
}

// run goes through the phases of an apply. Every question about a file comes
// before the first one is written. A phase that fails ends the run, and what was
// done until then is still recorded and reported.
func (s *applySession) run() error {
	defer func() {
		if s.plan != nil {
			_ = s.plan.Close()
		}
	}()
	if err := s.prepare(); err != nil {
		return err
	}
	if ok, err := s.confirm(); err != nil || !ok {
		return err
	}

	var err error
	for _, phase := range []func() error{
		s.runBeforeScripts,
		s.writeFiles,
		s.installPackages,
		s.runHooks,
		s.runAfterScripts,
	} {
		if err = phase(); err != nil {
			break
		}
	}
	warnUnasked(s.gate)
	err = errors.Join(err, s.problems())
	s.printSummary(err != nil)
	return err
}

// prepare works out what there is to do.
func (s *applySession) prepare() error {
	env := s.env
	s.allSources = env.SourcePaths
	s.sources = s.scope.FilterSourcePaths(s.allSources)

	var err error
	if s.pending, s.orphans, err = s.scan(); err != nil {
		return err
	}
	if name := s.plan.WholeSource; name != "" {
		fmt.Fprintf(os.Stderr, "Applying the files of %s only; --source %s also runs its scripts and packages\n", name, name)
	}
	s.listed = make(map[string]bool)
	for _, c := range s.pending.Changes {
		s.listed[c.Entry.TargetPath] = true
	}

	s.applier = target.NewApplier(s.db, env.TmplCtx, env.Enc, s.dryRun, s.force, s.list)
	s.applier.DiffTool = env.Config.DiffTool
	s.applier.OnWritten = func(e *source.Entry) error {
		return s.noteChange(hookChanges([]*source.Entry{e}, s.allSources)[0])
	}
	return nil
}

// fetchMissing caches the secrets of refs that are not in the cache yet. A run for
// a path never asks the vault: it fails and names them.
func (s *applySession) fetchMissing(refs *secrets.References) error {
	mgr := s.env.Secrets
	if mgr == nil {
		return nil
	}
	missing, err := mgr.Missing(refs.Items)
	if s.scope.Path != "" {
		if err == nil && len(missing) > 0 {
			err = secrets.NotCached(missing)
		}
		return err
	}
	if err != nil && !errors.Is(err, secrets.ErrUnreadableCache) {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	if s.dryRun {
		fmt.Printf("Would fetch %d missing secrets\n", len(missing))
		return nil
	}

	fmt.Printf("Fetching %d missing secrets...\n", len(missing))
	result, err := mgr.Fetch(missing)
	if result != nil && s.list {
		fmt.Printf("Fetched %d secrets (%d changed, %d unchanged)\n",
			result.Total, result.Changed, result.Unchanged)
	}
	return err
}

// hookReferences are the secrets of the hooks that this run is going to trigger.
func (s *applySession) hookReferences(changes []*target.Change, orphans []string) (*secrets.References, error) {
	refs := secrets.NewReferences(s.env.TmplCtx, s.env.Enc)
	if s.noScripts {
		return refs, nil
	}
	var entries []*source.Entry
	for _, c := range changes {
		entries = append(entries, c.Entry)
	}
	changed := hookChanges(entries, s.allSources)
	for _, o := range orphans {
		changed = append(changed, orphanChange(s.db, o, s.allSources))
	}
	triggered, err := s.triggered(changed)
	for _, t := range triggered {
		t.AddReferences(refs, t.Files, s.env.Chain)
	}
	return refs, err
}

// triggered are the hooks that changes trigger and those an earlier run left pending.
func (s *applySession) triggered(changes []hooks.Change) ([]*hooks.Triggered, error) {
	pending, err := s.db.PendingHooks()
	if err != nil {
		return nil, fmt.Errorf("reading pending hooks: %w", err)
	}
	return s.hookSet.WithPending(s.hookSet.Trigger(changes, s.env.Chain), pending, s.env.Chain), nil
}

// scan reads the sources and returns the changes and orphans in scope. It changes
// nothing, apart from fetching missing secrets into their cache.
func (s *applySession) scan() (*target.ComputeResult, []string, error) {
	env := s.env

	// Fetch missing secrets before scanning: a source's .mate.yaml is rendered
	// during the scan, and one that generates files from secrets fails to
	// render on a fresh machine whose cache does not have them yet. Discovery
	// reads .mate.yaml unrendered, so it does not depend on the cache itself.
	//
	// A file-scoped run deploys files and nothing else, so it does not reach
	// out to fetch secrets. Source scope still does, since its templates may
	// need them.
	if s.scope.Path == "" {
		if err := s.fetchMissing(env.References(s.scope)); err != nil {
			return nil, nil, err
		}
	}

	var err error
	if s.plan == nil {
		s.plan, err = env.Plan()
	} else {
		err = s.plan.Rescan()
	}
	if err != nil {
		return nil, nil, err
	}
	if s.plan.Tree.HasConflicts() {
		printConflicts(s.plan.Tree, color.RedString("Error:"))
		return nil, nil, fmt.Errorf("resolve conflicts before applying")
	}

	if err := s.plan.Narrow(s.scope, s.clean); err != nil {
		return nil, nil, err
	}

	// Collect hooks before running scripts or writing files, so a broken hook
	// stops the apply before it has done anything. They come from every active
	// source, also in a scoped run, since a script: step may name a script
	// anywhere in the repository; only the files that are written decide which of
	// them trigger. Of the scripts, only those the scope allows run by themselves.
	hookSet, discovered, err := collectHooks(env.Config, s.allSources, env.Scanner)
	if err != nil {
		return nil, nil, err
	}
	s.hookSet = hookSet
	s.due = discovered.Automatic().ByProfile(env.Chain)
	s.scripts = scopedScripts(s.due, s.scope)

	if s.db, err = s.plan.DB(); err != nil {
		return nil, nil, err
	}
	var orphans []string
	if s.clean {
		if orphans, err = s.plan.Orphans(); err != nil {
			return nil, nil, err
		}
	}

	changes, err := s.plan.Changes(false)
	if err != nil {
		return nil, nil, env.NameMissing(err, func() *secrets.References {
			// Here a file that needs a missing secret counts as changed.
			refs := secrets.NewReferences(env.TmplCtx, env.Enc)
			if pending, err := s.plan.Pending(); err == nil {
				refs, _ = s.hookReferences(pending.Changes, orphans)
			}
			return refs
		})
	}
	// Ask for sudo now, so targets only root can read are listed and confirmed too.
	// Not again for the ones it was refused for.
	unasked := func(path string) bool { return s.pending == nil || !slices.Contains(s.pending.Skipped, path) }
	if !s.dryRun && slices.ContainsFunc(changes.Skipped, unasked) {
		if changes, err = s.plan.Changes(true); err != nil {
			return nil, nil, err
		}
	}

	// Hooks render after the files are written, too late to find a secret missing.
	refs, err := s.hookReferences(changes.Changes, orphans)
	if err != nil {
		return nil, nil, err
	}
	// Without a scope a dry run has already counted them.
	if !s.dryRun || !s.scope.IsZero() {
		if err := s.fetchMissing(refs); err != nil {
			return nil, nil, err
		}
	}
	return changes, orphans, nil
}

func (s *applySession) asks() bool { return !s.noConfirm && !s.autoConfirm() }

// confirm asks whether to apply the listed changes, and what to do with each
// conflict among them. Declining is not an error.
func (s *applySession) confirm() (bool, error) {
	if s.dryRun {
		return true, nil
	}
	if s.asks() && (len(s.pending.Changes) > 0 || len(s.orphans) > 0) {
		ok, err := s.ask("Apply these changes?", s.pending.Changes, s.orphans)
		if errors.Is(err, util.ErrInterrupted) {
			return false, nil
		}
		if err != nil || !ok {
			return false, err
		}
		s.plan.Tree = s.plan.Tree.Select(s.listed)
		s.pending.Changes = slices.DeleteFunc(s.pending.Changes, s.leftOut)
		s.orphans = slices.DeleteFunc(s.orphans, func(o string) bool { return !s.listed[o] })
	}
	return true, s.applier.AskConflicts(s.pending.Changes)
}

// ask lists changes and asks whether to apply them, and notes the answer for each.
func (s *applySession) ask(question string, changes []*target.Change, orphans []string) (bool, error) {
	printChanges(changes)
	for _, o := range orphans {
		fmt.Printf("%s %s\n", color.RedString("-"), util.ShortenPath(o))
	}
	ok, selection, err := confirmApply(question, changes, orphans, s.env.TmplCtx, s.env.Enc, s.env.Config.DiffTool)
	if errors.Is(err, util.ErrInterrupted) {
		return false, err
	}
	if err != nil {
		return false, fmt.Errorf("no terminal to confirm on; use --noconfirm to apply without asking")
	}
	for _, c := range changes {
		s.listed[c.Entry.TargetPath] = ok
	}
	for _, o := range orphans {
		s.listed[o] = ok
	}
	maps.Copy(s.listed, selection)
	return ok, nil
}

func (s *applySession) leftOut(c *target.Change) bool {
	apply, listed := s.listed[c.Entry.TargetPath]
	return listed && !apply
}

func (s *applySession) runBeforeScripts() error {
	s.executor = scripts.NewExecutor(s.db, s.env.TmplCtx, s.gate).
		WithChangedSources(changedSources(s.pending.Changes))

	ran, err := s.runScripts(scripts.TimingBefore)
	if err != nil || !ran || s.dryRun {
		return err
	}
	return s.rescan()
}

// rescan reads the config and sources again, since #before scripts may have
// changed them, and asks about the changes that were not listed before.
func (s *applySession) rescan() error {
	if err := s.env.Reload(); err != nil {
		return err
	}
	found, orphans, err := s.scan()
	if err != nil {
		return err
	}
	// An orphan that a script restored is deployed again. A new one was not
	// confirmed, and waits for the next run.
	s.orphans = slices.DeleteFunc(s.orphans, func(o string) bool { return !slices.Contains(orphans, o) })

	extra := slices.DeleteFunc(slices.Clone(found.Changes), func(c *target.Change) bool {
		_, listed := s.listed[c.Entry.TargetPath]
		return listed
	})
	if len(extra) > 0 && s.asks() {
		fmt.Println("\nThe #before scripts led to more changes:")
		if _, err := s.ask("Apply these too?", extra, nil); err != nil {
			return err
		}
	}
	s.plan.Tree = s.plan.Tree.Select(s.listed)
	// Kept with the first list, which #onchange scripts wait for even when a
	// #before script settled a change itself.
	s.pending.Changes = append(s.pending.Changes, slices.DeleteFunc(extra, s.leftOut)...)
	s.executor.WithChangedSources(changedSources(s.pending.Changes))

	return s.applier.AskConflicts(slices.DeleteFunc(found.Changes, s.leftOut))
}

func (s *applySession) runAfterScripts() error {
	_, err := s.runScripts(scripts.TimingAfter)
	return err
}

// runScripts runs the due scripts of one timing, and reports whether there were
// any scripts with it.
func (s *applySession) runScripts(timing scripts.Timing) (bool, error) {
	due := s.scripts.ByTiming(timing)
	if len(due) == 0 || s.noScripts {
		return false, nil
	}
	due.Sort()
	if s.dryRun {
		fmt.Println(bold(fmt.Sprintf("Running %s scripts...", timing)))
	}
	_, err := s.executor.Execute(due)
	return true, err
}

// writeFiles writes the files and removes the orphans after them, so the hooks
// of both run together. An orphan that cannot be removed does not stop the run.
func (s *applySession) writeFiles() error {
	if !s.dryRun {
		if err := s.executor.MarkPending(s.due); err != nil {
			return err
		}
	}
	var err error
	if s.result, err = s.applier.Apply(s.plan.Tree); err != nil {
		return err
	}
	for _, o := range s.orphans {
		var c hooks.Change
		if s.dryRun {
			fmt.Printf("Would remove %s\n", util.ShortenPath(o))
			c = orphanChange(s.db, o, s.allSources)
		} else if c, err = removeOrphan(s.db, o, s.allSources); err != nil {
			fmt.Fprintf(os.Stderr, "%s %v\n", color.RedString("Error:"), err)
			s.errs = append(s.errs, err)
			continue
		}
		s.removed++
		if err := s.noteChange(c); err != nil {
			return err
		}
	}
	return nil
}

func (s *applySession) noteChange(c hooks.Change) error {
	s.changed = append(s.changed, c)
	if s.dryRun {
		return nil
	}
	return recordPendingHooks(s.hookSet, s.env.Chain, s.db, c)
}

func (s *applySession) installPackages() error {
	// A file-scoped run touches files only.
	if s.scope.Path != "" {
		return nil
	}
	// Failing to check packages does not fail an apply whose files are already
	// written, but a broken .mate.yaml must not make them disappear without a word.
	results, err := packages.ComputeSync(s.env.Config, s.env.Profile, s.sources,
		packages.WithDirConfigRenderer(plan.DirConfigRenderer(s.env.TmplCtx)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n%s skipping packages: %v\n", color.YellowString("Warning:"), err)
		return nil
	}
	_ = warnUnchecked(results)
	return installMissing(results, s.env.Config.AURHelper, s.scope, s.gate)
}

// runHooks runs the hooks this run triggered and those an earlier one left
// pending. A hook that fails does not stop the others or the #after scripts.
func (s *applySession) runHooks() error {
	if s.noScripts {
		return nil
	}
	triggered, err := s.triggered(s.changed)
	if err != nil {
		return err
	}
	runner := hooks.NewRunner(s.executor, s.env.TmplCtx, hooks.Options{
		Verbose:      s.list,
		ProfileChain: s.env.Chain,
	})
	res, err := runTriggeredHooks(runner, triggered, s.db, s.list || s.dryRun)
	s.errs = append(s.errs, res.Err())
	return err
}

// problems are the failures that did not stop the run, and the files left alone.
func (s *applySession) problems() error {
	errs := slices.Clone(s.errs)
	if s.result != nil && !s.dryRun {
		if left := s.result.Conflicts; len(left) > 0 {
			errs = append(errs, fmt.Errorf("conflicts left alone, since nobody answered them (run mate apply in a terminal, or use --force to overwrite): %s", strings.Join(left, ", ")))
		}
		if left := s.result.Unreadable; len(left) > 0 {
			errs = append(errs, fmt.Errorf("not applied, since the current content could not be read even with sudo (use --force to overwrite): %s", strings.Join(left, ", ")))
		}
	}
	return errors.Join(errs...)
}

func (s *applySession) printSummary(failed bool) {
	r := s.result
	if r == nil {
		return
	}
	if s.dryRun {
		fmt.Printf("\nDry run: %d files would be applied", r.Applied)
		for _, n := range []struct {
			count int
			what  string
		}{{r.Imported, "imported"}, {s.removed, "removed"}, {len(r.Conflicts), "in conflict"}} {
			if n.count > 0 {
				fmt.Printf(", %d %s", n.count, n.what)
			}
		}
		fmt.Printf(", %d unchanged\n", r.Skipped)
		if n := len(r.Unreadable); n > 0 {
			fmt.Fprintf(os.Stderr, "%s %d file(s) skipped (permission denied, apply asks for sudo)\n", color.YellowString("Warning:"), n)
		}
		return
	}

	var parts []string
	if r.Applied > 0 {
		parts = append(parts, fmt.Sprintf("applied %d", r.Applied))
	}
	if r.Imported > 0 {
		parts = append(parts, fmt.Sprintf("imported %d", r.Imported))
	}
	if s.removed > 0 {
		parts = append(parts, fmt.Sprintf("removed %d", s.removed))
	}
	if r.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d unchanged", r.Skipped))
	}
	switch {
	case len(parts) > 0 && failed:
		fmt.Println(strings.Join(parts, ", "))
	case len(parts) > 0:
		fmt.Println(color.GreenString(strings.Join(parts, ", ")))
	case !failed:
		fmt.Println("Nothing to do")
	}
}
