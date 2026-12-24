package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/tw"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/packages"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/util"
)

var packagesCmd = &cobra.Command{
	Use:   "packages",
	Short: "Manage packages",
	Long:  "Declarative package management across package managers",
}

var packagesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List packages and whether they are installed",
	Long: `List declared packages across configured package managers, and whether each
is installed. Each manager's packages are sorted by name.

Packages can be defined in:
  - mate.yaml packages (global packages)
  - mate.yaml profiles.<name>.packages, for the active profile and every
    profile it extends
  - <source>/.mate.yaml packages, for each active source
  - Files listed under 'include', either top-level (global) or in a
    profile's 'include' (part of that profile)

The SOURCE column shows where each package is declared: config, profile:<name>,
or the source directory.

Use --all to show extra packages not in config. Detecting extras means listing
every installed package, which is noticeably slower, so it is only done when
--all is given.
Use --descriptions to show package descriptions. A description of <unknown> means the
package manager does not recognise the name at all, usually a typo or a package
that only exists on another platform; an empty description means the package
exists but publishes none.`,
	RunE: runPackagesList,
}

var packagesApplyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Install missing packages",
	Long: `Install packages that are declared but not installed.

Each package manager's install is confirmed separately, as in 'mate apply':
Enter or [y]es installs, [n]o goes on to the next manager, [a]ll installs the
rest without asking, and [q]uit stops. When one manager fails, the others still
install and the command exits non-zero.

Use --prune to also remove installed packages that are not in config, once
everything is installed. Removals are asked about separately, and only [y]es
removes: Enter and an earlier [a]ll do not.

Use -y/--yes (or --noconfirm) to confirm both installs and removals. Without a
terminal to ask on, nothing is changed without it.`,
	RunE: runPackagesApply,
}

var (
	packagesAutoConfirm  bool
	packagesShowAll      bool
	packagesDescriptions bool
	packagesPrune        bool
)

func init() {
	rootCmd.AddCommand(packagesCmd)
	packagesCmd.AddCommand(packagesListCmd)
	supportJSON(packagesListCmd)
	packagesCmd.AddCommand(packagesApplyCmd)

	packagesListCmd.Flags().BoolVar(&packagesShowAll, "all", false, "also show extra packages not in config")
	packagesListCmd.Flags().BoolVarP(&packagesDescriptions, "descriptions", "d", false, "show package descriptions")
	packagesApplyCmd.Flags().BoolVarP(&packagesAutoConfirm, "yes", "y", false, "auto-confirm all changes")
	packagesApplyCmd.Flags().BoolVar(&packagesAutoConfirm, "noconfirm", false, "same as --yes")
	packagesApplyCmd.Flags().BoolVar(&packagesPrune, "prune", false, "remove packages not in config (dangerous)")
}

