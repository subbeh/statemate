package cli

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/huh/v2"
	"filippo.io/age"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/packages"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/state"
)

// hookRepo is a throwaway repository for running mate apply end to end. Every
// hook and script in it touches a file named after itself in marks, so a test
// can tell what ran.
type hookRepo struct {
	dir, home, marks string
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// newHookRepo builds a repository with two sources. app's one file triggers a
// repo hook whose script: step lives in the repository root, a repo hook whose
// script: step lives in the other source, and a hook from app's own .mate.yaml.
// A repo-root #always#after script stands in for the lifecycle scripts a scoped
// run must not run.
//
// HOME, the XDG directories and STATEMATE_DIR all point into the test's temp
// dir, so nothing touches the real state database or config.
func newHookRepo(t *testing.T, mateYAML string) *hookRepo {
	t.Helper()
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	r := &hookRepo{
		dir:   filepath.Join(root, "repo"),
		home:  filepath.Join(root, "home"),
		marks: filepath.Join(root, "marks"),
	}
	for _, d := range []string{r.home, r.marks} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", r.home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("STATEMATE_DIR", r.dir)
	t.Setenv("MARKS", r.marks)

	touch := func(name string) string { return "#!/bin/sh\ntouch \"$MARKS/" + name + "\"\n" }

	writeFile(t, filepath.Join(r.dir, "mate.yaml"), mateYAML, 0644)
	writeFile(t, filepath.Join(r.dir, ".matescripts", "hello.sh"), touch("hello.sh"), 0755)
	writeFile(t, filepath.Join(r.dir, ".matescripts", "lifecycle.sh#always#after"), touch("lifecycle"), 0755)
	writeFile(t, filepath.Join(r.dir, "app", ".config", "app", "app.conf"), "x\n", 0644)
	writeFile(t, filepath.Join(r.dir, "app", ".mate.yaml"), `hooks:
  own:
    match: "*.conf"
    do:
      - run: touch "$MARKS/app-own"
`, 0644)
	writeFile(t, filepath.Join(r.dir, "other", ".config", "other", "other.txt"), "y\n", 0644)
	writeFile(t, filepath.Join(r.dir, "other", ".matescripts", "elsewhere.sh"), touch("elsewhere.sh"), 0755)
	return r
}

// repoHooks is a mate.yaml whose hooks call scripts outside the app source.
const repoHooks = `sources: [app, other]
hooks:
  root-script:
    match: "*.conf"
    do:
      - script: hello.sh
  other-script:
    match: "*.conf"
    do:
      - script: elsewhere.sh
`

// apply runs mate apply with --force, so hooks run without a terminal.
func (r *hookRepo) apply(t *testing.T, args []string, sourceFlag string) error {
	t.Helper()
	return r.applyWith(t, args, sourceFlag, applyOptions{force: true})
}

func (r *hookRepo) applyWith(t *testing.T, args []string, sourceFlag string, opts applyOptions) error {
	t.Helper()
	return r.command(t, sourceFlag, func(cmd *cobra.Command) error { return applyWith(cmd, args, opts) })
}

func (r *hookRepo) command(t *testing.T, sourceFlag string, run func(*cobra.Command) error) error {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.Flags().String("config", "", "")
	cmd.Flags().String("profile", "", "")
	addScopeFlag(cmd)
	if err := cmd.Flags().Set(scopeFlagName, sourceFlag); err != nil {
		t.Fatal(err)
	}
	return run(cmd)
}

// output returns what fn prints to stdout and stderr.
func output(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	fn()
	os.Stdout, os.Stderr = stdout, stderr
	_ = w.Close()
	out, _ := io.ReadAll(r)
	return string(out)
}

func (r *hookRepo) ran(name string) bool {
	_, err := os.Stat(filepath.Join(r.marks, name))
	return err == nil
}

// A scoped apply used to drop every source and script before collecting hooks,
// so source hooks were never loaded and any script: step failed as "not found"
// after the files had already been written.
func TestApplyScoped_RunsHooksForWrittenFiles(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		source string
		// lifecycle is whether the repo-root #after script should run.
		lifecycle bool
	}{
		{name: "no scope", lifecycle: true},
		{name: "path scope", args: []string{"~/.config/app/app.conf"}},
		{name: "directory with a trailing slash", args: []string{"app/.config/app/"}},
		{name: "source scope", source: "app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, repoHooks)

			if err := r.apply(t, tc.args, tc.source); err != nil {
				t.Fatalf("apply failed: %v", err)
			}

			if _, err := os.Stat(filepath.Join(r.home, ".config", "app", "app.conf")); err != nil {
				t.Errorf("app.conf was not written: %v", err)
			}
			for _, mark := range []string{"hello.sh", "elsewhere.sh", "app-own"} {
				if !r.ran(mark) {
					t.Errorf("hook step %s did not run", mark)
				}
			}
			// Scoping still keeps lifecycle scripts out of the run.
			if got := r.ran("lifecycle"); got != tc.lifecycle {
				t.Errorf("repo-root #after script ran = %v, want %v", got, tc.lifecycle)
			}
		})
	}
}

