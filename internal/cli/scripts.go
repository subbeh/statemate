package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/tw"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/profile"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/template"
)

var scriptsCmd = &cobra.Command{
	Use:   "scripts",
	Short: "Manage scripts",
	Long: `List and manage lifecycle scripts.

A script can describe itself with a comment in its first 10 lines:

  #!/usr/bin/env bash
  # Description: Bootstrap the development environment

The description is shown by 'mate scripts list', 'mate status', and the
confirmation prompt during apply. Matching is case-insensitive.

An '#onchange' script runs when its own source has pending changes -- the files
'mate status' lists for the source the script lives in. A script in the
repo-root .matescripts directory has no owning source, so any pending change
triggers it. Editing the script itself does not trigger it; use
'mate scripts run <name>' to run one on demand.`,
}

var scriptsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all scripts",
	Long: `List all discovered scripts and their status, including tags and descriptions.

With --tags, list only the scripts whose "# Tags:" comment names any of the tags.`,
	Example: `  mate scripts list
  mate scripts list --tags update,brew`,
	RunE:  runScriptsList,
}

var scriptsRunCmd = &cobra.Command{
	Use:   "run <script> | --tags <tag>[,<tag>...]",
	Short: "Run a script, or every script with a tag",
	Long: `Run a script now, by the name 'mate scripts list' shows or by path, whatever
its frequency, timing or #profile:.

With --tags, run every script whose "# Tags:" comment names any of the tags:
before scripts then after scripts, in order, whatever their frequency. Scripts
whose #profile: does not match the active profile are skipped.

There is no confirmation prompt. The run is recorded, so running a #once
script this way marks it done.`,
	Example: `  mate scripts run setup.sh
  mate scripts run --tags update
  mate scripts run --tags update,brew`,
	Args: func(cmd *cobra.Command, args []string) error {
		tags, _ := cmd.Flags().GetStringSlice("tags")
		if (len(tags) == 0) == (len(args) == 0) || len(args) > 1 {
			return fmt.Errorf("give either one script or --tags")
		}
		return nil
	},
	RunE:              runScript,
	ValidArgsFunction: completeScripts,
}

func init() {
	rootCmd.AddCommand(scriptsCmd)
	scriptsCmd.AddCommand(scriptsListCmd)
	supportJSON(scriptsListCmd)
	scriptsCmd.AddCommand(scriptsRunCmd)

	scriptsRunCmd.Flags().Bool("dry-run", false, "show what would be done without running")
	scriptsRunCmd.Flags().StringSlice("tags", nil, "run every script whose # Tags: comment names any of these tags")
	scriptsListCmd.Flags().StringSlice("tags", nil, "list only scripts whose # Tags: comment names any of these tags")
}

