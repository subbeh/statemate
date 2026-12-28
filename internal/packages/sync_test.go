package packages

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/template"
)

// fakeManager records whether the expensive full-inventory call was made.
//
// installed holds names as `brew leaves` reports them, which is fully qualified
// for a tap formula. queryReportsBare models the asymmetry that caused the tap
// bug: `brew list --formula` (without --full-name) prints the bare name, so a
// package declared by its qualified name never matched.
type fakeManager struct {
	installed        []Package
	listInstalledHit int
	queryReportsBare bool

	// descriptions is what Describe reports; names in descUnknown are reported as
	// not recognised by the manager at all.
	descriptions map[string]string
	descUnknown  map[string]bool
}

func (f *fakeManager) Name() string      { return "brew" }
func (f *fakeManager) IsAvailable() bool { return true }

func (f *fakeManager) ListInstalled() ([]Package, error) {
	f.listInstalledHit++
	return f.installed, nil
}

func (f *fakeManager) QueryInstalled(pkgs []string) ([]Package, error) {
	// Mirror the real BrewManager, which matches a declared name against both the
	// qualified and unqualified spellings.
	names := make([]string, 0, len(f.installed))
	for _, inst := range f.installed {
		name := inst.Name
		if f.queryReportsBare {
			name = unqualifiedName(name)
		}
		names = append(names, name)
	}
	idx := newBrewIndex(names)

	var out []Package
	for _, want := range pkgs {
		if !idx.has(want) {
			continue
		}
		out = append(out, Package{Name: want})
	}
	return out, nil
}

func (f *fakeManager) Describe([]string) (Descriptions, error) {
	return Descriptions{ByName: f.descriptions, Unknown: f.descUnknown}, nil
}
func (f *fakeManager) Install([]string) error   { return nil }
func (f *fakeManager) Uninstall([]string) error { return nil }

// withFakeManager swaps in a fake for the duration of a test, so no test shells
// out to a real package manager.
func withFakeManager(t *testing.T, f *fakeManager) {
	t.Helper()
	origGet, origAvail := getManager, availableManager
	getManager = func(string, string) (Manager, error) { return f, nil }
	availableManager = func(string) []Manager { return []Manager{f} }
	t.Cleanup(func() { getManager, availableManager = origGet, origAvail })
}

// brew declares brew-only packages, so a test never depends on which manager
// this machine treats as the system one.
func brew(names ...string) config.PackageList {
	return declaredFor("brew", names...)
}

func syncConfig() *config.Config {
	return &config.Config{
		Packages: brew("git", "ripgrep"),
	}
}

// Listing every installed package is the slow half of a sync -- about a second
// for brew, which used to dominate the runtime of mate status and mate apply.
// Neither reports extras, so it must not happen unless asked for.
func TestComputeSync_SkipsListInstalledByDefault(t *testing.T) {
	f := &fakeManager{installed: []Package{{Name: "git"}, {Name: "unrelated"}}}
	withFakeManager(t, f)

	results, err := ComputeSync(syncConfig(), "", nil)
	if err != nil {
		t.Fatal(err)
	}

	if f.listInstalledHit != 0 {
		t.Errorf("ListInstalled called %d times without WithExtras; want 0", f.listInstalledHit)
	}

	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	// Missing detection must still work -- that is what status and apply use.
	if missing := results[0].Missing(); len(missing) != 1 || missing[0] != "ripgrep" {
		t.Errorf("missing packages: got %v, want [ripgrep]", missing)
	}
	if extra := results[0].Extra(); len(extra) != 0 {
		t.Errorf("expected no extras without WithExtras, got %v", extra)
	}
	if results[0].ExtrasComputed() {
		t.Error("ExtrasComputed should be false without WithExtras")
	}
}

func TestComputeSync_WithExtrasReportsThem(t *testing.T) {
	f := &fakeManager{installed: []Package{{Name: "git"}, {Name: "unrelated"}}}
	withFakeManager(t, f)

	results, err := ComputeSync(syncConfig(), "", nil, WithExtras(true))
	if err != nil {
		t.Fatal(err)
	}

	if f.listInstalledHit != 1 {
		t.Errorf("ListInstalled called %d times with WithExtras; want 1", f.listInstalledHit)
	}

	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if extra := results[0].Extra(); len(extra) != 1 || extra[0] != "unrelated" {
		t.Errorf("extras: got %v, want [unrelated]", extra)
	}
	if !results[0].ExtrasComputed() {
		t.Error("ExtrasComputed should be true with WithExtras")
	}

	// Enabling extras must not disturb the missing/installed classification.
	if missing := results[0].Missing(); len(missing) != 1 || missing[0] != "ripgrep" {
		t.Errorf("missing packages: got %v, want [ripgrep]", missing)
	}
}

