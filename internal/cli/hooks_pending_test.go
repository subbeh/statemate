package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/state"
)

// A hook that did not run -- here skipped for want of a terminal, as it would be
// after Ctrl-C or [q]uit -- stays pending once its files are written: mate status
// lists it, and the next apply offers it even though no file changed.
func TestApply_HookNotRunStaysPending(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\n")

	if err := r.applyWith(t, nil, "", applyOptions{noConfirm: true}); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if r.ran("app-own") {
		t.Fatal("the hook should have been skipped without a terminal")
	}
	if pending := pendingHookNames(t); !strings.Contains(pending, "app/own") {
		t.Fatalf("app/own should be pending, got %q", pending)
	}

	if out := runStatusOutput(t); !strings.Contains(out, "Pending hooks:") || !strings.Contains(out, "app/own") {
		t.Errorf("mate status should list the pending hook:\n%s", out)
	}

	if err := r.apply(t, nil, ""); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if !r.ran("app-own") {
		t.Error("the pending hook should run on the next apply")
	}
	if pending := pendingHookNames(t); pending != "" {
		t.Errorf("a hook that ran should no longer be pending, got %q", pending)
	}
}

// An #onchange script that did not run stays pending the same way: the changes that
// triggered it are in place and do not trigger it again.
func TestApply_OnchangeScriptNotRunStaysPending(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		path         bool
		opts         applyOptions
		wantErr      bool
	}{
		{name: "no terminal", opts: applyOptions{noConfirm: true}},
		{name: "--no-scripts", opts: applyOptions{force: true, noScripts: true}},
		{name: "path", path: true, opts: applyOptions{force: true}},
		{name: "--source", source: "app", opts: applyOptions{force: true}},
		{name: "earlier script fails", opts: applyOptions{force: true}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\n")
			script := func(name, content string) string {
				path := filepath.Join(r.dir, ".matescripts", name)
				writeFile(t, path, "#!/bin/sh\n"+content+"\n", 0755)
				return path
			}
			script("onchange.sh#onchange#after", `echo >> "$MARKS/onchange"`)
			script("early.sh#onchange#before", `echo >> "$MARKS/early"`)
			runs := func(name string) int {
				out, _ := os.ReadFile(filepath.Join(r.marks, name))
				return len(out)
			}
			var args []string
			if tc.path {
				args = []string{filepath.Join(r.dir, "app", ".config")}
			}
			if tc.wantErr {
				script("a.sh#always#after", "exit 1")
			}

			if err := r.applyWith(t, args, tc.source, tc.opts); (err != nil) != tc.wantErr {
				t.Fatalf("first apply: %v", err)
			}
			if runs("onchange") != 0 {
				t.Fatal("the script should not have run yet")
			}
			if out := runStatusOutput(t); !strings.Contains(out, "onchange.sh") {
				t.Errorf("mate status should list the pending script:\n%s", out)
			}

			_ = os.Remove(filepath.Join(r.dir, ".matescripts", "a.sh#always#after"))
			for range 2 {
				if err := r.apply(t, nil, ""); err != nil {
					t.Fatal(err)
				}
			}
			if got := runs("onchange"); got != 1 {
				t.Errorf("the pending script ran %d times in two more applies, want 1", got)
			}
			if got := runs("early"); got != 1 {
				t.Errorf("the #before script ran %d times in all, want 1", got)
			}
		})
	}
}

// Package installs, scripts and hooks are asked about in the same way, and an
// answer means the same for each.
func TestApply_OneGate(t *testing.T) {
	for _, tc := range []struct {
		name, keys    string // nobody to ask without keys; package, hook, then scripts
		noScripts     bool
		installed     bool
		ran           bool
		pending       bool
		wantErr, warn bool
	}{
		{name: "no", keys: "n\nn\nn\nn\n", pending: true},
		{name: "skip", keys: "s\nn\ns\ns\nn\n"}, // not offered for a package or an #always script
		{name: "all", keys: "a", installed: true, ran: true},
		{name: "quit", keys: "q", pending: true, wantErr: true},
		{name: "no terminal", pending: true, warn: true},
		{name: "--no-scripts", keys: "a", noScripts: true, installed: true, pending: true}, // would run if asked
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\npackages: [foo: pacman]\n")
			fakeManagers(t, r)
			writeFile(t, filepath.Join(r.dir, ".matescripts", "a.sh#onchange#after"), "#!/bin/sh\ntouch \"$MARKS/onchange\"\n", 0755)
			answerPrompts(t, tc.keys)

			var err error
			out := output(t, func() {
				err = r.applyWith(t, nil, "", applyOptions{noConfirm: true, noScripts: tc.noScripts})
			})
			if (err != nil) != tc.wantErr {
				t.Fatalf("apply: %v\n%s", err, out)
			}
			if got := r.packageCalls(t); (got == "pacman -S --noconfirm foo\n") != tc.installed || !tc.installed && got != "" {
				t.Errorf("package commands: %q, want an install: %v", got, tc.installed)
			}
			if r.ran("app-own") != tc.ran || r.ran("onchange") != tc.ran {
				t.Errorf("hook ran: %v, script ran: %v, want %v", r.ran("app-own"), r.ran("onchange"), tc.ran)
			}
			status := runStatusOutput(t)
			for _, name := range []string{"app/own", "a.sh"} {
				if strings.Contains(status, name) != tc.pending {
					t.Errorf("%s pending: want %v\n%s", name, tc.pending, status)
				}
			}
			_, warning, _ := strings.Cut(out, "Warning:")
			warned := true
			for _, name := range []string{"pacman package foo", "hook app/own", "a.sh (after"} {
				warned = warned && strings.Contains(warning, name)
			}
			if warned != tc.warn || strings.Count(out, "Warning:") > 1 {
				t.Errorf("want one warning for all: %v\n%s", tc.warn, out)
			}
		})
	}
}

