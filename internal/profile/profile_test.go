package profile

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/subbeh/statemate/internal/config"
)

func TestDetectFromEnv(t *testing.T) {
	_ = os.Setenv("STATEMATE_PROFILE", "test-profile")
	defer func() { _ = os.Unsetenv("STATEMATE_PROFILE") }()

	cfg := &config.Config{}
	got := Detect(cfg)
	if got != "test-profile" {
		t.Errorf("expected test-profile, got %q", got)
	}
}

func TestDetectFromConfig(t *testing.T) {
	cfg := &config.Config{
		Profile: "configured-profile",
	}
	got := Detect(cfg)
	if got != "configured-profile" {
		t.Errorf("expected configured-profile, got %q", got)
	}
}

func TestDetectByOS(t *testing.T) {
	cfg := &config.Config{
		Profiles: map[string]*config.Profile{
			"mac": {
				Detection: &config.Detection{
					OS: "darwin",
				},
			},
			"linux": {
				Detection: &config.Detection{
					OS: "linux",
				},
			},
		},
	}

	got := Detect(cfg)
	if runtime.GOOS == "darwin" && got != "mac" {
		t.Errorf("on darwin, expected mac, got %q", got)
	}
	if runtime.GOOS == "linux" && got != "linux" {
		t.Errorf("on linux, expected linux, got %q", got)
	}
}

func TestDetectByHostname(t *testing.T) {
	hostname, _ := os.Hostname()

	cfg := &config.Config{
		Profiles: map[string]*config.Profile{
			"current": {
				Detection: &config.Detection{
					Hostname: hostname,
				},
			},
			"other": {
				Detection: &config.Detection{
					Hostname: "nonexistent-host-12345",
				},
			},
		},
	}

	got := Detect(cfg)
	if got != "current" {
		t.Errorf("expected current, got %q", got)
	}
}

func TestDetectByHostnamePattern(t *testing.T) {
	hostname, _ := os.Hostname()
	if len(hostname) < 2 {
		t.Skip("hostname too short for pattern test")
	}

	pattern := hostname[:2] + "*"

	cfg := &config.Config{
		Profiles: map[string]*config.Profile{
			"matched": {
				Detection: &config.Detection{
					Hostname: pattern,
				},
			},
		},
	}

	got := Detect(cfg)
	if got != "matched" {
		t.Errorf("expected matched, got %q", got)
	}
}

func TestDetectModeAnd(t *testing.T) {
	cfg := &config.Config{
		Profiles: map[string]*config.Profile{
			"specific": {
				Detection: &config.Detection{
					Mode: "and",
					OS:   runtime.GOOS,
					Arch: "nonexistent-arch",
				},
			},
		},
	}

	got := Detect(cfg)
	if got != "" {
		t.Errorf("expected no match with AND mode, got %q", got)
	}
}

