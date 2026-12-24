package hooks

import (
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/template"
	"github.com/subbeh/statemate/internal/util"
)

// Options controls how triggered hooks run. Whether they do is up to the
// executor's gate.
type Options struct {
	Verbose bool
	// ProfileChain filters script steps by their #profile: attribute.
	ProfileChain []string
}

// Runner confirms and runs triggered hooks. It shares the script executor, whose
// gate asks about scripts and hooks alike.
type Runner struct {
	exec    *scripts.Executor
	tmplCtx *template.Context
	opts    Options
}

func NewRunner(exec *scripts.Executor, tmplCtx *template.Context, opts Options) *Runner {
	return &Runner{exec: exec, tmplCtx: tmplCtx, opts: opts}
}

// Result reports what happened to the triggered hooks.
type Result struct {
	Ran int
	// Failed holds one error per hook that failed. A failure stops that hook's
	// remaining steps but not the other hooks.
	Failed []error
	// Settled lists hooks that ran successfully or were marked as done.
	Settled []string
}

// Err summarises the failures, or returns nil when there were none.
func (r *Result) Err() error {
	if r == nil || len(r.Failed) == 0 {
		return nil
	}
	return fmt.Errorf("%d hook(s) failed", len(r.Failed))
}

// Run confirms and runs each triggered hook in order. It returns an error only
// when the user quits; hook failures are collected in the result.
func (r *Runner) Run(triggered []*Triggered) (*Result, error) {
	res := &Result{}
	for _, t := range triggered {
		slog.Debug("hook", "name", t.Name, "files", t.Files)
		title := fmt.Sprintf("hook %s (%s)", t.Name, FileCount(len(t.Files)))

		rendered, err := r.render(t)
		if err != nil {
			fmt.Printf("%s  hook %s (%v)\n", color.RedString("<<< failed:"), t.Name, err)
			res.Failed = append(res.Failed, fmt.Errorf("hook %s: %w", t.Name, err))
			continue
		}

		var description, files []string
		if t.Description != "" {
			description = []string{t.Description}
		}
		steps := stepLines(t, rendered)
		preview := description
		if r.opts.Verbose {
			for _, f := range t.Files {
				files = append(files, "file: "+util.ShortenPath(f))
			}
			preview = slices.Concat(description, files, steps)
		}
		answer, err := r.exec.Gate.Ask(scripts.Step{
			Title:     title,
			Details:   slices.Concat(description, steps),
			Preview:   preview,
			NoConfirm: !t.Confirms(),
			Skippable: true,
		})
		if err != nil {
			return res, err
		}
		switch answer {
		case scripts.Previewed:
			res.Ran++
			continue
		case scripts.NotNow:
			continue
		case scripts.MarkDone:
			res.Settled = append(res.Settled, t.Name)
			continue
		}

		if err := r.runSteps(t, rendered); err != nil {
			res.Failed = append(res.Failed, fmt.Errorf("hook %s: %w", t.Name, err))
			continue
		}
		res.Ran++
		res.Settled = append(res.Settled, t.Name)
	}
	return res, nil
}

// RunOne runs a hook directly, as 'mate hooks run' does: no prompt and no
// triggering files.
func (r *Runner) RunOne(h *Hook) error {
	t := &Triggered{Hook: h}
	rendered, err := r.render(t)
	if err != nil {
		return err
	}
	if r.exec.Gate.DryRun {
		fmt.Printf("would run: hook %s\n", h.Name)
		for _, line := range stepLines(t, rendered) {
			fmt.Printf("  %s\n", line)
		}
		return nil
	}
	return r.runSteps(t, rendered)
}

// render expands each run step's template, with .Files set to the triggering
// files. Script steps render nothing here and keep an empty entry.
func (r *Runner) render(t *Triggered) ([]string, error) {
	out := make([]string, len(t.steps))
	for i, s := range t.steps {
		if s.run == "" {
			continue
		}
		var ctx template.Context
		if r.tmplCtx != nil {
			ctx = *r.tmplCtx
		}
		ctx.Files = t.Files
		b, err := template.Render([]byte(s.run), &ctx)
		if err != nil {
			return nil, fmt.Errorf("step %d: rendering: %w", i+1, err)
		}
		out[i] = string(b)
	}
	return out, nil
}

func stepLines(t *Triggered, rendered []string) []string {
	lines := make([]string, len(t.steps))
	for i, s := range t.steps {
		if s.script != nil {
			lines[i] = "- script " + s.script.Name
		} else {
			lines[i] = "- " + rendered[i]
		}
	}
	return lines
}

func (r *Runner) runSteps(t *Triggered, rendered []string) error {
	env := []string{
		"STATEMATE_HOOK_NAME=" + t.Name,
		"STATEMATE_HOOK_FILES=" + strings.Join(t.Files, "\n"),
	}

	fmt.Printf("%s hook %s\n", color.CyanString(">>> running:"), t.Name)
	for i, s := range t.steps {
		var err error
		if s.script != nil {
			if s.script.Profile != "" && !slices.Contains(r.opts.ProfileChain, s.script.Profile) {
				fmt.Fprintf(os.Stderr, "%s hook %s: skipping script %s (profile %s is not active)\n", color.YellowString("Warning:"),
					t.Name, s.script.Name, s.script.Profile)
				continue
			}
			// A script keeps its own STATEMATE_SOURCE_DIR: the source it lives in.
			err = r.exec.RunAsHook(s.script, env)
		} else {
			if r.opts.Verbose {
				fmt.Printf("  $ %s\n", rendered[i])
			}
			err = r.runCommand(t, rendered[i], env)
		}
		if err != nil {
			fmt.Printf("%s  hook %s (step %d: %v)\n", color.RedString("<<< failed:"), t.Name, i+1, err)
			err = fmt.Errorf("step %d: %w", i+1, err)
			slog.Info("ran hook", "name", t.Name, "err", err)
			return err
		}
	}
	fmt.Printf("%s    hook %s\n", color.GreenString("<<< done:"), t.Name)
	slog.Info("ran hook", "name", t.Name)
	return nil
}

func (r *Runner) runCommand(t *Triggered, command string, env []string) error {
	cmd := util.Command("sh", "-c", command)
	cmd.Dir = t.Dir()
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), env...)
	if t.SourceDir != "" {
		cmd.Env = append(cmd.Env, "STATEMATE_SOURCE_DIR="+t.SourceDir)
	}
	return cmd.Run()
}

// FileCount formats a file count as "1 file" or "N files".
func FileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}
