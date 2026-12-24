package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/hooks"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/scripts"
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
	// allSources are the profile's sources, sources those inside the scope.
	allSources, sources []string
	hookSet             hooks.Set
	scripts             scripts.Scripts
	applier             *target.Applier
	executor            *scripts.Executor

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
	// apply deploys #enc files and fetches secrets, so an identity that fails to
	// load stops it up front rather than at the first file that needs it.
	if err := env.CheckDecrypt(); err != nil {
		return fmt.Errorf("setting up encryption: %w", err)
	}
	scope, err := scopeFrom(cmd, args)
	if err != nil {
		return err
	}
	return (&applySession{applyOptions: opts, env: env, scope: scope}).run()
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
	err = errors.Join(err, s.problems())
	s.printSummary(err != nil)
	return err
}

// prepare works out what there is to do. It changes nothing, apart from fetching
// missing secrets into their cache.
func (s *applySession) prepare() error {
	env := s.env
	s.allSources = env.SourcePaths
	s.sources = s.scope.FilterSourcePaths(s.allSources)

	// Fetch missing secrets before scanning: a source's .mate.yaml is rendered
	// during the scan, and one that generates files from secrets fails to
	// render on a fresh machine whose cache does not have them yet. Discovery
	// reads .mate.yaml unrendered, so it does not depend on the cache itself.
	//
	// A file-scoped run deploys files and nothing else, so it does not reach
	// out to fetch secrets. Source scope still does, since its templates may
	// need them.
	if env.Secrets != nil && s.scope.Path == "" {
		if err := fetchMissingSecrets(env.Config, env.Secrets, env.Enc, env.Profile, s.sources, s.dryRun, s.list); err != nil {
			return err
		}
	}

	var err error
	if s.plan, err = env.Plan(); err != nil {
		return err
	}
	if s.plan.Tree.HasConflicts() {
		printConflicts(s.plan.Tree, color.RedString("Error:"))
		return fmt.Errorf("resolve conflicts before applying")
	}

	// Orphans come from the full tree: once narrowed, every file outside the
	// scope would look orphaned.
	if s.clean {
		if s.orphans, err = s.plan.Orphans(); err != nil {
			return err
		}
	}
	if err := s.plan.Narrow(s.scope); err != nil {
		return err
	}

	// Collect hooks before running scripts or writing files, so a broken hook
	// stops the apply before it has done anything. They come from every active
	// source, also in a scoped run, since a script: step may name a script
	// anywhere in the repository; only the files that are written decide which of
	// them trigger. Of the scripts, only those the scope allows run by themselves.
	hookSet, discovered, err := collectHooks(env.Config, s.allSources, env.Scanner)
	if err != nil {
		return err
	}
	s.hookSet = hookSet
	s.scripts = scopedScripts(discovered, s.scope).Automatic().ByProfile(env.Chain)

	if s.db, err = s.plan.DB(); err != nil {
		return err
	}
	if s.orphans, err = scopedOrphans(s.orphans, s.scope, s.db, s.allSources, env.Config.SourceDir()); err != nil {
		return err
	}

	// Compute pending changes before applying anything, so #onchange scripts see
	// the same set whether they run #before or #after -- once apply has written
	// the files there are no pending changes left to detect.
	if s.pending, err = s.plan.Changes(false); err != nil {
		return err
	}
	// Ask for sudo now, so targets only root can read are listed and confirmed too.
	if !s.dryRun && len(s.pending.Skipped) > 0 {
		if s.pending, err = s.plan.Changes(true); err != nil {
			return err
		}
	}

	s.applier = target.NewApplier(s.db, env.TmplCtx, env.Enc, s.dryRun, s.force, s.list)
	s.applier.DiffTool = env.Config.DiffTool
	s.applier.OnWritten = func(e *source.Entry) error {
		return s.noteChange(hookChanges([]*source.Entry{e}, s.allSources)[0])
	}
	return nil
}