func runPackagesList(cmd *cobra.Command, args []string) error {
	env, err := newEnv(cmd)
	if err != nil {
		return err
	}
	cfg := env.Config

	results, err := packages.ComputeSync(cfg, env.Profile, env.SourcePaths,
		packages.WithVerbose(packagesDescriptions), packages.WithExtras(packagesShowAll),
		packages.WithDirConfigRenderer(plan.DirConfigRenderer(env.TmplCtx)))
	if err != nil {
		return fmt.Errorf("computing sync: %w", err)
	}

	if wantsJSON(cmd) {
		return printJSON(packagesPayload(results))
	}

	if len(results) == 0 {
		managers := packages.GetAvailableManagersWithHelper(cfg.AURHelper)
		if len(managers) == 0 {
			fmt.Println("No package managers available")
		} else {
			fmt.Println("No packages configured")
		}
		return nil
	}
	_ = warnUnchecked(results)

	var data [][]string
	for _, result := range results {
		for _, s := range result.Statuses {
			if s.Status == packages.StatusExtra && !packagesShowAll {
				continue
			}

			var indicator string
			switch s.Status {
			case packages.StatusInstalled:
				indicator = color.GreenString("✓")
			case packages.StatusMissing:
				indicator = color.RedString("+")
			case packages.StatusExtra:
				indicator = color.YellowString("-")
			}

			source := strings.Join(s.Sources, ", ")
			row := []string{indicator, s.Name, result.Manager, source}
			if packagesDescriptions {
				// A package the manager does not recognise is called out, since a
				// blank description would look like the package merely has none --
				// hiding a name that can never be installed, such as a typo or a
				// Linux-only package declared for every platform.
				desc := s.Description
				if s.DescriptionUnknown {
					desc = color.YellowString("<unknown>")
				}
				row = append(row, desc)
			}
			data = append(data, row)
		}
	}

	header := []string{"", "PACKAGE", "MANAGER", "SOURCE"}
	alignment := tw.Alignment{tw.AlignCenter, tw.AlignLeft, tw.AlignLeft, tw.AlignLeft}
	if packagesDescriptions {
		header = append(header, "DESCRIPTION")
		alignment = append(alignment, tw.AlignLeft)
	}

	var buf bytes.Buffer
	table := tablewriter.NewTable(&buf,
		tablewriter.WithHeader(header),
		tablewriter.WithAlignment(alignment),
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

	scanner := bufio.NewScanner(&buf)
	for scanner.Scan() {
		fmt.Println(strings.TrimRight(scanner.Text(), " "))
	}

	// Reporting how many extras exist would mean listing every installed package,
	// which is the slow half of a sync (about a second for brew). The hint is
	// static so the common case stays fast.
	if !packagesShowAll {
		fmt.Println("\nUse --all to also show packages not in config.")
	}

	return nil
}

func packagesPayload(results []packages.SyncResult) []managerJSON {
	payload := []managerJSON{}
	for _, r := range results {
		m := managerJSON{Manager: r.Manager, Packages: []packageJSON{}}
		if r.Err != nil {
			m.Error = r.Err.Error()
		}
		for _, s := range r.Statuses {
			m.Packages = append(m.Packages, packageJSON{
				Name:               s.Name,
				Status:             s.Status.String(),
				Sources:            orEmpty(s.Sources),
				Description:        s.Description,
				DescriptionUnknown: s.DescriptionUnknown,
			})
		}
		payload = append(payload, m)
	}
	return payload
}

func runPackagesApply(cmd *cobra.Command, args []string) error {
	env, err := newEnv(cmd)
	if err != nil {
		return err
	}
	cfg := env.Config

	results, err := packages.ComputeSync(cfg, env.Profile, env.SourcePaths,
		packages.WithExtras(packagesPrune), packages.WithDirConfigRenderer(plan.DirConfigRenderer(env.TmplCtx)))
	if err != nil {
		return fmt.Errorf("computing sync: %w", err)
	}

	if len(results) == 0 {
		managers := packages.GetAvailableManagersWithHelper(cfg.AURHelper)
		if len(managers) == 0 {
			fmt.Println("No package managers available")
		} else {
			fmt.Println("No packages configured")
		}
		return nil
	}
	unchecked := warnUnchecked(results)

	if !slices.ContainsFunc(results, func(r packages.SyncResult) bool {
		return len(r.Missing())+len(r.Extra()) > 0
	}) {
		if unchecked == nil {
			fmt.Println(color.GreenString("All packages are in sync"))
		}
		return unchecked
	}

	gate := &scripts.Gate{Force: packagesAutoConfirm}
	// What is missing may replace what is extra, so a failed install keeps both.
	if err := installMissing(results, cfg.AURHelper, plan.Scope{}, gate); err != nil {
		return errors.Join(unchecked, err)
	}
	unasked, err := removeExtras(results, cfg.AURHelper, packagesAutoConfirm)
	if err != nil {
		return errors.Join(unchecked, err)
	}
	if unasked = append(gate.Unasked, unasked...); len(unasked) > 0 {
		return errors.Join(unchecked, fmt.Errorf("no terminal to confirm on; use -y to go ahead with:\n  - %s", strings.Join(unasked, "\n  - ")))
	}
	return unchecked
}

// installMissing offers the missing packages in scope to the gate, per manager.
// One that fails does not stop the others.
func installMissing(results []packages.SyncResult, aurHelper string, scope plan.Scope, gate *scripts.Gate) error {
	var errs []error
	announce := gate.DryRun
	for _, result := range results {
		// Under --source, install only what that source declares. Filter the
		// statuses (which carry the contributing source) rather than the names.
		missing := missingNames(scopedPackages(result.Statuses, scope))
		if len(missing) == 0 {
			continue
		}
		if announce {
			fmt.Println(bold("Installing packages..."))
			announce = false
		}
		title := packagesTitle(result.Manager, missing)
		answer, err := gate.Ask(scripts.Step{Verb: "install", Title: title})
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		if answer != scripts.Run {
			continue
		}
		errs = append(errs, changePackages("install", title, result.Manager, aurHelper, missing))
	}
	return errors.Join(errs...)
}

// removeExtras asks about the packages that nothing declares, per manager. It
// returns those it could not ask about for want of a terminal.
//
// It does not use the gate: an [a]ll meant for installs must not remove anything.
func removeExtras(results []packages.SyncResult, aurHelper string, force bool) (unasked []string, err error) {
	var errs []error
	for _, result := range results {
		extra := result.Extra()
		if len(extra) == 0 {
			continue
		}
		title := packagesTitle(result.Manager, extra)
		if !force {
			if !scripts.IsInteractive() {
				unasked = append(unasked, "remove "+title)
				continue
			}
			fmt.Printf("\n%s Not in config: %s\n", color.YellowString("Warning:"), title)
			ok, err := util.Confirm("REMOVE from this machine? [y/N] ", false)
			if err != nil {
				return nil, errors.Join(append(errs, err)...)
			}
			if !ok {
				continue
			}
		}
		errs = append(errs, changePackages("remove", title, result.Manager, aurHelper, extra))
	}
	return unasked, errors.Join(errs...)
}

// changePackages installs or removes packages with their manager.
func changePackages(verb, title, managerName, aurHelper string, names []string) error {
	manager, err := packages.GetManager(managerName, aurHelper)
	if err != nil {
		return err
	}
	change, done := manager.Install, "installed"
	if verb == "remove" {
		change, done = manager.Uninstall, "uninstalled"
	}
	fmt.Printf("%s %s\n", color.CyanString(">>> "+verb+":"), title)
	if err := change(names); err != nil {
		return fmt.Errorf("could not %s %s: %w", verb, title, err)
	}
	slog.Info(done, "manager", managerName, "packages", names)
	return nil
}

func packagesTitle(manager string, names []string) string {
	noun := "packages"
	if len(names) == 1 {
		noun = "package"
	}
	return manager + " " + noun + " " + strings.Join(names, ", ")
}

func uncheckedMessage(r packages.SyncResult) string {
	return fmt.Sprintf("skipping %s packages: %v", r.Manager, r.Err)
}

// warnUnchecked names the managers that could not tell what is installed, and
// returns an error for a caller that must not go on without them.
func warnUnchecked(results []packages.SyncResult) error {
	var names []string
	for _, r := range results {
		if r.Err != nil {
			fmt.Fprintf(os.Stderr, "%s %s\n", color.YellowString("Warning:"), uncheckedMessage(r))
			names = append(names, r.Manager)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("could not check which packages are installed: %s", strings.Join(names, ", "))
}
