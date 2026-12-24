package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// A manager that cannot tell what is installed is named and skipped. The others
// go on, and only the command that is about packages fails.
func TestPackages_FailingManagerIsSkipped(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\npackages: [foo: pacman, ruff: uv]\n")
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "pacman"), "#!/bin/sh\nexit 1\n", 0755)
	writeFile(t, filepath.Join(bin, "sudo"), "#!/bin/sh\necho \"$*\" >> \"$MARKS/sudo\"\n", 0755)
	writeFile(t, filepath.Join(bin, "uv"), "#!/bin/sh\necho broken >&2\nexit 2\n", 0755)
	var err error
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")

	installs := func() int {
		out, _ := os.ReadFile(filepath.Join(r.marks, "sudo"))
		return strings.Count(string(out), "pacman -S --noconfirm foo\n")
	}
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
	out = output(t, func() {
		err = r.command(t, "", func(cmd *cobra.Command) error { return runPackagesApply(cmd, nil) })
	})
	if err == nil || !strings.Contains(err.Error(), "uv") || !strings.Contains(out, warning) || installs() != 2 {
		t.Errorf("mate packages apply: err %v, %d installs\n%s", err, installs(), out)
	}
}
