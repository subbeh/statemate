package scripts

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/template"
	"github.com/subbeh/statemate/internal/util"
)

func readShebang(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "sh"
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	if scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "#!") {
			interp := strings.TrimSpace(line[2:])
			if strings.HasPrefix(interp, "/usr/bin/env ") {
				return strings.TrimSpace(interp[len("/usr/bin/env "):])
			}
			return interp
		}
	}
	return "sh"
}

// descriptionScanLines bounds how far into a script we look for the description
// comment, so listing scripts never requires reading whole files.
const descriptionScanLines = 10

var (
	descriptionPattern = regexp.MustCompile(`(?i)^#\s*description:\s*(.*)$`)
	onchangePattern    = regexp.MustCompile(`(?i)^#\s*onchange:\s*(.*)$`)
	tagsPattern        = regexp.MustCompile(`(?i)^#\s*tags:\s*(.*)$`)
)

// ReadDescription returns the script's "# Description: ..." comment, if any.
// Matching is case-insensitive with flexible whitespace and is limited to the
// first descriptionScanLines lines. The file is read raw -- templated scripts
// are not rendered, since a description is metadata about the script rather than
// part of its output.
func ReadDescription(path string) string {
	desc, _ := readHeader(path, descriptionPattern)
	return desc
}

// ReadTags returns the whitespace-separated tags in a script's "# Tags: ..."
// comment, read like the description.
func ReadTags(path string) []string {
	value, _ := readHeader(path, tagsPattern)
	return strings.Fields(value)
}

// ReadOnchange returns the triggers in a script's "# Onchange: ..." comment, read
// like the description: "self" and target patterns, separated by whitespace. It
// returns nil when there is no such comment, and an error when the comment is
// empty, has an invalid pattern, or is on a script that is not #onchange.
func ReadOnchange(path string, freq Frequency) ([]string, error) {
	value, ok := readHeader(path, onchangePattern)
	if !ok {
		return nil, nil
	}
	if freq != FreqOnchange {
		return nil, fmt.Errorf("# Onchange: needs the #onchange attribute")
	}
	triggers := strings.Fields(value)
	if len(triggers) == 0 {
		return nil, fmt.Errorf("# Onchange: names no triggers")
	}
	for _, t := range triggers {
		if t == OnchangeSelf {
			continue
		}
		if err := config.ValidatePattern(t); err != nil {
			return nil, fmt.Errorf("# Onchange: invalid pattern %q: %w", t, err)
		}
	}
	return triggers, nil
}

// readHeader returns the first match of pattern in the script's first
// descriptionScanLines lines.
func readHeader(path string, pattern *regexp.Regexp) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	for i := 0; i < descriptionScanLines && scanner.Scan(); i++ {
		matches := pattern.FindStringSubmatch(strings.TrimSpace(scanner.Text()))
		if matches != nil {
			return strings.TrimSpace(matches[1]), true
		}
	}
	return "", false
}

type Executor struct {
	// Gate decides whether a due script runs.
	Gate *Gate

	db      *state.DB
	tmplCtx *template.Context
	// changed names the sources with pending changes, used by #onchange scripts.
	changed ChangedSources
	// ranAsHook holds the paths of scripts a hook already ran in this
	// invocation, so their own #after trigger does not run them a second time.
	ranAsHook map[string]bool
	// settled holds the paths of scripts that ran or were marked as done.
	settled map[string]bool
}

// WithChangedSources tells the executor which sources have pending changes, so
// #onchange scripts can be scheduled. Without it, no #onchange script runs.
func (e *Executor) WithChangedSources(changed ChangedSources) *Executor {
	e.changed = changed
	return e
}

func NewExecutor(db *state.DB, tmplCtx *template.Context, gate *Gate) *Executor {
	return &Executor{Gate: gate, db: db, tmplCtx: tmplCtx}
}

type ExecuteResult struct {
	Executed int
	Skipped  int
	Failed   int
	Errors   []error
}

// canMarkSkipped reports whether a script's run can be recorded without
// contradicting its frequency. An `always` script is explicitly opted into
// running on every apply, so there is no meaningful "never ask again" for it --
// recordRun does not persist that frequency either.
func canMarkSkipped(script *Script) bool {
	switch script.Frequency {
	case FreqOnce, FreqOnchange, FreqDaily, FreqWeekly, FreqMonthly:
		return true
	}
	return false
}

// describe renders a script's identity for prompts and listings.
func describe(script *Script) string {
	return fmt.Sprintf("%s (%s, %s)", script.Name, script.Timing, script.Frequency)
}

