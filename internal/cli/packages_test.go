package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/packages"
	"github.com/subbeh/statemate/internal/scripts"
)

// fakeManagers replaces PATH with a pacman, sudo and uv that log what they would
// install or remove. The real PATH must stay out: a test that prunes would remove
// packages from the machine it runs on. With $MARKS/pacman-fails, pacman does nothing but fail. Its
// only installed package is one that nothing declares, extra.
func fakeManagers(t *testing.T, r *hookRepo) (bin string) {
	t.Helper()
	bin = t.TempDir()
	writeFile(t, filepath.Join(bin, "pacman"), "#!/bin/sh\ncase \"$*\" in -Q | -Qen) echo 'extra 1.0' ;; *) exit 1 ;; esac\n", 0755)
	writeFile(t, filepath.Join(bin, "sudo"), "#!/bin/sh\necho \"$*\" >> \"$MARKS/packages\"\n[ ! -e \"$MARKS/pacman-fails\" ]\n", 0755)
	writeFile(t, filepath.Join(bin, "uv"), "#!/bin/sh\n[ \"$2\" = list ] || echo \"uv $*\" >> \"$MARKS/packages\"\n", 0755)
	for _, tool := range []string{"sh", "touch"} { // for the hooks and scripts
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	for _, m := range packages.GetAvailableManagersWithHelper("") {
		if m.Name() != "pacman" && m.Name() != "uv" {
			t.Fatalf("the real %s is reachable", m.Name())
		}
	}
	return bin
}

func (r *hookRepo) packageCalls(t *testing.T) string {
	t.Helper()
	out, err := os.ReadFile(filepath.Join(r.marks, "packages"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(out)
}

func (r *hookRepo) packagesApply(t *testing.T) error {
	t.Helper()
	return r.command(t, "", func(cmd *cobra.Command) error { return runPackagesApply(cmd, nil) })
}

// answerPrompts types the keys, one per line, or takes the terminal away when
// there are none.
func answerPrompts(t *testing.T, keys string) {
	t.Helper()
	orig := scripts.IsInteractive
	scripts.IsInteractive = func() bool { return keys != "" }
	t.Cleanup(func() { scripts.IsInteractive = orig })
	withStdin(t, keys)
}

// --short is polled by status bars and prints no packages, so it asks no manager.
func TestStatusShort_RunsNoPackageManager(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\npackages: [foo: pacman]\n")
	bin := fakeManagers(t, r)
	writeFile(t, filepath.Join(bin, "pacman"), "#!/bin/sh\ntouch \"$MARKS/queried\"\n", 0755)

	runStatusOutput(t, "--short")
	if r.ran("queried") {
		t.Error("status --short ran pacman")
	}
	if out := runStatusOutput(t); !r.ran("queried") || !strings.Contains(out, "foo") {
		t.Errorf("status should report the missing package, got %q", out)
	}
}

// npm is only on the PATH that the profile sets, and it, a script and a hook all run
// with the profile's env.
func TestApply_ProfileEnv(t *testing.T) {
	r := newHookRepo(t, `sources: [app]
profile: devbox
packages: [foo: npm]
profiles:
  devbox:
    env:
      NPM_CONFIG_PREFIX: ~/.local/share/npm
      PATH: ~/.local/bin:~/.local/share/npm/bin:$PATH
hooks:
  env:
    match: "*.conf"
    do:
      - run: echo "$NPM_CONFIG_PREFIX $PATH" > "$MARKS/hook"
`)
	bin := fakeManagers(t, r)
	t.Setenv("NPM_CONFIG_PREFIX", "/from/the/shell")
	writeFile(t, filepath.Join(r.home, ".local/bin/npm"), "#!/bin/sh\nif [ \"$1\" = ls ]; then echo '{}'; else echo \"$NPM_CONFIG_PREFIX $PATH\" > \"$MARKS/npm\"; fi\n", 0755)
	writeFile(t, filepath.Join(r.dir, ".matescripts", "env.sh#always"), "#!/bin/sh\necho \"$NPM_CONFIG_PREFIX $PATH\" > \"$MARKS/script\"\n", 0755)

	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(r.home, ".local/share/npm")
	want := prefix + " " + filepath.Join(r.home, ".local/bin") + ":" + prefix + "/bin:" + bin + "\n"
	for _, name := range []string{"npm", "script", "hook"} {
		if got, _ := os.ReadFile(filepath.Join(r.marks, name)); string(got) != want {
			t.Errorf("%s ran with %q, want %q", name, got, want)
		}
	}
}

// A failed install names its manager and does not keep the others from theirs, but
// hooks and scripts, which may need the package, wait for the next apply.
func TestPackages_FailedInstall(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\npackages: [foo: pacman, ruff: uv]\n")
	fakeManagers(t, r)
	writeFile(t, filepath.Join(r.marks, "pacman-fails"), "", 0644)

	err := r.apply(t, nil, "")
	if err == nil || !strings.Contains(err.Error(), "could not install pacman package foo") {
		t.Errorf("mate apply: %v", err)
	}
	if got := r.packageCalls(t); got != "pacman -S --noconfirm foo\nuv tool install ruff\n" {
		t.Errorf("package commands: %q", got)
	}
	if r.ran("app-own") || r.ran("lifecycle") || pendingHookNames(t) != "app/own" {
		t.Errorf("hooks and #after scripts should wait, pending: %q", pendingHookNames(t))
	}
}

// Only an explicit yes, or -y, removes a package.
func TestPackagesApply_Prune(t *testing.T) {
	const install, remove = "pacman -S --noconfirm foo\n", "pacman -R --noconfirm extra\n"
	for _, tc := range []struct {
		name, keys string
		yes, fails bool
		want       string
		wantErr    string
	}{
		{name: "Enter", keys: "\n\n", want: install},
		{name: "all is for installs", keys: "a\n\n", want: install},
		{name: "remove only", keys: "n\ny\n", want: remove},
		{name: "quit", keys: "q\ny\n", wantErr: "aborted by user"},
		{name: "failed install", keys: "y\ny\n", fails: true, want: install, wantErr: "could not install"},
		{name: "-y", yes: true, want: install + remove},
		{name: "no terminal", wantErr: "use -y to go ahead with:\n  - pacman package foo\n  - remove pacman package extra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\npackages: [foo: pacman]\n")
			fakeManagers(t, r)
			if tc.fails {
				writeFile(t, filepath.Join(r.marks, "pacman-fails"), "", 0644)
			}
			answerPrompts(t, tc.keys)
			packagesPrune, packagesAutoConfirm = true, tc.yes
			t.Cleanup(func() { packagesPrune, packagesAutoConfirm = false, false })

			err := r.packagesApply(t)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("got error %v, want %q", err, tc.wantErr)
			}
			if got := r.packageCalls(t); got != tc.want {
				t.Errorf("package commands: %q, want %q", got, tc.want)
			}
		})
	}
}