// A package declared by its fully-qualified tap name must be recognised as
// installed. brew reports such a formula bare from `brew list --formula`, so
// comparing the exact string reported it missing forever: every apply offered to
// install it, `brew install` said it was already there, and nothing converged.
func TestComputeSync_TapQualifiedPackageIsInstalled(t *testing.T) {
	// What brew leaves prints: qualified for tap formulae, bare for casks. The
	// query path reports the bare name, as `brew list --formula` does -- this
	// asymmetry is the bug.
	f := &fakeManager{
		installed: []Package{
			{Name: "hashicorp/tap/terraform"},
			{Name: "slack"},
		},
		queryReportsBare: true,
	}
	withFakeManager(t, f)

	cfg := &config.Config{Packages: brew("hashicorp/tap/terraform", "slack",)}

	results, err := ComputeSync(cfg, "", nil, WithExtras(true))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	if missing := results[0].Missing(); len(missing) != 0 {
		t.Errorf("nothing should be missing, got %v", missing)
	}
	// The same mismatch would also list the declared package as an extra.
	if extra := results[0].Extra(); len(extra) != 0 {
		t.Errorf("nothing should be extra, got %v", extra)
	}
}

// The inverse spelling: declared bare, installed from a tap.
func TestComputeSync_BareNameMatchesTapInstall(t *testing.T) {
	f := &fakeManager{installed: []Package{{Name: "hashicorp/tap/terraform"}}}
	withFakeManager(t, f)

	cfg := &config.Config{Packages: brew("terraform")}

	results, err := ComputeSync(cfg, "", nil, WithExtras(true))
	if err != nil {
		t.Fatal(err)
	}

	if missing := results[0].Missing(); len(missing) != 0 {
		t.Errorf("nothing should be missing, got %v", missing)
	}
	if extra := results[0].Extra(); len(extra) != 0 {
		t.Errorf("nothing should be extra, got %v", extra)
	}
}

// Guard the fix against over-matching: a genuinely absent package must still be
// reported missing, and a genuinely undeclared one still reported extra.
func TestComputeSync_UnrelatedPackagesStillClassified(t *testing.T) {
	f := &fakeManager{installed: []Package{
		{Name: "hashicorp/tap/terraform"},
		{Name: "some/tap/undeclared"},
	}}
	withFakeManager(t, f)

	cfg := &config.Config{Packages: brew("hashicorp/tap/terraform", "hashicorp/tap/absent",)}

	results, err := ComputeSync(cfg, "", nil, WithExtras(true))
	if err != nil {
		t.Fatal(err)
	}

	missing := results[0].Missing()
	if len(missing) != 1 || missing[0] != "hashicorp/tap/absent" {
		t.Errorf("missing: got %v, want [hashicorp/tap/absent]", missing)
	}
	extra := results[0].Extra()
	if len(extra) != 1 || extra[0] != "some/tap/undeclared" {
		t.Errorf("extra: got %v, want [some/tap/undeclared]", extra)
	}
}

// A name the manager cannot resolve has to be distinguishable from one it resolved
// but has no description for. The first is a config error worth surfacing (a typo,
// or a Linux-only package declared for every platform); the second is normal.
func TestComputeSync_VerboseMarksUnresolvableNames(t *testing.T) {
	f := &fakeManager{
		installed:    []Package{{Name: "git"}, {Name: "ripgrep"}},
		descriptions: map[string]string{"git": "Distributed revision control system", "ripgrep": ""},
		descUnknown:  map[string]bool{"man": true},
	}
	withFakeManager(t, f)

	cfg := &config.Config{Packages: brew("git", "ripgrep", "man")}
	results, err := ComputeSync(cfg, "", nil, WithVerbose(true))
	if err != nil {
		t.Fatal(err)
	}

	got := make(map[string]PackageStatus)
	for _, s := range results[0].Statuses {
		got[s.Name] = s
	}

	for _, tc := range []struct {
		name        string
		wantDesc    string
		wantUnknown bool
		why         string
	}{
		{"git", "Distributed revision control system", false, "resolved with a description"},
		{"ripgrep", "", false, "resolved, but the manager has no description"},
		{"man", "", true, "no such package"},
	} {
		s, ok := got[tc.name]
		if !ok {
			t.Errorf("%s missing from statuses", tc.name)
			continue
		}
		if s.Description != tc.wantDesc {
			t.Errorf("%s description = %q, want %q (%s)", tc.name, s.Description, tc.wantDesc, tc.why)
		}
		if s.DescriptionUnknown != tc.wantUnknown {
			t.Errorf("%s DescriptionUnknown = %v, want %v (%s)", tc.name, s.DescriptionUnknown, tc.wantUnknown, tc.why)
		}
	}
}