func TestResolveInheritance(t *testing.T) {
	cfg := &config.Config{
		Profiles: map[string]*config.Profile{
			"base": {
				Packages: config.PackageList{{Name: "git"}, {Name: "neovim"}},
				Variables: map[string]any{
					"editor": "vim",
				},
			},
			"work": {
				Extends: config.StringList{"base"},
				Packages: config.PackageList{{Name: "slack"}},
				Variables: map[string]any{
					"editor": "nvim",
					"proxy":  "http://proxy:8080",
				},
			},
		},
	}

	resolved := Resolve(cfg, "work")
	if resolved == nil {
		t.Fatal("Resolve returned nil")
	}

	var names []string
	for _, p := range resolved.Packages {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "git,neovim,slack" {
		t.Errorf("expected packages git, neovim, slack, got %v", names)
	}

	if resolved.Variables["editor"] != "nvim" {
		t.Errorf("expected editor=nvim (child override), got %v", resolved.Variables["editor"])
	}

	if resolved.Variables["proxy"] != "http://proxy:8080" {
		t.Errorf("expected proxy from work profile, got %v", resolved.Variables["proxy"])
	}
}

func TestResolveChainedInheritance(t *testing.T) {
	cfg := &config.Config{
		Profiles: map[string]*config.Profile{
			"base": {
				Packages: config.PackageList{{Name: "git"}},
			},
			"dev": {
				Extends: config.StringList{"base"},
				Packages: config.PackageList{{Name: "neovim"}},
			},
			"work-dev": {
				Extends: config.StringList{"dev"},
				Packages: config.PackageList{{Name: "slack"}},
			},
		},
	}

	resolved := Resolve(cfg, "work-dev")
	if resolved == nil {
		t.Fatal("Resolve returned nil")
	}

	if len(resolved.Packages) != 3 {
		t.Errorf("expected 3 packages from chain, got %v", resolved.Packages)
	}
}

func TestResolveNonexistent(t *testing.T) {
	cfg := &config.Config{
		Profiles: map[string]*config.Profile{},
	}

	resolved := Resolve(cfg, "nonexistent")
	if resolved != nil {
		t.Error("expected nil for nonexistent profile")
	}
}

func TestMatchPattern(t *testing.T) {
	tests := []struct {
		pattern string
		value   string
		want    bool
	}{
		{"exact", "exact", true},
		{"exact", "different", false},
		{"work-*", "work-laptop", true},
		{"work-*", "personal-laptop", false},
		{"*-laptop", "work-laptop", true},
		{"*", "anything", true},
	}

	for _, tt := range tests {
		t.Run(tt.pattern+"_"+tt.value, func(t *testing.T) {
			got := matchPattern(tt.pattern, tt.value)
			if got != tt.want {
				t.Errorf("matchPattern(%q, %q) = %v, want %v", tt.pattern, tt.value, got, tt.want)
			}
		})
	}
}

// A source named both globally and by the active profile was returned twice, so
// every file in it was scanned twice -- reported as conflicting with itself, and
// listed twice in status, with its scripts offered twice.
func TestResolveSourcesDedupes(t *testing.T) {
	cfg := &config.Config{
		Sources: []string{"core", "syncthing", "zsh"},
		Profiles: map[string]*config.Profile{
			"linux": {},
			"personal": {
				Extends: config.StringList{"linux"},
				Sources: []string{"arch", "syncthing"},
			},
		},
	}

	sources := ResolveSources(cfg, "personal")

	counts := make(map[string]int)
	for _, s := range sources {
		counts[s]++
	}
	if counts["syncthing"] != 1 {
		t.Errorf("expected syncthing once, got %d: %v", counts["syncthing"], sources)
	}

	// Dropping the duplicate must not drop the source itself, nor reorder the
	// entries that were already unique.
	want := []string{"core", "syncthing", "zsh", "arch"}
	if len(sources) != len(want) {
		t.Fatalf("expected %v, got %v", want, sources)
	}
	for i, s := range want {
		if sources[i] != s {
			t.Errorf("index %d: expected %q, got %q (full: %v)", i, s, sources[i], sources)
		}
	}
}

func TestResolveSourcesDedupesGlobalList(t *testing.T) {
	cfg := &config.Config{Sources: []string{"core", "zsh", "core"}}

	sources := ResolveSources(cfg, "")

	want := []string{"core", "zsh"}
	if len(sources) != len(want) || sources[0] != want[0] || sources[1] != want[1] {
		t.Errorf("expected %v, got %v", want, sources)
	}
}

// Parents apply left to right, each after its own ancestors, and an ancestor
// they share counts once.
func TestMultipleParents(t *testing.T) {
	cfg := &config.Config{Profiles: map[string]*config.Profile{
		"base":        {Sources: []string{"core"}, Variables: map[string]any{"a": "base", "b": "base", "c": "base", "d": "base"}},
		"workstation": {Extends: config.StringList{"base"}, Sources: []string{"kitty"}, Variables: map[string]any{"b": "workstation", "c": "workstation", "d": "workstation"}},
		"linux":       {Extends: config.StringList{"base"}, Sources: []string{"systemd"}, Variables: map[string]any{"c": "linux", "d": "linux"}},
		"personal":    {Extends: config.StringList{"workstation", "linux"}, Sources: []string{"arch"}, Variables: map[string]any{"d": "personal"}},
	}}

	if got, want := InheritanceChain(cfg, "personal"), []string{"base", "workstation", "linux", "personal"}; !slices.Equal(got, want) {
		t.Errorf("chain = %v, want %v", got, want)
	}
	if got, want := ResolveSources(cfg, "personal"), []string{"core", "kitty", "systemd", "arch"}; !slices.Equal(got, want) {
		t.Errorf("sources = %v, want %v", got, want)
	}
	vars := Resolve(cfg, "personal").Variables
	for name, want := range map[string]string{"a": "base", "b": "workstation", "c": "linux", "d": "personal"} {
		if vars[name] != want {
			t.Errorf("variable %s = %v, want %s", name, vars[name], want)
		}
	}
}

// Depth is the longest path up, whichever parent it goes through.
func TestDetectionOrderMultipleParents(t *testing.T) {
	cfg := &config.Config{Profiles: map[string]*config.Profile{
		"workstation": {},
		"linux":       {},
		"dev":         {Extends: config.StringList{"linux"}},
		"personal":    {Extends: config.StringList{"workstation", "linux"}},
		"a-laptop":    {Extends: config.StringList{"workstation"}},
		"z-deep":      {Extends: config.StringList{"workstation", "dev"}},
	}}

	want := []string{"z-deep", "a-laptop", "dev", "personal", "linux", "workstation"}
	if got := sortByInheritanceDepth(cfg); !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestInheritanceCycleEnds(t *testing.T) {
	cfg := &config.Config{Profiles: map[string]*config.Profile{
		"a": {Extends: config.StringList{"b", "a"}},
		"b": {Extends: config.StringList{"a"}},
	}}

	if got, want := InheritanceChain(cfg, "a"), []string{"b", "a"}; !slices.Equal(got, want) {
		t.Errorf("chain = %v, want %v", got, want)
	}
	sortByInheritanceDepth(cfg)
}