func TestApply_HookPatternsIgnoreSourceAttributes(t *testing.T) {
	r := newHookRepo(t, `sources: [app]
hooks:
  attributed:
    match: ".config#perm-r:700/app/*.conf#tmpl#perm:600"
    do:
      - run: printf '%s' "$STATEMATE_HOOK_FILES" > "$MARKS/attributed"
`)
	plainDir := filepath.Join(r.dir, "app", ".config")
	attrDir := plainDir + "#perm-r:700"
	if err := os.Rename(plainDir, attrDir); err != nil {
		t.Fatal(err)
	}
	plainFile := filepath.Join(attrDir, "app", "app.conf")
	if err := os.Rename(plainFile, plainFile+"#tmpl#perm:600"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, plainFile+"#tmpl#perm:600", `{{ "rendered" }}`, 0644)

	if err := r.apply(t, nil, ""); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	target := filepath.Join(r.home, ".config", "app", "app.conf")
	if content, err := os.ReadFile(target); err != nil || string(content) != "rendered" {
		t.Fatalf("deployed content = %q, %v; want rendered", content, err)
	}
	if files, err := os.ReadFile(filepath.Join(r.marks, "attributed")); err != nil || string(files) != target {
		t.Errorf("hook files = %q, %v; want %q", files, err, target)
	}
	if !r.ran("app-own") {
		t.Error("plain source hook pattern should still match attributed source files")
	}
}