func runScriptsList(cmd *cobra.Command, args []string) error {
	cfg, profileName, err := loadConfig(cmd)
	if err != nil {
		return err
	}

	sources := profile.ResolveSources(cfg, profileName)
	sourcePaths := cfg.ResolveSourcePaths(sources)

	discoverer := scripts.NewDiscoverer(cfg.SourceDir(), sourcePaths)
	allScripts, err := discoverer.Discover()
	if err != nil {
		return fmt.Errorf("discovering scripts: %w", err)
	}

	if tags, _ := cmd.Flags().GetStringSlice("tags"); len(tags) > 0 {
		allScripts = allScripts.ByTags(tags)
	}

	if len(allScripts) == 0 {
		if wantsJSON(cmd) {
			return printJSON([]scriptJSON{})
		}
		fmt.Println("No scripts found")
		return nil
	}

	db, err := plan.OpenState(cfg)
	if err != nil {
		return fmt.Errorf("opening state database: %w", err)
	}
	defer func() { _ = db.Close() }()

	profileChain := profile.InheritanceChain(cfg, profileName)

	// #onchange scripts are scheduled by pending source changes, so compute them
	// here too -- otherwise this listing would disagree with what apply will run.
	// Failures are non-fatal: the listing degrades to "no source changes".
	var changed scripts.ChangedSources
	if env, err := plan.FromConfig(cfg, profileName); err == nil {
		if p, err := env.Plan(); err == nil {
			if res, err := p.Changes(false); err == nil {
				changed = changedSources(res.Changes)
			}
			_ = p.Close()
		}
	}

	// The TAGS column only appears once a script has tags, so a listing without
	// them keeps its width for descriptions.
	hasTags := slices.ContainsFunc(allScripts, func(s *scripts.Script) bool { return len(s.Tags) > 0 })

	var data [][]string
	var payload []scriptJSON

	for _, script := range allScripts {
		active := script.Profile == "" || slices.Contains(profileChain, script.Profile)

		lastRun, _ := db.GetScriptRun(script.Path)
		var status string
		if !active {
			status = "n/a"
		} else {
			switch script.Frequency {
			case scripts.FreqOnce:
				if lastRun != nil {
					status = "done"
				} else {
					status = "pending"
				}
			case scripts.FreqOnchange:
				// Driven by pending changes to the script's source, so ask the
				// shared scheduler rather than duplicating the rule here.
				due, _, _ := scripts.ShouldRun(script, db, changed)
				if due {
					status = "pending"
				} else {
					status = "unchanged"
				}
			default:
				if lastRun != nil {
					status = "ran"
				}
			}
		}

		source := ""
		if script.SourceDir != "" {
			source = filepath.Base(script.SourceDir)
		}

		if wantsJSON(cmd) {
			ranAt := ""
			if lastRun != nil {
				ranAt = lastRun.RunAt.Format(time.RFC3339)
			}
			payload = append(payload, scriptJSON{
				Name:        script.Name,
				Path:        script.Path,
				SourceName:  source,
				Order:       script.Order,
				Frequency:   script.Frequency.String(),
				Timing:      script.Timing.String(),
				Status:      status,
				LastRun:     ranAt,
				Profile:     script.Profile,
				Tmpl:        script.Template,
				NoConfirm:   script.NoConfirm,
				Description: script.Description,
				Tags:        orEmpty(script.Tags),
			})
			continue
		}

		if lastRun != nil {
			ranAt := lastRun.RunAt.Format("2006-01-02 15:04")
			switch status {
			case "done", "unchanged":
				status += " (" + ranAt + ")"
			case "ran":
				status += " " + ranAt
			}
		}

		name := script.Name
		if script.Profile != "" {
			name += " [" + script.Profile + "]"
		}
		if script.Template {
			name += " [T]"
		}
		if script.NoConfirm {
			name += " [noconfirm]"
		}

		row := []string{
			strconv.Itoa(script.Order),
			name,
			source,
			script.Frequency.String(),
			script.Timing.String(),
			status,
			script.Description,
		}
		if hasTags {
			row = append(row, strings.Join(script.Tags, " "))
		}
		data = append(data, row)
	}

	if wantsJSON(cmd) {
		return printJSON(payload)
	}

	// Fit the description to whatever the terminal leaves after the other
	// columns. Letting tablewriter enforce a global MaxWidth instead would spread
	// the shortfall across every column -- truncating names and shrinking the
	// description to a few characters -- so trim just this column here.
	//
	// With no terminal (piped, redirected, CI) nothing is truncated: descriptions
	// print in full rather than mangling data the caller is about to process.
	headers := []string{"ORDER", "NAME", "SOURCE", "FREQUENCY", "TIMING", "STATUS", "DESCRIPTION"}
	if hasTags {
		headers = append(headers, "TAGS")
	}

	if term.IsTerminal(int(os.Stdout.Fd())) {
		if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
			truncateDescriptions(data, descriptionBudget(data, headers, w))
		}
	}

	table := tablewriter.NewTable(os.Stdout,
		tablewriter.WithHeader(headers),
		// Truncate rather than wrap: wrapping would reintroduce the per-script
		// continuation lines this column replaced.
		tablewriter.WithRowAutoWrap(tw.WrapTruncate),
		// ORDER is numeric, so it reads better right-aligned.
		tablewriter.WithAlignment(tw.Alignment{
			tw.AlignRight, tw.AlignLeft, tw.AlignLeft, tw.AlignLeft,
			tw.AlignLeft, tw.AlignLeft, tw.AlignLeft, tw.AlignLeft,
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

// descriptionColumn is the index of the description in a scripts-list row.
const descriptionColumn = 6

// descriptionBudget returns how many characters the description column may use
// so the widest row still fits termWidth. Returns 0 when there is no room.
//
// tablewriter pads every column to its widest cell -- header included -- so the
// budget is the terminal minus those column widths and the padding around each
// cell.
func descriptionBudget(rows [][]string, headers []string, termWidth int) int {
	used := 0
	for i, h := range headers {
		if i == descriptionColumn {
			continue
		}
		w := len([]rune(h))
		for _, r := range rows {
			if i < len(r) {
				if n := len([]rune(r[i])); n > w {
					w = n
				}
			}
		}
		used += w
	}

	// Two padding characters per column, plus a leading and a trailing space.
	overhead := 2 + 2*len(headers)

	budget := termWidth - used - overhead
	if budget < 0 {
		return 0
	}
	return budget
}

// truncateDescriptions trims each description to budget runes, marking cut text
// with an ellipsis. A budget of 0 clears them entirely -- better than a column of
// bare ellipses.
func truncateDescriptions(rows [][]string, budget int) {
	for _, r := range rows {
		if len(r) <= descriptionColumn {
			continue
		}
		desc := []rune(r[descriptionColumn])
		if len(desc) == 0 {
			continue
		}
		switch {
		case budget <= 1:
			r[descriptionColumn] = ""
		case len(desc) > budget:
			r[descriptionColumn] = string(desc[:budget-1]) + "…"
		}
	}
}

func runScript(cmd *cobra.Command, args []string) error {
	dryRun, _ := cmd.Flags().GetBool("dry-run")

	cfg, profileName, err := loadConfig(cmd)
	if err != nil {
		return err
	}

	sources := profile.ResolveSources(cfg, profileName)
	sourcePaths := cfg.ResolveSourcePaths(sources)

	discoverer := scripts.NewDiscoverer(cfg.SourceDir(), sourcePaths)
	allScripts, err := discoverer.Discover()
	if err != nil {
		return fmt.Errorf("discovering scripts: %w", err)
	}

	if tags, _ := cmd.Flags().GetStringSlice("tags"); len(tags) > 0 {
		tagged := allScripts.ByProfile(profile.InheritanceChain(cfg, profileName)).ByTags(tags)
		if len(tagged) == 0 {
			return fmt.Errorf("no script for the active profile is tagged %s", strings.Join(tags, " or "))
		}
		return executeScripts(cfg, profileName, dryRun,
			append(tagged.ByTiming(scripts.TimingBefore), tagged.ByTiming(scripts.TimingAfter)...))
	}

	scriptArg := args[0]
	var script *scripts.Script

	for _, s := range allScripts {
		if s.Name == scriptArg || s.Path == scriptArg || filepath.Base(s.Path) == scriptArg {
			script = s
			break
		}
	}

	if script == nil {
		if info, err := os.Stat(scriptArg); err == nil && !info.IsDir() {
			contentHash, err := state.HashFile(scriptArg)
			if err != nil {
				return fmt.Errorf("hashing script: %w", err)
			}
			name, freq, timing, tmpl, prof, order := scripts.ParseScriptName(filepath.Base(scriptArg))
			script = &scripts.Script{
				Path:        scriptArg,
				Name:        name,
				Frequency:   freq,
				Timing:      timing,
				Template:    tmpl,
				Profile:     prof,
				Order:       order,
				ContentHash: contentHash,
			}
		}
	}

	if script == nil {
		return fmt.Errorf("script not found: %s", scriptArg)
	}

	return executeScripts(cfg, profileName, dryRun, scripts.Scripts{script})
}

// executeScripts runs each script in turn, recording every run, and stops at
// the first failure.
func executeScripts(cfg *config.Config, profileName string, dryRun bool, list scripts.Scripts) error {
	db, err := plan.OpenState(cfg)
	if err != nil {
		return fmt.Errorf("opening state database: %w", err)
	}
	defer func() { _ = db.Close() }()

	// A template script gets the context mate apply would give it, so cached
	// secrets and encrypted var_files resolve here too.
	var tmplCtx *template.Context
	if slices.ContainsFunc(list, func(s *scripts.Script) bool { return s.Template }) {
		env, err := plan.FromConfig(cfg, profileName)
		if err != nil {
			return err
		}
		tmplCtx = env.TmplCtx
	}

	executor := scripts.NewExecutor(db, tmplCtx, &scripts.Gate{DryRun: dryRun})
	for _, script := range list {
		if err := executor.ExecuteOne(script); err != nil {
			return fmt.Errorf("running script %s: %w", script.Name, err)
		}
	}
	return nil
}
