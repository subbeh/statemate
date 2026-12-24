package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subbeh/statemate/internal/encrypt/gpgtest"
)

func TestGPG(t *testing.T) {
	gpgtest.Keyring(t)
	gpgBlock := "gpg:\n  recipients: [" + gpgtest.NewKey(t, "me", "") + "]\n"
	const sources = "sources: [app, other]\n"
	r, _, encryptedWithAge := newIdentityRepo(t, sources, "echo {key}")
	mateYAML := filepath.Join(r.dir, "mate.yaml")
	ageConfig, err := os.ReadFile(mateYAML)
	if err != nil {
		t.Fatal(err)
	}
	src := func(name string) string { return filepath.Join(r.dir, "app/.config/app", name) }
	mate := func(args ...string) string {
		t.Helper()
		out, err := execute(t, args...)
		if err != nil {
			t.Fatalf("mate %s: %v", strings.Join(args, " "), err)
		}
		return out
	}

	// gpg alone.
	writeFile(t, mateYAML, sources+gpgBlock, 0644)
	writeFile(t, src("token"), "one\n", 0600)
	mate("encrypt", src("token"))
	if data, _ := os.ReadFile(src("token#enc")); !strings.HasPrefix(string(data), "-----BEGIN PGP MESSAGE-----") {
		t.Fatalf("token#enc is not a gpg file: %q", data)
	}
	t.Setenv("VISUAL", "echo two >>")
	mate("edit", src("token#enc"))
	if out := mate("cat", src("token#enc")); out != "one\ntwo\n" {
		t.Errorf("cat = %q", out)
	}
	if out := mate("doctor"); !strings.Contains(out, "gpg: recipients and secret key") || strings.Contains(out, "age:") {
		t.Errorf("doctor = %q", out)
	}

	// Next to an age file, with recipients for both and no encrypt_with.
	writeFile(t, mateYAML, string(ageConfig)+gpgBlock, 0644)
	encryptedWithAge("app/.config/app/old#enc", "old\n")
	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"token": "one\ntwo\n", "old": "old\n"} {
		if got, _ := os.ReadFile(filepath.Join(r.home, ".config/app", name)); string(got) != want {
			t.Errorf("deployed %s = %q, want %q", name, got, want)
		}
	}
	t.Setenv("VISUAL", "touch "+filepath.Join(r.marks, "editor")+" #")
	for _, args := range [][]string{{"edit", src("token#enc")}, {"encrypt", src("app.conf")}} {
		if _, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), "encrypt_with") {
			t.Errorf("mate %s: err = %v, want it to name encrypt_with", args[0], err)
		}
	}
	if r.ran("editor") {
		t.Error("edit opened the editor for changes it could not save")
	}

	// Completion must not open a PIN prompt, so it never runs gpg.
	fake := t.TempDir()
	writeFile(t, filepath.Join(fake, "gpg"), "#!/bin/sh\ntouch \"$MARKS/gpg\"\nexit 2\n", 0755)
	t.Setenv("PATH", fake+":"+os.Getenv("PATH"))
	t.Chdir(r.home)
	if out := mate("__complete", "apply", ""); !strings.Contains(out, ".config/app/token\n") || r.ran("gpg") {
		t.Errorf("completion = %q, ran gpg: %v", out, r.ran("gpg"))
	}
}