func (e *Executor) Execute(scripts Scripts) (*ExecuteResult, error) {
	result := &ExecuteResult{}

	for _, script := range scripts {
		shouldRun, _, err := e.shouldRun(script)
		if err != nil {
			return nil, fmt.Errorf("checking script %s: %w", script.Name, err)
		}

		if shouldRun && e.ranAsHook[script.Path] {
			shouldRun = false // already ran as a hook step
		}
		slog.Debug("script", "name", script.Name, "due", shouldRun)

		if !shouldRun {
			result.Skipped++
			continue
		}

		var details []string
		if script.Description != "" {
			details = []string{script.Description}
		}
		answer, err := e.Gate.Ask(Step{
			Title:     describe(script),
			Details:   details,
			Preview:   details,
			NoConfirm: script.NoConfirm,
			Skippable: canMarkSkipped(script),
		})
		if err != nil {
			return result, err
		}
		switch answer {
		case Previewed:
			result.Executed++
			continue
		case NotNow:
			result.Skipped++
			continue
		case MarkDone:
			// 'mate scripts list' still shows it, and 'mate scripts run' can run it.
			if err := e.recordRun(script); err != nil {
				return nil, fmt.Errorf("recording skipped script: %w", err)
			}
			result.Skipped++
			continue
		}

		if err := e.run(script); err != nil {
			result.Errors = append(result.Errors, fmt.Errorf("%s: %w", script.Name, err))
			result.Failed++
			return result, fmt.Errorf("script %s failed: %w", script.Name, err)
		}

		if err := e.recordRun(script); err != nil {
			return nil, fmt.Errorf("recording script run: %w", err)
		}
		result.Executed++
	}

	return result, nil
}

func (e *Executor) ExecuteOne(script *Script) error {
	if e.Gate.DryRun {
		fmt.Printf("would run: %s\n", script.Path)
		return nil
	}

	if err := e.run(script); err != nil {
		return err
	}

	return e.recordRun(script)
}

// RunAsHook runs a script as a step of a hook, with the hook's environment on
// top of the script's own. The run is recorded like 'mate scripts run', and the
// script is not run again by its own #after trigger in this invocation.
func (e *Executor) RunAsHook(script *Script, env []string) error {
	if e.ranAsHook == nil {
		e.ranAsHook = make(map[string]bool)
	}
	e.ranAsHook[script.Path] = true

	if err := e.run(script, env...); err != nil {
		return err
	}
	return e.recordRun(script)
}

// MarkPending records the #onchange scripts that are due and not settled yet. Call
// it before the changes are applied: afterwards nothing triggers them again.
func (e *Executor) MarkPending(scripts Scripts) error {
	for _, script := range scripts {
		if script.Frequency != FreqOnchange || e.settled[script.Path] {
			continue
		}
		due, _, err := e.shouldRun(script)
		if err != nil {
			return fmt.Errorf("checking script %s: %w", script.Name, err)
		}
		if !due {
			continue
		}
		if err := e.db.SetPendingScript(script.Path); err != nil {
			return fmt.Errorf("recording pending script %s: %w", script.Name, err)
		}
	}
	return nil
}

func (e *Executor) shouldRun(script *Script) (bool, string, error) {
	return ShouldRun(script, e.db, e.changed)
}

// ShouldRun reports whether a script is due.
//
// changed names the sources with pending changes and is only consulted for
// #onchange scripts; pass a zero ChangedSources when there are none.
func ShouldRun(script *Script, db *state.DB, changed ChangedSources) (bool, string, error) {
	switch script.Frequency {
	case FreqManual:
		return false, "manual only", nil

	case FreqOnce:
		hasRun, err := db.HasScriptRun(script.Path)
		if err != nil {
			return false, "", err
		}
		if hasRun {
			return false, "already run", nil
		}
		return true, "", nil

	case FreqOnchange:
		// Left over from an earlier apply, whose changes are in place by now and
		// no longer trigger it.
		pending, err := db.IsScriptPending(script.Path)
		if err != nil {
			return false, "", err
		}
		if pending {
			return true, "", nil
		}
		if script.Onchange != nil {
			return shouldRunTriggers(script, db, changed)
		}
		// Triggered by changes to the script's own source, not to the script
		// itself. A repo-root script has no owning source, so any change counts.
		if script.SourceDir == "" {
			if changed.Any() {
				return true, "", nil
			}
			return false, "no source changes", nil
		}
		if changed.Has(script.SourceDir) {
			return true, "", nil
		}
		return false, "no source changes", nil

	case FreqAlways, FreqInit:
		return true, "", nil

	case FreqDaily:
		return shouldRunInterval(script, db, 24*time.Hour)

	case FreqWeekly:
		return shouldRunInterval(script, db, 7*24*time.Hour)

	case FreqMonthly:
		return shouldRunInterval(script, db, 30*24*time.Hour)

	default:
		return false, "unknown frequency", nil
	}
}