// A broken hook used to be noticed only after the files were written and the
// packages prompted for, so the apply failed with its work half done.
func TestApply_BrokenHookFailsBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mateYAML string
		appYAML  string
	}{
		{
			name: "unknown script",
			mateYAML: `sources: [app]
hooks:
  missing:
    match: "*.conf"
    do:
      - script: nope.sh
`,
		},
		{
			name: "run template does not parse",
			mateYAML: `sources: [app]
hooks:
  bad:
    match: "*.conf"
    do:
      - run: echo {{ .Files
`,
		},
		{
			name:     "source hook without match",
			mateYAML: "sources: [app]\n",
			appYAML: `hooks:
  bad:
    do:
      - run: "true"
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, tc.mateYAML)
			if tc.appYAML != "" {
				writeFile(t, filepath.Join(r.dir, "app", ".mate.yaml"), tc.appYAML, 0644)
			}

			err := r.apply(t, nil, "")
			if err == nil || !strings.Contains(err.Error(), "invalid hooks") {
				t.Fatalf("want an invalid hooks error, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(r.home, ".config", "app", "app.conf")); err == nil {
				t.Error("app.conf was written before the broken hook was reported")
			}
			if r.ran("lifecycle") {
				t.Error("#after script ran despite the broken hook")
			}
		})
	}
}

// d at the apply prompt shows the diff of the listed files and asks again;
// the answer after it still decides whether the files are written.
func TestApply_DiffAtConfirmPrompt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		applied bool
	}{
		{name: "enter applies", input: "d\n\n", applied: true},
		{name: "n cancels", input: "d\nn\n", applied: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [other]\n")
			withStdin(t, tc.input)

			var err error
			got := output(t, func() { err = r.applyWith(t, nil, "", applyOptions{noScripts: true}) })
			if err != nil {
				t.Fatalf("apply failed: %v", err)
			}
			if n := strings.Count(got, "Apply these changes?"); n != 2 {
				t.Errorf("want the prompt twice, got %d:\n%s", n, got)
			}
			if !strings.Contains(got, "=== ~/.config/other/other.txt ===") || !strings.Contains(got, "+y") {
				t.Errorf("diff of other.txt missing:\n%s", got)
			}
			_, err = os.Stat(filepath.Join(r.home, ".config", "other", "other.txt"))
			if applied := err == nil; applied != tc.applied {
				t.Errorf("other.txt written = %v, want %v", applied, tc.applied)
			}
		})
	}
}

// s at the apply prompt applies only what stays checked: an unchecked file, its
// directory, state row and orphan stay as they are, and nothing that matches
// only unchecked files is due.
func TestApply_SelectAtConfirmPrompt(t *testing.T) {
	r := newHookRepo(t, "sources: [app, other]\n")
	orphanSource := filepath.Join(r.dir, "other", ".config", "gone", "old.txt")
	writeFile(t, orphanSource, "o\n", 0644)
	if err := r.apply(t, []string{orphanSource}, ""); err != nil {
		t.Fatalf("first apply failed: %v", err)
	}
	if err := os.Remove(orphanSource); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"app", "other"} {
		writeFile(t, filepath.Join(r.dir, src, ".matescripts", src+"-changed.sh#onchange#after"), "#!/bin/sh\n", 0755)
	}
	target := func(rel string) string { return filepath.Join(r.home, ".config", rel) }

	// Keeps only other.txt checked.
	origChecklist := runChecklist
	defer func() { runChecklist = origChecklist }()
	var labels []string
	runChecklist = func(options []huh.Option[string]) ([]string, error) {
		for _, o := range options {
			labels = append(labels, o.Key)
		}
		return []string{target("other/other.txt")}, nil
	}

	withStdin(t, "s\n")
	var err error
	out := output(t, func() { err = r.applyWith(t, nil, "", applyOptions{clean: true}) })
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	want := []string{"~/.config/app/app.conf (new)", "~/.config/other/other.txt (new)", "~/.config/gone/old.txt (remove)"}
	if !slices.Equal(labels, want) {
		t.Errorf("checklist = %q, want %q", labels, want)
	}
	for rel, exists := range map[string]bool{"other/other.txt": true, "gone/old.txt": true, "app": false} {
		if _, err := os.Stat(target(rel)); (err == nil) != exists {
			t.Errorf("%s exists = %v, want %v", rel, err == nil, exists)
		}
	}

	// Without a terminal a due script is named in a warning instead of run.
	if !strings.Contains(out, "other-changed.sh") || strings.Contains(out, "app-changed.sh") {
		t.Errorf("want only other-changed.sh due, got:\n%s", out)
	}

	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if fe, err := db.GetFile(target("app/app.conf")); err != nil || fe != nil {
		t.Errorf("unchecked app.conf has a state row: %v, %v", fe, err)
	}
	if hooks, err := db.PendingHooks(); err != nil || len(hooks) != 0 {
		t.Errorf("hook matching only unchecked files is pending: %v, %v", hooks, err)
	}
}

// With nothing to read an answer from (cron, CI, `< /dev/null`), the install
// prompt cannot be confirmed. Every manager with missing packages has to be
// named in a warning, as skipped scripts are, instead of the first failed
// prompt silently abandoning the rest.
func TestInstallMissingPackages_WarnsWithoutTerminal(t *testing.T) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = stdinW.Close() // immediate EOF, like </dev/null
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origIn, origOut, origErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = stdinR, stdoutW, stderrW
	t.Cleanup(func() { os.Stdin, os.Stdout, os.Stderr = origIn, origOut, origErr })

	missing := func(names ...string) []packages.PackageStatus {
		var s []packages.PackageStatus
		for _, n := range names {
			s = append(s, packages.PackageStatus{Name: n, Status: packages.StatusMissing, Sources: []string{"config"}})
		}
		return s
	}
	results := []packages.SyncResult{
		{Manager: "brew", Statuses: missing("ripgrep", "fd")},
		{Manager: "pacman", Statuses: missing("neovim")},
	}

	runErr := installMissingPackages(results, &config.Config{}, false, false, plan.Scope{})

	_ = stdoutW.Close()
	_ = stderrW.Close()
	_, _ = io.ReadAll(stdoutR)
	stderr, _ := io.ReadAll(stderrR)
	os.Stdin, os.Stdout, os.Stderr = origIn, origOut, origErr

	if runErr != nil {
		t.Fatalf("unexpected error: %v", runErr)
	}
	got := string(stderr)
	for _, want := range []string{
		"no terminal to confirm on",
		"brew: ripgrep, fd",
		"pacman: neovim",
		"--force",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("warning missing %q:\n%s", want, got)
		}
	}
}

// A source's .mate.yaml can generate files from secrets (an SSH key per name in
// a variable is the common case). On a fresh machine nothing is cached yet, and
// rendering that file while scanning failed with "no secrets cache found"
// before apply had reached the fetch that would have filled the cache.
func TestApply_FetchesSecretsUsedByDirConfigBeforeScanning(t *testing.T) {
	root := isolateHome(t)
	home := filepath.Join(root, "home")
	repo := filepath.Join(root, "repo")
	t.Setenv("STATEMATE_DIR", repo)

	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(root, "key.txt")
	writeFile(t, keyPath, id.String()+"\n", 0600)

	// A bw that is unlocked and holds one item with a custom field.
	bin := filepath.Join(root, "bin")
	writeFile(t, filepath.Join(bin, "bw"), `#!/bin/sh
case "$1" in
  status) echo '{"status":"unlocked"}' ;;
  sync) echo synced ;;
  list) echo '[{"id":"1","name":"api","fields":[{"name":"token","value":"s3cret"}]}]' ;;
