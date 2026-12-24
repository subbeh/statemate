package packages

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCargoManager(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$@" >> "` + log + `"
if [ "$1 $2" = "install --list" ]; then
	printf 'local-tool v0.1.0 (/home/me/my src/local-tool):\n    local-tool\nripgrep v14.1.0:\n    rg\n'
fi
`
	if err := os.WriteFile(filepath.Join(dir, "cargo"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	m := NewCargoManager()

	installed, err := m.ListInstalled()
	if err != nil {
		t.Fatal(err)
	}
	want := []Package{{Name: "local-tool", Version: "0.1.0"}, {Name: "ripgrep", Version: "14.1.0"}}
	if !reflect.DeepEqual(installed, want) {
		t.Errorf("ListInstalled() = %v, want %v", installed, want)
	}

	// rg is an executable of ripgrep, not a package.
	queried, err := m.QueryInstalled([]string{"ripgrep", "rg"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Package{{Name: "ripgrep", Version: "14.1.0"}}; !reflect.DeepEqual(queried, want) {
		t.Errorf("QueryInstalled() = %v, want %v", queried, want)
	}

	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if err := m.Install([]string{"ripgrep", "bat"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Uninstall([]string{"ripgrep", "bat"}); err != nil {
		t.Fatal(err)
	}
	// Without a package, cargo install would build the current directory's crate.
	if err := m.Install(nil); err != nil {
		t.Fatal(err)
	}
	wantCalls := []string{"install ripgrep bat", "uninstall ripgrep bat"}
	if got := calls(t, log); !reflect.DeepEqual(got, wantCalls) {
		t.Errorf("calls = %q, want %q", got, wantCalls)
	}
}