// confirm asks whether to apply the listed changes, and what to do with each
// conflict among them. Declining is not an error.
func (s *applySession) confirm() (bool, error) {
	if s.dryRun {
		return true, nil
	}
	if !s.noConfirm && !s.autoConfirm() && (len(s.pending.Changes) > 0 || len(s.orphans) > 0) {
		printChanges(s.pending.Changes)
		for _, o := range s.orphans {
			fmt.Printf("%s %s\n", color.RedString("-"), util.ShortenPath(o))
		}
		ok, selection, err := confirmApply(s.pending.Changes, s.orphans, s.env.TmplCtx, s.env.Enc, s.env.Config.DiffTool)
		if errors.Is(err, util.ErrInterrupted) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("no terminal to confirm on; use --noconfirm to apply without asking")
		}
		if !ok {
			return false, nil
		}
		if selection != nil {
			s.plan.Tree = s.plan.Tree.Select(selection)
			s.pending.Changes = slices.DeleteFunc(s.pending.Changes, func(c *target.Change) bool { return !selection[c.Entry.TargetPath] })
			s.orphans = slices.DeleteFunc(s.orphans, func(o string) bool { return !selection[o] })
		}
	}
	return true, s.applier.AskConflicts(s.pending.Changes)
}

func (s *applySession) runBeforeScripts() error {
	s.executor = scripts.NewExecutor(s.db, s.env.TmplCtx, s.dryRun).
		WithConfirmation(s.autoConfirm(), s.noScripts).
		WithChangedSources(changedSources(s.pending.Changes))

	ran, err := s.runScripts(scripts.TimingBefore)
	if err != nil || !ran || s.dryRun {
		return err
	}
	// Reload config and template context, as scripts may generate var_files.
	if err := s.env.Reload(); err != nil {
		return err
	}
	// New variables can turn a file that was up to date into a conflict.
	changes, err := s.plan.Changes(false)
	if err != nil {
		return err
	}
	return s.applier.AskConflicts(changes.Changes)
}

func (s *applySession) runAfterScripts() error {
	_, err := s.runScripts(scripts.TimingAfter)
	return err
}

// runScripts runs the due scripts of one timing, and reports whether there were
// any scripts with it.
func (s *applySession) runScripts(timing scripts.Timing) (bool, error) {
	due := s.scripts.ByTiming(timing)
	if len(due) == 0 {
		return false, nil
	}
	due.Sort()
	if s.dryRun {
		fmt.Println(bold(fmt.Sprintf("Running %s scripts...", timing)))
	}
	res, err := s.executor.Execute(due)
	if err != nil {
		return true, err
	}
	warnSkippedScripts(res)
	return true, nil
}

// writeFiles writes the files and removes the orphans after them, so the hooks
// of both run together. An orphan that cannot be removed does not stop the run.
func (s *applySession) writeFiles() error {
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

// noteChange records the hooks a change triggers as pending right away: the file
// is in place and will not trigger them again, however this run ends.
func (s *applySession) noteChange(c hooks.Change) error {
	s.changed = append(s.changed, c)
	triggered := s.hookSet.Trigger([]hooks.Change{c}, s.env.Chain)
	if s.dryRun || len(triggered) == 0 {
		return nil
	}
	pending, err := s.db.PendingHooks()
	if err != nil {
		return fmt.Errorf("reading pending hooks: %w", err)
	}
	for _, t := range triggered {
		if err := s.db.SetPendingHook(t.Name, append(pending[t.Name], t.Files...)); err != nil {
			return fmt.Errorf("recording pending hook %s: %w", t.Name, err)
		}
	}
	return nil
}

func (s *applySession) installPackages() error {
	return promptMissingPackages(s.env.Config, s.env.Profile, s.sources, s.env.TmplCtx, s.dryRun, s.autoConfirm(), s.scope)
}

// runHooks runs the hooks this run triggered and those an earlier one left
// pending. A hook that fails does not stop the others or the #after scripts.
func (s *applySession) runHooks() error {
	pending, err := s.db.PendingHooks()
	if err != nil {
		return fmt.Errorf("reading pending hooks: %w", err)
	}
	runner := hooks.NewRunner(s.executor, s.env.TmplCtx, hooks.Options{
		DryRun:       s.dryRun,
		Verbose:      s.list,
		Force:        s.autoConfirm(),
		NoScripts:    s.noScripts,
		ProfileChain: s.env.Chain,
	})
	db := s.db
	if s.dryRun {
		db = nil // a dry run neither records nor clears pending hooks
	}
	triggered := s.hookSet.WithPending(s.hookSet.Trigger(s.changed, s.env.Chain), pending, s.env.Chain)
	res, err := runTriggeredHooks(runner, triggered, db, s.list || s.dryRun)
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