// shouldRunTriggers decides an #onchange script with a "# Onchange:" comment:
// "self" is due when the script differs from its last recorded run, or never
// ran, and a pattern when a pending change in the script's source matches it.
func shouldRunTriggers(script *Script, db *state.DB, changed ChangedSources) (bool, string, error) {
	for _, t := range script.Onchange {
		if t != OnchangeSelf {
			if changed.Matches(script.SourceDir, t) {
				return true, "", nil
			}
			continue
		}
		ran, err := db.HasScriptRunWithHash(script.Path, script.ContentHash)
		if err != nil {
			return false, "", err
		}
		if !ran {
			return true, "", nil
		}
	}
	return false, "no matching changes", nil
}

func shouldRunInterval(script *Script, db *state.DB, interval time.Duration) (bool, string, error) {
	run, err := db.GetScriptRun(script.Path)
	if err != nil {
		return false, "", err
	}
	if run == nil {
		return true, "", nil
	}
	if time.Since(run.RunAt) >= interval {
		return true, "", nil
	}
	return false, fmt.Sprintf("last run %s ago", time.Since(run.RunAt).Round(time.Hour)), nil
}

// PendingScripts returns the scripts that are due.
//
// changed names the sources with pending changes, so #onchange scripts are
// reported consistently with what apply will actually run.
func PendingScripts(scripts Scripts, db *state.DB, changed ChangedSources) (Scripts, error) {
	var pending Scripts
	for _, script := range scripts {
		shouldRun, _, err := ShouldRun(script, db, changed)
		if err != nil {
			return nil, err
		}
		if shouldRun {
			pending = append(pending, script)
		}
	}
	return pending, nil
}

func (e *Executor) run(script *Script, extraEnv ...string) (err error) {
	defer func() {
		if err != nil && script.Frequency != FreqInit {
			err = errors.Join(err, e.db.SetPendingScript(script.Path))
		}
	}()

	scriptPath := script.Path

	if script.Template {
		if e.tmplCtx == nil {
			return fmt.Errorf("template script %s requires template context", script.Name)
		}

		rendered, err := template.RenderFile(script.Path, e.tmplCtx)
		if err != nil {
			return fmt.Errorf("rendering template: %w", err)
		}

		tmpFile, err := os.CreateTemp("", "mate-script-*")
		if err != nil {
			return fmt.Errorf("creating temp file: %w", err)
		}
		defer func() { _ = os.Remove(tmpFile.Name()) }()

		if _, err := tmpFile.Write(rendered); err != nil {
			_ = tmpFile.Close()
			return fmt.Errorf("writing temp file: %w", err)
		}
		_ = tmpFile.Close()

		if err := os.Chmod(tmpFile.Name(), 0755); err != nil {
			return fmt.Errorf("setting temp file permissions: %w", err)
		}

		scriptPath = tmpFile.Name()
	}

	var cmd *util.Cmd
	if script.IsExecutable() || scriptPath != script.Path {
		cmd = util.Command(scriptPath)
	} else {
		interpreter := readShebang(scriptPath)
		cmd = util.Command(interpreter, scriptPath)
	}
	cmd.Dir = filepath.Dir(script.Path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	cmd.Env = append(os.Environ(),
		"STATEMATE_SCRIPT="+script.Path,
		"STATEMATE_SCRIPT_NAME="+script.Name,
		"STATEMATE_SCRIPT_FREQUENCY="+script.Frequency.String(),
		"STATEMATE_SCRIPT_TIMING="+script.Timing.String(),
	)

	if script.SourceDir != "" {
		cmd.Env = append(cmd.Env, "STATEMATE_SOURCE_DIR="+script.SourceDir)
	}
	cmd.Env = append(cmd.Env, extraEnv...)

	fmt.Printf("%s %s (%s/%s)\n", color.CyanString(">>> running:"), script.Name, script.Frequency, script.Timing)
	err = cmd.Run()
	attrs := []any{"name", script.Name, "path", script.Path}
	if err != nil {
		fmt.Printf("%s  %s (%v)\n", color.RedString("<<< failed:"), script.Name, err)
		attrs = append(attrs, "err", err)
	} else {
		fmt.Printf("%s    %s\n", color.GreenString("<<< done:"), script.Name)
	}
	slog.Info("ran script", attrs...)
	return err
}

func (e *Executor) recordRun(script *Script) error {
	if e.Gate.DryRun {
		return nil
	}
	if e.settled == nil {
		e.settled = make(map[string]bool)
	}
	e.settled[script.Path] = true
	switch script.Frequency {
	case FreqOnce, FreqOnchange, FreqDaily, FreqWeekly, FreqMonthly:
		return e.db.RecordScriptRun(script.Path, script.ContentHash)
	}
	return nil
}