esac
`, 0755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	writeFile(t, filepath.Join(repo, "mate.yaml"), `sources: [app]
age:
  identity: "`+keyPath+`"
  recipients: ["`+id.Recipient().String()+`"]
`, 0644)
	writeFile(t, filepath.Join(repo, "app", ".mate.yaml"), `generate:
  - target: .config/app/token
    content: '{{ bitwarden "api" "field" "token" }}'
`, 0644)

	if err := (&hookRepo{}).apply(t, nil, ""); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(home, ".config", "app", "token"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "s3cret" {
		t.Errorf("generated file = %q, want %q", got, "s3cret")
	}
}

// --clean removes only the orphans inside the scope, and runs the hooks that
// match them.
func TestApply_CleanRemovesInScopeOrphans(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		source   string
		wantGone []string
		wantKept []string
	}{
		{name: "no scope", wantGone: []string{"app/old.conf", "other/old.txt"}},
		{name: "source scope", source: "app", wantGone: []string{"app/old.conf"}, wantKept: []string{"other/old.txt"}},
		{name: "path scope", args: []string{"HOME/.config/other"}, wantGone: []string{"other/old.txt"}, wantKept: []string{"app/old.conf"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app, other]\n")
			writeFile(t, filepath.Join(r.dir, "app", ".config", "app", "old.conf"), "o\n", 0644)
			writeFile(t, filepath.Join(r.dir, "other", ".config", "other", "old.txt"), "o\n", 0644)
			if err := r.apply(t, nil, ""); err != nil {
				t.Fatalf("first apply failed: %v", err)
			}
			for _, f := range []string{"app/.config/app/old.conf", "other/.config/other/old.txt"} {
				if err := os.Remove(filepath.Join(r.dir, f)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.RemoveAll(r.marks); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(r.marks, 0755); err != nil {
				t.Fatal(err)
			}

			var args []string
			for _, a := range tc.args {
				args = append(args, strings.Replace(a, "HOME", r.home, 1))
			}
			// mate status lists what apply --clean removes for the same scope.
			var statusErr error
			status := output(t, func() { statusErr = r.command(t, tc.source, func(cmd *cobra.Command) error { return runStatus(cmd, args) }) })
			for _, f := range append(slices.Clone(tc.wantGone), tc.wantKept...) {
				if listed, want := strings.Contains(status, f), slices.Contains(tc.wantGone, f); listed != want || statusErr != nil {
					t.Errorf("status lists %s = %v, want %v (error %v)", f, listed, want, statusErr)
				}
			}
			if err := r.applyWith(t, args, tc.source, applyOptions{force: true, clean: true}); err != nil {
				t.Fatalf("apply --clean failed: %v", err)
			}

			target := func(f string) string {
				dir, name, _ := strings.Cut(f, "/")
				return filepath.Join(r.home, ".config", dir, name)
			}
			for _, f := range tc.wantGone {
				if _, err := os.Stat(target(f)); !os.IsNotExist(err) {
					t.Errorf("orphan %s was not removed", f)
				}
			}
			for _, f := range tc.wantKept {
				if _, err := os.Stat(target(f)); err != nil {
					t.Errorf("out-of-scope orphan %s was removed", f)
				}
			}
			// app's own *.conf hook matches the removed old.conf.
			if got, want := r.ran("app-own"), tc.source != "" || tc.args == nil; got != want {
				t.Errorf("app-own hook ran = %v, want %v", got, want)
			}
		})
	}
}

// A #before script may write a var_file, so #after scripts must see its values.
func TestApply_AfterScriptUsesReloadedVars(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\nvar_files: [vars.yaml]\nvariables: {token: old}\n")
	writeFile(t, filepath.Join(r.dir, ".matescripts", "gen.sh#always#before"),
		"#!/bin/sh\necho 'token: new' > \"$STATEMATE_DIR/vars.yaml\"\n", 0755)
	writeFile(t, filepath.Join(r.dir, ".matescripts", "use.sh#always#after#tmpl"),
		"#!/bin/sh\ntouch \"$MARKS/{{ .Vars.token }}\"\n", 0755)

	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	if !r.ran("new") || r.ran("old") {
		t.Error("the #after script rendered the variables from before the reload")
	}
}

// A target only root can read is compared through sudo before the list is shown,
// so it is confirmed like any other. When sudo is refused it is left alone, and
// the apply fails naming it.
func TestApply_UnreadableTarget(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: every target is readable")
	}
	for _, tc := range []struct {
		name, sudo string
		noConfirm  bool
	}{
		{name: "sudo granted", sudo: `if [ "$1" = -n ]; then [ -e "$MARKS/password" ] || exit 1; shift; else touch "$MARKS/password"; fi
