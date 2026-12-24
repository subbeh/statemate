package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"charm.land/huh/v2"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/secrets"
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

  mate apply <path>        apply that file, or the files under that directory
                           -- no scripts, no packages, no secret fetch; hooks
                           still run
  mate apply -s <source>   apply that source's files, run its scripts, and
                           prompt for its packages

A path is a path like any other: absolute, under ~, or relative to the current
directory, and a relative path that is not there is also looked up in the source
directory. It names files by where they are deployed or by their source. A bare
name is not searched for, and --source is the only way to select a source.
Repo-root scripts are not run under --source, since they apply to the whole
repository.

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
skipped with a warning. An #onchange script that was due but did not run stays
pending, and the next full apply offers it again.

Hooks run for the files this apply wrote, after packages and before #after
scripts, and are confirmed the same way. A failed hook does not stop the
others, but the apply exits non-zero. A hook that did not run, or failed, stays
pending and is offered again on the next apply; [s]kip settles it. See
'mate hooks'.

Any other step that fails stops the apply. The files written until then stay,
their hooks stay pending, and the next apply goes on from there.

Missing secrets are fetched before anything is written. Missing packages are
offered for install after the files are written, once per package manager and
with the same question as scripts (without [s]kip). When one manager fails, the
others still install before the apply stops.

#before scripts may change variables or source files, so the sources are read
again after them. Changes that were not listed before are then listed, with the
same question: [n]o leaves them for the next apply and goes on with the rest.
--clean removes only the orphans listed at the start.

A target changed outside mate is a conflict, and is confirmed on its own:
[o]verwrite, [i]mport into the source, [s]kip, [d]iff, or [a]bort. These
questions come before any script runs or file is written, so [a]bort changes
nothing. --force overwrites without asking, and --dry-run only lists conflicts.
Without a terminal to ask on, a conflict is left alone and the rest is applied,
but the apply exits non-zero.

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

var applyFlags applyOptions

func init() {
	rootCmd.AddCommand(applyCmd)
	applyCmd.Flags().BoolVar(&applyFlags.dryRun, "dry-run", false, "show what would be done without making changes")
	applyCmd.Flags().BoolVar(&applyFlags.force, "force", false, "overwrite conflicting targets and auto-confirm scripts, hooks and package installs")
	applyCmd.Flags().BoolVar(&applyFlags.noScripts, "no-scripts", false, "skip all scripts")
	applyCmd.Flags().BoolVar(&applyFlags.noConfirm, "noconfirm", false, "apply without listing the changes and asking first")
	applyCmd.Flags().BoolVar(&applyFlags.clean, "clean", false, "also remove orphaned files")
	applyCmd.Flags().BoolVarP(&applyFlags.list, "list", "l", false, "list every file written, and with --dry-run the files and steps of each hook")
	addScopeFlag(applyCmd)
}

func runApply(cmd *cobra.Command, args []string) error {
	return applyWith(cmd, args, applyFlags)
}

func fetchMissingSecrets(env *plan.Env, sourcePaths []string, dryRun, list bool) error {
	mgr := env.Secrets
	items := referencedSecrets(env, sourcePaths)
	if len(items) == 0 {
		return nil
	}

	// Otherwise the cache reads as empty, and every secret as missing.
	if err := env.Enc.LoadIdentity(); err != nil {
		return fmt.Errorf("reading the secrets cache: %w", err)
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
func confirmApply(question string, changes []*target.Change, orphans []string, tmplCtx *template.Context, enc *encrypt.AgeEncryptor, diffTool string) (bool, map[string]bool, error) {
	for {
		fmt.Printf("\n%s [Y/n/d/s] ", question)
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

// warnUnasked lists the scripts, hooks and package installs that were skipped for
// want of a terminal. They stay due, so an apply offers them again.
func warnUnasked(gate *scripts.Gate) {
	if len(gate.Unasked) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "\n%s skipped without a terminal to confirm on:\n", color.YellowString("Warning:"))
	for _, u := range gate.Unasked {
		fmt.Fprintf(os.Stderr, "  - %s\n", u)
	}
	fmt.Fprintln(os.Stderr, "The next 'mate apply' offers them again, or goes ahead without asking with --force.\n--no-scripts skips scripts and hooks without this warning.")
}
