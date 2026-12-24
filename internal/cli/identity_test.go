package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/subbeh/statemate/internal/encrypt"
)

// newIdentityRepo is newHookRepo with an identity_command, which counts its runs
// before it runs command. {key} in command is the key.
func newIdentityRepo(t *testing.T, mateYAML, command string) (r *hookRepo, runs func() int, encrypted func(path, content string)) {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	r = newHookRepo(t, "")
	calls := filepath.Join(r.marks, "calls")
	command = strings.ReplaceAll(command, "{key}", id.String())
	writeFile(t, filepath.Join(r.dir, "mate.yaml"), mateYAML+
		"age:\n  identity_command: 'echo >> "+calls+"; "+command+"'\n  recipients: ["+id.Recipient().String()+"]\n", 0644)

	runs = func() int {
		out, _ := os.ReadFile(calls)
		_ = os.Remove(calls)
		return len(out)
	}
	enc, err := encrypt.NewAgeEncryptor("", "", []string{id.Recipient().String()})
	if err != nil {
		t.Fatal(err)
	}
	encrypted = func(path, content string) {
		t.Helper()
		out, err := enc.Encrypt([]byte(content))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(r.dir, path), string(out), 0600)
	}
	return r, runs, encrypted
}

func TestIdentityCommand_RunsOnceWhenNeeded(t *testing.T) {
	r, runs, encrypted := newIdentityRepo(t, "sources: [app, other]\n", "echo {key}")
	check := func(want int, args ...string) string {
		t.Helper()
		out, err := execute(t, args...)
		if err != nil {
			t.Errorf("mate %s: %v", strings.Join(args, " "), err)
		}
		if got := runs(); got != want {
			t.Errorf("mate %s ran identity_command %d times, want %d", strings.Join(args, " "), got, want)
		}
		return out
	}
	for _, name := range []string{"status", "diff", "managed", "profile"} {
		check(0, name)
	}
	check(0, "scripts", "list")
	if err := r.apply(t, nil, ""); err != nil || runs() != 0 {
		t.Errorf("apply without #enc files: err = %v, or it ran identity_command", err)
	}

	// Each of these needs the identity by itself, and the script reads them again.
	writeFile(t, filepath.Join(r.dir, ".matescripts", "b.sh#always#before"), "#!/bin/sh\n", 0755)
	cfg, err := os.ReadFile(filepath.Join(r.dir, "mate.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(r.dir, "mate.yaml"), "include: [inc.yaml]\nvar_files: [vars.yaml]\n"+string(cfg), 0644)
	encrypted("inc.yaml#enc", "variables: {a: 1}\n")
	encrypted("vars.yaml#enc", "b: 2\n")
	encrypted("app/.config/app/secret#enc#tmpl", "{{ .Vars.a }}{{ .Vars.b }}\n")

	for _, name := range []string{"status", "diff", "doctor"} {
		check(1, name)
	}
	check(1, "secrets", "list")
	check(1, "cat", filepath.Join(r.dir, "vars.yaml#enc"))

	t.Chdir(r.home)
	if out := check(0, "__complete", "apply", ""); !strings.Contains(out, ".config/app/secret\n") {
		t.Errorf("completion should offer the #enc file it cannot compare, got %q", out)
	}
	check(0, "__complete", "apply", "--source", "")
	check(0, "__complete", "scripts", "run", "")
	check(0, "__complete", "hooks", "run", "")

	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := runs(); got != 1 {
		t.Errorf("apply ran identity_command %d times, want 1", got)
	}
	if got, _ := os.ReadFile(filepath.Join(r.home, ".config/app/secret")); string(got) != "12\n" {
		t.Errorf("secret = %q, want the include and the var_file in it", got)
	}

	writeFile(t, filepath.Join(r.dir, "other", ".mate.yaml"), "# {{ bitwarden \"a\" \"field\" \"b\" }}\n", 0644)
	if out := check(0, "__complete", "apply", ""); !strings.Contains(out, ".config/app/secret\n") {
		t.Errorf("a secret in a .mate.yaml should not stop completion, got %q", out)
	}
}

// A key that does not load stops an apply that needs it before it has done
// anything, and does not get in the way of one that needs no key.
func TestApply_IdentityFailsToLoad(t *testing.T) {
	const sources = "sources: [app, other]\n"
	for _, tc := range []struct {
		name, mateYAML string
		add            func(r *hookRepo, encrypted func(path, content string))
	}{
		{"#enc file", sources, func(_ *hookRepo, encrypted func(path, content string)) {
			encrypted("app/.config/app/secret#enc", "x\n")
		}},
		{"secret in a script", sources, func(r *hookRepo, _ func(path, content string)) {
			writeFile(t, filepath.Join(r.dir, "app/.matescripts/s.sh#always#after#tmpl"), "#!/bin/sh\n# {{ bitwarden \"a\" \"field\" \"b\" }}\n", 0755)
		}},
		{"secret in a hook", sources + "hooks:\n  h: {match: '*.conf', do: [{run: 'echo {{ bitwarden \"a\" \"field\" \"b\" }}'}]}\n",
			func(*hookRepo, func(path, content string)) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, runs, encrypted := newIdentityRepo(t, tc.mateYAML, "exit 1")
			writeFile(t, filepath.Join(r.dir, "app/.matescripts/b.sh#always#before"), "#!/bin/sh\ntouch \"$MARKS/before\"\n", 0755)
			tc.add(r, encrypted)

			if err := r.apply(t, nil, "other"); err != nil {
				t.Errorf("a source that needs no key: %v", err)
			}
			_ = runs()
			err := r.apply(t, nil, "app")
			if err == nil || !strings.Contains(err.Error(), "the age identity failed to load") {
				t.Errorf("got %v, want the identity's load error", err)
			}
			if got := runs(); got != 1 {
				t.Errorf("ran identity_command %d times, want 1", got)
			}
			if _, err := os.Stat(filepath.Join(r.home, ".config/app/app.conf")); err == nil || r.ran("before") {
				t.Error("the apply did something before it stopped")
			}
		})
	}
}

// Commands that work from the config name a mistake in it. The ones that help to
// find it keep working.
func TestInvalidConfig(t *testing.T) {
	r, _, encrypted := newIdentityRepo(t, "sources: [app, other]\nprofiles:\n  a: {extends: nope}\n", "echo {key}")
	encrypted("vars.yaml#enc", "b: 2\n")
	const mistake = `profile "a" extends unknown profile "nope"`

	for _, args := range [][]string{
		{"status"}, {"scripts", "list"}, {"scripts", "run", "hello.sh"}, {"packages", "list"}, {"packages", "apply"},
		{"secrets", "list"}, {"add", filepath.Join(r.home, ".vimrc")}, {"cat", filepath.Join(r.dir, "vars.yaml#enc")},
	} {
		if _, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), mistake) {
			t.Errorf("mate %s: got %v, want the mistake in the config", strings.Join(args, " "), err)
		}
	}
	if r.ran("hello.sh") {
		t.Error("scripts run should not have run the script")
	}

	for _, tc := range []struct {
		want string
		args []string
	}{
		{"Profile: (none)", []string{"profile"}},
		{r.dir, []string{"config", "source-dir"}},
		{"a\n", []string{"__complete", "status", "--profile", ""}},
		{"app\n", []string{"__complete", "status", "--source", ""}},
		{"hello.sh\n", []string{"__complete", "scripts", "run", ""}},
	} {
		if out, err := execute(t, tc.args...); err != nil || !strings.Contains(out, tc.want) {
			t.Errorf("mate %s: got %q, %v, want %q", strings.Join(tc.args, " "), out, err, tc.want)
		}
	}
}

// Neither needs what is in the var_files, so a missing key does not matter.
func TestVarFileThatCannotBeDecrypted(t *testing.T) {
	r, _, encrypted := newIdentityRepo(t, "sources: [app, other]\nvar_files: [vars.yaml]\n", "exit 1")
	encrypted("vars.yaml#enc", "b: 2\n")

	if out, err := execute(t, "scripts", "list"); err != nil || !strings.Contains(out, "hello.sh") {
		t.Errorf("scripts list: got %q, %v", out, err)
	}
	if _, err := execute(t, "scripts", "run", "hello.sh"); err != nil || !r.ran("hello.sh") {
		t.Errorf("scripts run of a script that is no template: %v", err)
	}
}
