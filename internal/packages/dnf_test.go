package packages

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/subbeh/statemate/internal/config"
)

// fakeDnf puts a stub dnf, rpm and sudo on an otherwise empty PATH. sudo logs
// its arguments, one call per line, to the returned file.
func fakeDnf(t *testing.T) (log string) {
	t.Helper()
	log = filepath.Join(t.TempDir(), "calls")
	fakeBins(t, map[string]string{
		"dnf":  "exit 1", // only ever run through sudo
		"sudo": `echo "$@" >> "` + log + `"`,
		"rpm": `curl() { printf 'curl\tx86_64\t8.21.0-8.fc45\tA utility for getting files\n'; }
case "$1 $2 $5" in
"-qa --qf ")
	curl
	printf 'glibc\ti686\t2.44-3.fc45\tThe GNU libc libraries\n' ;;
"-q --whatprovides webclient") curl ;;
*) echo "no package provides $5"; exit 1 ;;
esac`,
	})
	return log
}

func TestDnfManager(t *testing.T) {
	log := fakeDnf(t)
	m := NewDnfManager()
	if !m.IsAvailable() {
		t.Fatal("dnf on PATH should be available")
	}

	names := []string{"curl", "webclient", "glibc.i686", "missing"}
	queried, err := m.QueryInstalled(names)
	if err != nil {
		t.Fatal(err)
	}
	want := []Package{
		{Name: "curl", Version: "8.21.0-8.fc45", Description: "A utility for getting files"},
		{Name: "webclient", InstalledAs: "curl", Version: "8.21.0-8.fc45", Description: "A utility for getting files"},
		{Name: "glibc.i686", Version: "2.44-3.fc45", Description: "The GNU libc libraries"},
	}
	if !reflect.DeepEqual(queried, want) {
		t.Errorf("QueryInstalled() = %+v, want %+v", queried, want)
	}

	descs, err := m.Describe(names)
	if err != nil {
		t.Fatal(err)
	}
	if desc, _ := descs.Lookup("curl"); desc != "A utility for getting files" {
		t.Errorf("description of curl = %q", desc)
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
	wantCalls := []string{"dnf install -y tmux fd-find", "dnf remove -y tmux"}
	if got := calls(t, log); !reflect.DeepEqual(got, wantCalls) {
		t.Errorf("calls = %q, want %q", got, wantCalls)
	}
}

// Without brew, pacman and apt, a bare name goes to dnf. Its installed packages
// are never extras, so --prune has none to remove.
func TestComputeSync_Dnf(t *testing.T) {
	fakeDnf(t)
	cfg := &config.Config{Packages: config.PackageList{{Name: "webclient"}, {Name: "tmux"}}}
	results, err := ComputeSync(cfg, "", nil, WithExtras(true))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Manager != "dnf" || results[0].Err != nil {
		t.Fatalf("results = %+v, want only dnf", results)
	}
	if got := results[0].Missing(); !reflect.DeepEqual(got, []string{"tmux"}) {
		t.Errorf("missing = %v, want tmux", got)
	}
	if got := results[0].Extra(); len(got) != 0 {
		t.Errorf("extra = %v, want none", got)
	}
}