// A manager that cannot tell what is installed is named and skipped. The others
// go on, and only the command that is about packages fails.
func TestPackages_FailingManagerIsSkipped(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\npackages: [foo: pacman, ruff: uv]\n")
	bin := fakeManagers(t, r)
	writeFile(t, filepath.Join(bin, "uv"), "#!/bin/sh\necho broken >&2\nexit 2\n", 0755)
	var err error

	installs := func() int { return strings.Count(r.packageCalls(t), "pacman -S --noconfirm foo\n") }
	const warning = "skipping uv packages: uv tool list: exit status 2: broken"

	out := output(t, func() { err = r.apply(t, nil, "") })
	if err != nil || !strings.Contains(out, warning) || installs() != 1 || !r.ran("app-own") {
		t.Errorf("mate apply: err %v, %d installs\n%s", err, installs(), out)
	}
	if out := runStatusOutput(t); !strings.Contains(out, "pacman: foo") || strings.Contains(out, "ruff") {
		t.Errorf("mate status should list only what is known to be missing:\n%s", out)
	}

	packagesAutoConfirm = true
	t.Cleanup(func() { packagesAutoConfirm = false })
	out = output(t, func() { err = r.packagesApply(t) })
	if err == nil || !strings.Contains(err.Error(), "uv") || !strings.Contains(out, warning) || installs() != 2 {
		t.Errorf("mate packages apply: err %v, %d installs\n%s", err, installs(), out)
	}
}
