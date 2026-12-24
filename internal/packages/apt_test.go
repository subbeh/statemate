package packages

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/subbeh/statemate/internal/config"
)

// fakeApt puts a stub apt-get, dpkg-query and sudo on an otherwise empty PATH.
// sudo logs its arguments, one call per line, to the returned file.
func fakeApt(t *testing.T) (log string) {
	t.Helper()
	log = filepath.Join(t.TempDir(), "calls")
	fakeBins(t, map[string]string{
		"apt-get": "exit 1", // only ever run through sudo
		"sudo":    `echo "$@" >> "` + log + `"`,
		"dpkg-query": `printf '%s\t%s\t%s\t%s\t%s\t%s\n' \
	installed ripgrep amd64 14.1.1-1 'Recursively searches directories' '' \
	config-files tmux amd64 3.5a-3 'terminal multiplexer' 'tmux-provide' \
	installed libssl3t64 amd64 3.5.9-1 'Secure Sockets Layer toolkit' 'libssl3-compat, libssl3 (= 3.5.9-1)' \
	installed libc6 i386 2.41-12 'GNU C Library' ''`,
	})
	return log
}

func TestAptManager(t *testing.T) {
	log := fakeApt(t)
	m := NewAptManager()
	if !m.IsAvailable() {
		t.Fatal("apt-get on PATH should be available")
	}

	// tmux is removed with its config files left; libssl3 is a provide.
	names := []string{"ripgrep", "tmux", "tmux-provide", "libssl3", "libc6:i386", "missing"}
	queried, err := m.QueryInstalled(names)
	if err != nil {
		t.Fatal(err)
	}
	want := []Package{
		{Name: "ripgrep", Version: "14.1.1-1", Description: "Recursively searches directories"},
		{Name: "libssl3", InstalledAs: "libssl3t64", Version: "3.5.9-1", Description: "Secure Sockets Layer toolkit"},
		{Name: "libc6:i386", Version: "2.41-12", Description: "GNU C Library"},
	}
	if !reflect.DeepEqual(queried, want) {
		t.Errorf("QueryInstalled() = %+v, want %+v", queried, want)
	}

	descs, err := m.Describe(names)
	if err != nil {
		t.Fatal(err)
	}
	if desc, _ := descs.Lookup("ripgrep"); desc != "Recursively searches directories" {
		t.Errorf("description of ripgrep = %q", desc)
	}
	if _, resolved := descs.Lookup("missing"); !resolved {
		t.Error("a package that is not installed must not be reported unknown")
	}

	if err := m.Install([]string{"tmux", "fd-find"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Uninstall([]string{"tmux"}); err != nil {
		t.Fatal(err)
	}
	wantCalls := []string{"apt-get update", "apt-get install -y tmux fd-find", "apt-get remove -y tmux"}
	if got := calls(t, log); !reflect.DeepEqual(got, wantCalls) {
		t.Errorf("calls = %q, want %q", got, wantCalls)
	}
}

// Without brew and pacman, a bare name goes to apt. Its installed packages are
// never extras, so --prune has none to remove.
func TestComputeSync_Apt(t *testing.T) {
	fakeApt(t)
	cfg := &config.Config{Packages: config.PackageList{{Name: "ripgrep"}, {Name: "tmux"}}}
	results, err := ComputeSync(cfg, "", nil, WithExtras(true))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Manager != "apt" || results[0].Err != nil {
		t.Fatalf("results = %+v, want only apt", results)
	}
	if got := results[0].Missing(); !reflect.DeepEqual(got, []string{"tmux"}) {
		t.Errorf("missing = %v, want tmux", got)
	}
	if got := results[0].Extra(); len(got) != 0 {
		t.Errorf("extra = %v, want none", got)
	}
}