chmod 700 "$LOCKED"; "$@"; rc=$?; chmod 000 "$LOCKED"; exit $rc
`},
		{name: "sudo refused", sudo: "exit 1\n", noConfirm: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\n")
			locked := filepath.Join(r.home, ".config", "app")
			target := filepath.Join(locked, "app.conf")
			writeFile(t, target, "by hand\n", 0644)
			bin := t.TempDir()
			writeFile(t, filepath.Join(bin, "sudo"), "#!/bin/sh\n"+tc.sudo, 0755)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("LOCKED", locked)
			if err := os.Chmod(locked, 0000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(locked, 0755) })

			withStdin(t, "n\n")
			var err error
			out := output(t, func() { err = r.applyWith(t, nil, "", applyOptions{noConfirm: tc.noConfirm}) })

			if tc.noConfirm {
				if err == nil || !strings.Contains(err.Error(), "app.conf") {
					t.Errorf("want an error naming app.conf, got %v", err)
				}
			} else if err != nil || !strings.Contains(out, "! ~/.config/app/app.conf") {
				t.Errorf("want app.conf listed as a conflict, got error %v and:\n%s", err, out)
			}
			if err := os.Chmod(locked, 0755); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(target); string(got) != "by hand\n" {
				t.Errorf("target was overwritten with %q", got)
			}
		})
	}
}

// zz.txt was edited by hand, and is written after app.conf, whose hook is due.
func newConflictRepo(t *testing.T) (r *hookRepo, conflict string) {
	t.Helper()
	r = newHookRepo(t, "sources: [app]\n")
	writeFile(t, filepath.Join(r.dir, "app", ".config", "app", "zz.txt"), "source\n", 0644)
	writeFile(t, filepath.Join(r.dir, ".matescripts", "early.sh#always#before#noconfirm"), "#!/bin/sh\ntouch \"$MARKS/early\"\n", 0755)
	conflict = filepath.Join(r.home, ".config", "app", "zz.txt")
	writeFile(t, conflict, "by hand\n", 0644)
	return r, conflict
}

// Conflicts are settled before any script runs or file is written.
func TestApply_ConflictsComeFirst(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		opts        applyOptions
		wantErr     string
		written     bool   // app.conf, and the #before script ran
		conflict    string // content of zz.txt afterwards
	}{
		{name: "abort", input: "y\na\n", wantErr: "aborted by user", conflict: "by hand\n"},
		{name: "skip", input: "y\ns\n", written: true, conflict: "by hand\n"},
		{name: "overwrite", input: "y\no\n", written: true, conflict: "source\n"},
		{name: "nobody to ask", opts: applyOptions{noConfirm: true}, wantErr: "zz.txt", written: true, conflict: "by hand\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, conflict := newConflictRepo(t)
			withStdin(t, tc.input)
			err := r.applyWith(t, nil, "", tc.opts)
			if (err == nil) != (tc.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
			if _, err := os.Stat(filepath.Join(r.home, ".config", "app", "app.conf")); (err == nil) != tc.written {
				t.Errorf("app.conf written = %v, want %v", err == nil, tc.written)
			}
			if r.ran("early") != tc.written {
				t.Errorf("#before script ran = %v, want %v", r.ran("early"), tc.written)
			}
			if got, _ := os.ReadFile(conflict); string(got) != tc.conflict {
				t.Errorf("zz.txt = %q, want %q", got, tc.conflict)
			}
		})
	}
}

// A #before script can change a variable, and so turn a file that matched into a
// conflict. That one is listed and asked about after the script, still before any
// write.
func TestApply_ConflictFromBeforeScript(t *testing.T) {
	for _, tc := range []struct{ name, input, wantErr, content string }{
		{"overwrite", "y\ny\no\n", "", "new\n"},
		{"abort", "y\ny\na\n", "aborted by user", "old\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\nvar_files: [vars.yaml]\nvariables: {token: old}\n")
			writeFile(t, filepath.Join(r.dir, ".matescripts", "gen.sh#always#before#noconfirm"),
				"#!/bin/sh\necho 'token: new' > \"$STATEMATE_DIR/vars.yaml\"\n", 0755)
			writeFile(t, filepath.Join(r.dir, "app", ".zz#tmpl"), "{{ .Vars.token }}\n", 0644)
			target := filepath.Join(r.home, ".zz")
			writeFile(t, target, "old\n", 0644)
			withStdin(t, tc.input)

			err := r.applyWith(t, nil, "", applyOptions{})
			if (err == nil) != (tc.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
			if got, _ := os.ReadFile(target); string(got) != tc.content {
				t.Errorf(".zz = %q, want %q", got, tc.content)
			}
			_, err = os.Stat(filepath.Join(r.home, ".config", "app", "app.conf"))
			if written := err == nil; written != (tc.wantErr == "") {
				t.Errorf("app.conf written = %v", written)
			}
		})
	}
}

// The sources are read again after #before scripts. What that adds to the changes
// is asked about once, and does not hold up the changes confirmed before.
func TestApply_RescansAfterBeforeScripts(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		opts        applyOptions
		unchecked   string // left out in the [s]elect checklist
		wantErr     string
		want        []string // files in HOME afterwards
	}{
		{name: "accepted", input: "y\ny\n", want: []string{".added", ".gen", ".kept"}},
		{name: "declined", input: "y\nn\n", want: []string{".gen", ".kept"}},
		{name: "unchecked stays out", input: "s\ny\n", unchecked: ".kept", want: []string{".added", ".gen"}},
		{name: "no answer", input: "y\n", wantErr: "no terminal"},
		{name: "noconfirm", opts: applyOptions{noConfirm: true}, want: []string{".added", ".gen", ".kept"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\nvar_files: [vars.yaml]\nvariables: {token: old}\n")
			if err := os.RemoveAll(filepath.Join(r.dir, "app", ".config")); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(r.dir, "app", ".kept"), "x\n", 0644)
			writeFile(t, filepath.Join(r.dir, "app", ".mate.yaml"), "generate:\n  - target: .gen\n    content: '{{ .Vars.token }}'\n", 0644)
			writeFile(t, filepath.Join(r.dir, ".matescripts", "gen.sh#always#before#noconfirm"),
				"#!/bin/sh\necho 'token: new' > \"$STATEMATE_DIR/vars.yaml\"\necho x > \"$STATEMATE_DIR/app/.added\"\n", 0755)
			writeFile(t, filepath.Join(r.dir, ".matescripts", "seen.sh#onchange#after#noconfirm"),
				"#!/bin/sh\n# Onchange: .added\ntouch \"$MARKS/seen\"\n", 0755)
			withStdin(t, tc.input)
			origChecklist := runChecklist
			defer func() { runChecklist = origChecklist }()
			runChecklist = func(options []huh.Option[string]) ([]string, error) {
				var checked []string
				for _, o := range options {
					if filepath.Base(o.Value) != tc.unchecked {
						checked = append(checked, o.Value)
					}
				}
				return checked, nil
			}

			err := r.applyWith(t, nil, "", tc.opts)
			if (err == nil) != (tc.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
			var got []string
			for _, f := range []string{".added", ".gen", ".kept"} {
				if _, err := os.Stat(filepath.Join(r.home, f)); err == nil {
					got = append(got, f)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("written = %v, want %v", got, tc.want)
			}
			if gen, err := os.ReadFile(filepath.Join(r.home, ".gen")); err == nil && string(gen) != "new" {
				t.Errorf(".gen = %q, want the value the script set", gen)
			}
			if want := slices.Contains(tc.want, ".added"); r.ran("seen") != want {
				t.Errorf("#onchange script for .added ran = %v, want %v", r.ran("seen"), want)
			}
		})
	}
}

// mate clean takes paths relative to the current directory, like rm does, and
// asks about each orphan under a directory. An empty one is not that directory.
func TestClean_Paths(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\n")
	names := []string{".old", "dir/one", "dir/two", "keep"}
	for _, name := range names {
		writeFile(t, filepath.Join(r.dir, "app", name), "x\n", 0644)
	}
	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.Remove(filepath.Join(r.dir, "app", name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(r.home)
	if err := runOn(t, runClean, ""); err == nil {
		t.Error("want an error for an empty path")
	}
	withStdin(t, "y\ny\nn\n")
	if err := runOn(t, runClean, "./.old", "dir/"); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, r.home, map[string]bool{".old": false, "dir/one": false, "dir/two": true, "keep": true})
}

// Files that could not be compared are counted next to the diffs of the others,
// but not when they are outside the scope.
func TestDiff_CountsUnreadableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: every target is readable")
	}
	r := newHookRepo(t, "sources: [app, other]\n")
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "sudo"), "#!/bin/sh\nexit 1\n", 0755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	locked := filepath.Join(r.home, ".config", "app")
	writeFile(t, filepath.Join(locked, "app.conf"), "by hand\n", 0644)
	if err := os.Chmod(locked, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0755) })

	for _, tc := range []struct {
		args    []string
		skipped bool
	}{{nil, true}, {[]string{"~/.config/other/other.txt"}, false}} {
		var err error
		out := output(t, func() { err = runOn(t, runDiff, tc.args...) })
		if err != nil || !strings.Contains(out, "other.txt") || strings.Contains(out, "1 file(s) skipped") != tc.skipped {
			t.Errorf("diff %v: want the skipped file counted = %v, got error %v and:\n%s", tc.args, tc.skipped, err, out)
		}
	}
}

// An orphan whose source a #before script brings back is not an orphan any more.
func TestApply_CleanKeepsRestoredOrphan(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\n")
	src := filepath.Join(r.dir, "app", ".back")
	writeFile(t, src, "x\n", 0644)
	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(r.dir, ".matescripts", "back.sh#always#before"), "#!/bin/sh\necho x > \"$STATEMATE_DIR/app/.back\"\n", 0755)

	if err := r.applyWith(t, nil, "", applyOptions{force: true, clean: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.home, ".back")); err != nil {
		t.Errorf("the restored file was removed: %v", err)
	}
}

func TestApply_DryRunListsConflicts(t *testing.T) {
	r, conflict := newConflictRepo(t)
	withStdin(t, "")
	var err error
	out := output(t, func() { err = r.applyWith(t, nil, "", applyOptions{dryRun: true}) })
	if err != nil || !strings.Contains(out, "! "+conflict) || !strings.Contains(out, "1 files would be applied, 1 in conflict") {
		t.Errorf("want zz.txt listed as a conflict, got error %v and:\n%s", err, out)
	}
}

// A phase that fails ends the run, but the hooks of files already written stay
// pending, and the summary and the files left alone are still reported.
func TestApply_FailureLosesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: every directory is writable")
	}
	for _, tc := range []struct {
		name, mateYAML, wantErr string
		prepare                 func(t *testing.T, r *hookRepo)
	}{
		{"write", "sources: [app]\n", "zzdir", func(t *testing.T, r *hookRepo) {
			writeFile(t, filepath.Join(r.dir, "app", ".zzdir", "f"), "x\n", 0644)
			dir := filepath.Join(r.home, ".zzdir")
			if err := os.Mkdir(dir, 0555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0755) })
		}},
		{"owner", "sources: [app]\n", "no-such-user", func(t *testing.T, r *hookRepo) {
			src := filepath.Join(r.dir, "app", ".config", "app", "app.conf")
			if err := os.Rename(src, src+"#owner:no-such-user"); err != nil {
				t.Fatal(err)
			}
		}},
		{"package", "sources: [app]\npackages: [{tool: brew}]\n", "installing packages", func(*testing.T, *hookRepo) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, tc.mateYAML)
			writeFile(t, filepath.Join(r.dir, "app", ".aa"), "source\n", 0644)
			writeFile(t, filepath.Join(r.home, ".aa"), "by hand\n", 0644)
			bin := t.TempDir()
			writeFile(t, filepath.Join(bin, "sudo"), "#!/bin/sh\nexit 1\n", 0755)
			writeFile(t, filepath.Join(bin, "brew"), "#!/bin/sh\n[ \"$1\" != install ]\n", 0755)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			tc.prepare(t, r)
			withStdin(t, "")

			var err error
			out := output(t, func() { err = r.applyWith(t, nil, "", applyOptions{yes: true}) })
			for _, want := range []string{tc.wantErr, filepath.Join(r.home, ".aa")} {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("error should name %q, got %v", want, err)
				}
			}
			if tc.name != "owner" && !strings.Contains(out, "applied 1") {
				t.Errorf("want a summary, got:\n%s", out)
			}
			if pending := pendingHookNames(t); pending != "app/own" || r.ran("app-own") {
				t.Errorf("pending hooks = %q, ran = %v; want app/own pending", pending, r.ran("app-own"))
			}
		})
	}
}
