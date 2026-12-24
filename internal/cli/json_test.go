package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// runMate runs mate as main does and returns what it printed. Flags live on the
// global commands, so they are put back afterwards.
func runMate(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	read := func(dst **os.File) func() string {
		orig := *dst
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		*dst = w
		return func() string {
			*dst = orig
			_ = w.Close()
			out, _ := io.ReadAll(r)
			_ = r.Close()
			return string(out)
		}
	}
	outDone, errDone := read(&os.Stdout), read(&os.Stderr)
	rootCmd.SetArgs(args)
	err = Execute()
	stdout, stderr = outDone(), errDone()

	rootCmd.SetArgs(nil)
	cmd, _, _ := rootCmd.Find(args)
	cmd.SilenceUsage, cmd.SilenceErrors = false, false
	cmd.Flags().Visit(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
	return stdout, stderr, err
}

func runMateJSON(t *testing.T, payload any, args ...string) {
	t.Helper()
	stdout, stderr, err := runMate(t, append(args, "--json")...)
	if err != nil || stderr != "" {
		t.Fatalf("mate %v --json: err %v, stderr %q", args, err, stderr)
	}
	if strings.Contains(stdout, "null") {
		t.Errorf("mate %v --json printed a null:\n%s", args, stdout)
	}
	if err := json.Unmarshal([]byte(stdout), payload); err != nil {
		t.Fatalf("mate %v --json: %v\n%s", args, err, stdout)
	}
}

func TestJSONOutput(t *testing.T) {
	r := newHookRepo(t, repoHooks)
	conf := filepath.Join(r.home, ".config/app/app.conf")
	src := filepath.Join(r.dir, "app/.config/app/app.conf")
	twin := filepath.Join(r.dir, "other/.config/app/app.conf#perm:600#tmpl")
	writeFile(t, twin, "x\n", 0644)

	var status statusJSON
	runMateJSON(t, &status, "status")
	if want := (changeJSON{Target: conf, Source: src, SourceName: "app", Status: "new"}); len(status.Changes) == 0 || status.Changes[0] != want {
		t.Errorf("status changes = %+v, want %+v first", status.Changes, want)
	}
	// Reported on stderr without --json.
	if len(status.Conflicts) != 1 || status.Conflicts[0].Target != conf || len(status.Conflicts[0].Sources) != 2 {
		t.Errorf("status conflicts = %+v, want one for %s", status.Conflicts, conf)
	}
	if len(status.Hooks) != 3 || len(status.Scripts) != 1 || status.Scripts[0].Timing != "after" {
		t.Errorf("status hooks = %+v, scripts = %+v", status.Hooks, status.Scripts)
	}

	var managed []managedJSON
	runMateJSON(t, &managed, "managed", twin)
	want := []managedJSON{{Target: conf, Source: twin, SourceName: "other", Active: true, Attrs: attrsJSON{Perm: "0600", Tmpl: true}}}
	if !reflect.DeepEqual(managed, want) {
		t.Errorf("managed = %+v, want %+v", managed, want)
	}

	var scripts []scriptJSON
	runMateJSON(t, &scripts, "scripts", "list")
	if len(scripts) != 3 {
		t.Errorf("scripts list = %+v, want 3 scripts", scripts)
	}

	var managers []managerJSON
	runMateJSON(t, &managers, "packages", "list")

	var prof profileJSON
	runMateJSON(t, &prof, "profile", "--profile", "work")
	if want := (profileJSON{Profile: "work", Chain: []string{"work"}, DetectedBy: "flag",
		Sources: []string{filepath.Join(r.dir, "app"), filepath.Join(r.dir, "other")}}); !reflect.DeepEqual(prof, want) {
		t.Errorf("profile = %+v, want %+v", prof, want)
	}
}

// A caller that expects JSON must get an error, never text that looks like data.
func TestJSONRejected(t *testing.T) {
	newHookRepo(t, repoHooks)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"apply", "--json"}, "--json is not supported by 'apply'"},
		{[]string{"packages", "apply", "--json"}, "--json is not supported by 'packages apply'"},
		{[]string{"packages", "--json"}, "--json is not supported by 'packages'"},
		{[]string{"--json"}, "--json is not supported by 'mate'"},
		{[]string{"status", "--short", "--json"}, "cannot combine --short with --json"},
		{[]string{"status", "/nowhere", "--json"}, "/nowhere"},
	} {
		stdout, stderr, err := runMate(t, tc.args...)
		if err == nil || stdout != "" || !strings.Contains(stderr, tc.want) {
			t.Errorf("mate %v: err %v, stdout %q, stderr %q; want only %q on stderr", tc.args, err, stdout, stderr, tc.want)
		}
	}
}