func TestRemoval_Hooks(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, r *hookRepo, conf string) error
	}{
		{"delete", func(t *testing.T, _ *hookRepo, conf string) error { return runOn(t, runDelete, conf) }},
		{"rename", func(t *testing.T, _ *hookRepo, conf string) error { return runOn(t, runRename, conf, "new.conf") }},
		{"clean", func(t *testing.T, r *hookRepo, conf string) error {
			if err := os.Remove(conf); err != nil {
				t.Fatal(err)
			}
			return r.command(t, "", func(cmd *cobra.Command) error {
				cmd.Flags().Bool("force", false, "")
				cmd.Flags().Bool("noconfirm", false, "")
				cmd.Flags().Bool("all", true, "")
				withStdin(t, "y\n")
				return runClean(cmd, nil)
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\n")
			if err := r.apply(t, nil, ""); err != nil {
				t.Fatal(err)
			}
			_ = os.Remove(filepath.Join(r.marks, "app-own"))
			conf, target := filepath.Join(r.dir, "app/.config/app/app.conf"), filepath.Join(r.home, ".config/app/app.conf")
			mateYAML := filepath.Join(r.dir, "app", ".mate.yaml")
			good, err := os.ReadFile(mateYAML)
			if err != nil {
				t.Fatal(err)
			}

			writeFile(t, mateYAML, "hooks:\n  broken: {match: '*', do: [{script: nope.sh}]}\n", 0644)
			if err := tc.run(t, r, conf); err == nil || !strings.Contains(err.Error(), "nope.sh") {
				t.Errorf("broken hook: got %v, want an error naming its script", err)
			}
			if _, err := os.Stat(target); err != nil {
				t.Error("a broken hook should stop the command before it changes anything")
			}

			writeFile(t, mateYAML, string(good), 0644)
			writeFile(t, conf, "x\n", 0644)
			if err := tc.run(t, r, conf); err != nil {
				t.Fatal(err)
			}
			if tc.name == "delete" { // runOn passes --force, so the hook ran
				if !r.ran("app-own") || pendingHookNames(t) != "" {
					t.Errorf("the hook should have run and be settled, pending: %q", pendingHookNames(t))
				}
				return
			}
			if pending := pendingHookNames(t); r.ran("app-own") || pending != "app/own" {
				t.Errorf("a hook skipped without a terminal should be pending, got %q", pending)
			}
			if err := r.apply(t, nil, ""); err != nil {
				t.Fatal(err)
			}
			if !r.ran("app-own") {
				t.Error("the next apply should run the pending hook")
			}
		})
	}
}

func pendingHookNames(t *testing.T) string {
	t.Helper()
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	pending, err := db.PendingHooks()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for name := range pending {
		names = append(names, name)
	}
	return strings.Join(names, ",")
}

func runStatusOutput(t *testing.T, args ...string) string {
	t.Helper()
	cmd := &cobra.Command{Use: "status", RunE: runStatus}
	cmd.Flags().String("config", "", "")
	cmd.Flags().String("profile", "", "")
	cmd.Flags().Bool("short", false, "")
	cmd.Flags().Bool("sudo", false, "")
	addScopeFlag(cmd)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}

	orig := os.Stdout
	rd, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := runStatus(cmd, nil)
	_ = w.Close()
	os.Stdout = orig
	out, _ := io.ReadAll(rd)
	_ = rd.Close()
	if runErr != nil {
		t.Fatalf("status: %v\n%s", runErr, out)
	}
	return string(out)
}