// Without --verbose no descriptions are looked up, so nothing may be flagged as
// unresolvable -- otherwise every package would render as <unknown>.
func TestComputeSync_NonVerboseLeavesDescriptionsUnflagged(t *testing.T) {
	f := &fakeManager{
		installed:   []Package{{Name: "git"}},
		descUnknown: map[string]bool{"man": true},
	}
	withFakeManager(t, f)

	cfg := &config.Config{Packages: brew("git", "man")}
	results, err := ComputeSync(cfg, "", nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range results[0].Statuses {
		if s.DescriptionUnknown {
			t.Errorf("%s flagged unknown without WithVerbose", s.Name)
		}
	}
}

// A profile inherits the packages of every profile it extends, as it already
// inherits their sources and variables. Each package is attributed to the
// profile that declared it, so `mate packages list` shows where it came from.
func TestComputeSync_InheritsPackagesAlongExtendsChain(t *testing.T) {
	f := &fakeManager{installed: []Package{{Name: "git"}}}
	withFakeManager(t, f)

	cfg := &config.Config{Profiles: map[string]*config.Profile{
		"base":  {Packages: brew("git")},
		"mac":   {Extends: config.StringList{"base"}, Packages: brew("ripgrep")},
		"work":  {Extends: config.StringList{"mac"}, Packages: brew("kubectl")},
		"other": {Packages: brew("unrelated")},
	}}

	results, err := ComputeSync(cfg, "work", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	got := make(map[string][]string)
	for _, s := range results[0].Statuses {
		got[s.Name] = s.Sources
	}
	for name, source := range map[string]string{
		"git":     "profile:base",
		"ripgrep": "profile:mac",
		"kubectl": "profile:work",
	} {
		if len(got[name]) != 1 || got[name][0] != source {
			t.Errorf("%s sources = %v, want [%s]", name, got[name], source)
		}
	}
	if _, ok := got["unrelated"]; ok {
		t.Error("packages of a profile outside the chain must not be included")
	}
}

// writeDirConfig creates a source directory holding the given .mate.yaml.
func writeDirConfig(t *testing.T, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tools")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".mate.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A source's .mate.yaml is a template wherever else it is read, so its packages
// must be rendered the same way. Read raw, a range loop yielded no packages and
// an interpolated name was taken literally as "{{ .Vars.editor }}".
func TestComputeSync_RendersTemplatedDirConfig(t *testing.T) {
	withFakeManager(t, &fakeManager{})

	source := writeDirConfig(t, `packages:
  - "{{ .Vars.editor }}": brew
{{- range .Vars.extras }}
  - {{ . }}: brew
{{- end }}
`)

	cfg := &config.Config{Variables: map[string]any{
		"editor": "neovim",
		"extras": []any{"ripgrep", "fd"},
	}}
	tmplCtx, err := template.NewContext(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	render := func(data []byte) ([]byte, error) { return template.Render(data, tmplCtx) }

	results, err := ComputeSync(cfg, "", []string{source}, WithDirConfigRenderer(render))
	if err != nil {
		t.Fatal(err)
	}

	got := results[0].Missing()
	if strings.Join(got, ",") != "fd,neovim,ripgrep" {
		t.Errorf("missing = %v, want [fd neovim ripgrep]", got)
	}
}

// A .mate.yaml that cannot be loaded is an error, not a source with no packages.
// Ignoring it made every package of that source vanish without a word.
func TestComputeSync_ReportsBrokenDirConfig(t *testing.T) {
	withFakeManager(t, &fakeManager{})

	source := writeDirConfig(t, "packages:\n  - git: [brew\n")

	_, err := ComputeSync(syncConfig(), "", []string{source})
	if err == nil {
		t.Fatal("expected an error for an unparseable .mate.yaml")
	}
	if !strings.Contains(err.Error(), "tools") {
		t.Errorf("error should name the source, got: %v", err)
	}
}

// Homebrew's versioned formulae (node@20, python@3.12, openssl@3) are distinct
// packages whose names contain '@'. Splitting the name there checked for and
// installed plain node instead, then reported a permanent version mismatch.
func TestComputeSync_VersionedFormulaIsItsOwnPackage(t *testing.T) {
	f := &fakeManager{installed: []Package{{Name: "node"}}}
	withFakeManager(t, f)

	cfg := &config.Config{Packages: brew("node@20")}
	results, err := ComputeSync(cfg, "", nil)
	if err != nil {
		t.Fatal(err)
	}

	if missing := results[0].Missing(); len(missing) != 1 || missing[0] != "node@20" {
		t.Errorf("missing packages: got %v, want [node@20]", missing)
	}
}

// Packages list by name, extras after the declared ones. Sorting by source first
// scattered the names of a profile that extends others.
func TestComputeSync_SortsByName(t *testing.T) {
	f := &fakeManager{installed: []Package{{Name: "zsh"}, {Name: "bat"}, {Name: "abc"}}}
	withFakeManager(t, f)

	cfg := &config.Config{
		Packages: brew("ripgrep"),
		Profiles: map[string]*config.Profile{
			"base": {Packages: brew("zsh")},
			"work": {Extends: config.StringList{"base"}, Packages: brew("awk")},
		},
	}
	results, err := ComputeSync(cfg, "work", nil, WithExtras(true))
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, s := range results[0].Statuses {
		got = append(got, s.Name)
	}
	if want := "awk ripgrep zsh abc bat"; strings.Join(got, " ") != want {
		t.Errorf("order = %v, want %s", got, want)
	}
}

// An item installs with exactly the managers it lists, each under its own name
// there; only a bare name goes to the system manager.
func TestComputeSync_ResolvesManagersPerItem(t *testing.T) {
	withFakeManager(t, &fakeManager{})

	cfg := &config.Config{Packages: config.PackageList{
		{Name: "gh", Managers: map[string]string{"brew": "gh", "pacman": "github-cli"}},
		{Name: "sudo", Managers: map[string]string{"pacman": "sudo"}},
		{Name: "tpack", Managers: map[string]string{"brew": "tpack", "aur": "tpack-bin"}},
	}}
	results, err := ComputeSync(cfg, "", nil)
	if err != nil {
		t.Fatal(err)
	}

	got := make(map[string]string)
	for _, r := range results {
		got[r.Manager] = strings.Join(r.Missing(), " ")
	}
	want := map[string]string{"brew": "gh tpack", "pacman": "github-cli sudo", "aur": "tpack-bin"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("missing per manager = %v, want %v", got, want)
	}
}

func TestComputeSync_ManagersInListedOrder(t *testing.T) {
	withFakeManager(t, &fakeManager{})
	managers := make(map[string]string)
	for _, m := range config.PackageManagers {
		managers[m] = "git"
	}
	cfg := &config.Config{Packages: config.PackageList{{Name: "git", Managers: managers}}}

	// Map order varies between runs, so one run could pass by chance.
	for range 20 {
		results, err := ComputeSync(cfg, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range results {
			got = append(got, r.Manager)
		}
		if !reflect.DeepEqual(got, config.PackageManagers) {
			t.Fatalf("managers: got %v, want %v", got, config.PackageManagers)
		}
	}
}

// A package declared by an alias, or by a name another package provides, is
// installed under a different name. --prune must not offer to remove that one.
func TestComputeSync_AliasIsNotExtra(t *testing.T) {
	prefix := t.TempDir()
	if err := os.MkdirAll(filepath.Join(prefix, "opt"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../Cellar/kubernetes-cli/1.36", filepath.Join(prefix, "opt", "kubectl")); err != nil {
		t.Fatal(err)
	}
	pacman := func(installed string) string {
		return `case "$1" in -Q | -Qm | -Qen | -Qmtt) echo "` + installed + ` 1.0" ;; esac`
	}

	for _, tc := range []struct {
		manager, declared string
		bins              map[string]string
	}{
		{"brew", "kubectl", map[string]string{"brew": `case "$1" in
--prefix) echo "` + prefix + `" ;;
list) [ "$2" = --formula ] && echo kubernetes-cli ;;
leaves) echo kubernetes-cli ;;
esac`}},
		{"pacman", "man", map[string]string{"pacman": pacman("man-db")}},
		{"aur", "tool", map[string]string{"pacman": pacman("tool-bin"), "yay": pacman("tool-bin")}},
	} {
		t.Run(tc.manager, func(t *testing.T) {
			fakeBins(t, tc.bins)
			cfg := &config.Config{Packages: declaredFor(tc.manager, tc.declared)}

			results, err := ComputeSync(cfg, "", nil, WithExtras(true))
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range results {
				if r.Manager != tc.manager {
					continue
				}
				if len(r.Missing()) != 0 || len(r.Extra()) != 0 {
					t.Errorf("missing %v, extra %v; want neither", r.Missing(), r.Extra())
				}
				return
			}
			t.Fatalf("no result for %s", tc.manager)
		})
	}
}

// fakeBins puts shell scripts with the given names on an otherwise empty PATH.
func fakeBins(t *testing.T, bins map[string]string) {
	t.Helper()
	bin := t.TempDir()
	for name, script := range bins {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

func declaredFor(manager string, names ...string) config.PackageList {
	var l config.PackageList
	for _, n := range names {
		l = append(l, config.Package{Name: n, Managers: map[string]string{manager: n}})
	}
	return l
}

// A package can move between the AUR and the official repositories. It stays the
// package that was declared, so it is neither missing nor offered for removal.
func TestComputeSync_PacmanAndAURShareADatabase(t *testing.T) {
	const pacman = `case "$*" in
-Q) printf '%s\n' 'to-repo 1.0' 'to-aur 1.0' 'mine 1.0' 'mine-bin 1.0' ;;
-Qen) printf '%s\n' 'to-repo 1.0' 'mine 1.0' ;;
-Qmtt) printf '%s\n' 'to-aur 1.0' 'mine-bin 1.0' 'mine-debug 1.0' ;;
*) exit 1 ;;
esac`
	cfg := &config.Config{Packages: append(declaredFor("aur", "to-repo"), declaredFor("pacman", "to-aur")...)}

	for _, tc := range []struct {
		name  string
		bins  map[string]string
		extra map[string][]string
	}{
		{"with a helper", map[string]string{"pacman": pacman, "yay": ""}, map[string][]string{"pacman": {"mine"}, "aur": {"mine-bin"}}},
		{"without one", map[string]string{"pacman": pacman}, map[string][]string{"pacman": {"mine"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeBins(t, tc.bins)
			results, err := ComputeSync(cfg, "", nil, WithExtras(true))
			if err != nil {
				t.Fatal(err)
			}
			extra := map[string][]string{}
			for _, r := range results {
				if r.Err != nil || len(r.Missing()) != 0 {
					t.Errorf("%s: missing %v, err %v; want neither", r.Manager, r.Missing(), r.Err)
				}
				extra[r.Manager] = r.Extra()
			}
			if !reflect.DeepEqual(extra, tc.extra) {
				t.Errorf("extras: got %v, want %v", extra, tc.extra)
			}
		})
	}
}

// Nothing may be installed or removed for a manager that cannot tell what is
// installed, and it must not take the others down with it.
func TestComputeSync_FailingManager(t *testing.T) {
	brew := func(failing string) string {
		return `case "$*" in ` + failing + `) echo "Error: locked" >&2; exit 1 ;; leaves*) echo kubernetes-cli ;; esac`
	}
	const pacman = `case "$*" in -Q | -Qen) echo "ripgrep 1.0" ;; *) exit 1 ;; esac`

	for _, tc := range []struct{ name, failing string }{
		{"formulae", `"list --formula"*`},
		{"casks", `"list --cask"*`},
		{"aliases", "--prefix"},
		{"extras", "leaves*"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// yay finds nothing, which pacman reports by failing silently.
			fakeBins(t, map[string]string{"brew": brew(tc.failing), "pacman": pacman, "yay": ""})
			cfg := &config.Config{Packages: append(declaredFor("brew", "kubectl"), declaredFor("pacman", "ripgrep")...)}
			results, err := ComputeSync(cfg, "", nil, WithExtras(true))
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 3 {
				t.Fatalf("got %d results, want brew, pacman and aur", len(results))
			}
			if r := results[0]; r.Err == nil || !strings.Contains(r.Err.Error(), "Error: locked") || len(r.Statuses) != 0 {
				t.Errorf("brew: got %v, err %v; want only an error with brew's own message", r.Statuses, r.Err)
			}
			for _, r := range results[1:] {
				if r.Err != nil || len(r.Missing()) != 0 || len(r.Extra()) != 0 {
					t.Errorf("%s: missing %v, extra %v, err %v; want none", r.Manager, r.Missing(), r.Extra(), r.Err)
				}
			}
		})
	}
}
