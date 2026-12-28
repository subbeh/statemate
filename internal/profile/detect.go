package profile

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/util"
)

// How a profile was chosen, as reported by DetectWithSource.
const (
	SourceConfig   = "config file (profile field)"
	SourceEnv      = "STATEMATE_PROFILE environment variable"
	SourceDetected = "auto-detected"
)

func Detect(cfg *config.Config) string {
	name, _ := DetectWithSource(cfg)
	return name
}

// DetectWithSource is Detect, also returning how the profile was chosen (one
// of the Source constants, or "" when none matched). `mate profile` reports it,
// and must go through the same precedence as every other command.
func DetectWithSource(cfg *config.Config) (string, string) {
	name, source := detect(cfg)
	slog.Debug("profile", "name", name, "source", source)
	return name, source
}

func detect(cfg *config.Config) (string, string) {
	if cfg.Profile != "" {
		return cfg.Profile, SourceConfig
	}

	if p := os.Getenv("STATEMATE_PROFILE"); p != "" {
		return p, SourceEnv
	}

	if cfg.Profiles == nil {
		return "", ""
	}

	hostname, _ := os.Hostname()
	username := os.Getenv("USER")
	if username == "" {
		username = os.Getenv("USERNAME")
	}

	// Sort profiles: children before parents (more specific first), then alphabetically
	names := sortByInheritanceDepth(cfg)

	for _, name := range names {
		profile := cfg.Profiles[name]
		if profile == nil || profile.Detection == nil {
			continue
		}
		if matches(profile.Detection, hostname, username) {
			return name, SourceDetected
		}
	}

	return "", ""
}

func matches(d *config.Detection, hostname, username string) bool {
	mode := d.Mode
	if mode == "" {
		mode = "or"
	}

	var results []bool

	if d.Hostname != nil {
		results = append(results, matchPattern(d.Hostname, hostname))
	}

	if d.User != nil {
		results = append(results, matchPattern(d.User, username))
	}

	if d.OS != "" {
		results = append(results, runtime.GOOS == d.OS)
	}

	if d.Arch != "" {
		results = append(results, runtime.GOARCH == d.Arch)
	}

	if d.Command != "" {
		results = append(results, runCommand(d.Command))
	}

	if len(results) == 0 {
		return false
	}

	if mode == "and" {
		for _, r := range results {
			if !r {
				return false
			}
		}
		return true
	}

	for _, r := range results {
		if r {
			return true
		}
	}
	return false
}

func matchPattern(pattern any, value string) bool {
	switch p := pattern.(type) {
	case string:
		return matchGlob(p, value)
	case []any:
		for _, pat := range p {
			if s, ok := pat.(string); ok && matchGlob(s, value) {
				return true
			}
		}
	case []string:
		for _, pat := range p {
			if matchGlob(pat, value) {
				return true
			}
		}
	}
	return false
}

func matchGlob(pattern, value string) bool {
	if !strings.Contains(pattern, "*") {
		return pattern == value
	}

	matched, err := filepath.Match(pattern, value)
	if err != nil {
		return false
	}
	return matched
}

func runCommand(command string) bool {
	if strings.HasPrefix(command, "~/") {
		home, _ := os.UserHomeDir()
		command = filepath.Join(home, command[2:])
	}

	cmd := util.Command("sh", "-c", command)
	err := cmd.Run()
	return err == nil
}

func ResolveSources(cfg *config.Config, profileName string) []string {
	if profileName == "" || cfg.Profiles == nil {
		return dedupeSources(cfg.Sources)
	}

	profile := cfg.Profiles[profileName]
	if profile == nil {
		return dedupeSources(cfg.Sources)
	}

	sources := make([]string, len(cfg.Sources))
	copy(sources, cfg.Sources)

	chain := InheritanceChain(cfg, profileName)

	for _, pName := range chain {
		p := cfg.Profiles[pName]
		if p != nil && len(p.Sources) > 0 {
			sources = append(sources, p.Sources...)
		}
	}

	return dedupeSources(sources)
}

// dedupeSources drops repeated names, keeping first-occurrence order. Naming a
// source both globally and under a profile is a reasonable way to say "always,
// and explicitly here too", but scanning it twice reports every file in it as
// conflicting with itself and offers its scripts twice.
func dedupeSources(sources []string) []string {
	seen := make(map[string]bool, len(sources))
	unique := make([]string, 0, len(sources))

	for _, s := range sources {
		if seen[s] {
			continue
		}
		seen[s] = true
		unique = append(unique, s)
	}

	return unique
}

// InheritanceChain returns the profile's ancestors followed by the profile
// itself, in the order they apply: parents left to right, each after its own
// ancestors and only once (e.g. ["macos", "work"] for "work" extending "macos").
func InheritanceChain(cfg *config.Config, profileName string) []string {
	var chain []string
	seen := make(map[string]bool)

	var visit func(name string)
	visit = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		if p := cfg.Profiles[name]; p != nil {
			for _, parent := range p.Extends {
				visit(parent)
			}
		}
		chain = append(chain, name)
	}
	visit(profileName)

	return chain
}

// inheritanceDepth is the length of the longest path up from the profile.
func inheritanceDepth(cfg *config.Config, profileName string) int {
	depths := make(map[string]int)
	// Ancestors come first in the chain, so a parent's depth is already known.
	for _, name := range InheritanceChain(cfg, profileName) {
		if p := cfg.Profiles[name]; p != nil {
			for _, parent := range p.Extends {
				depths[name] = max(depths[name], depths[parent]+1)
			}
		}
	}
	return depths[profileName]
}

func sortByInheritanceDepth(cfg *config.Config) []string {
	type profileDepth struct {
		name  string
		depth int
	}

	var profiles []profileDepth
	for name := range cfg.Profiles {
		profiles = append(profiles, profileDepth{name, inheritanceDepth(cfg, name)})
	}

	// Sort by depth descending (deepest first), then alphabetically
	sort.Slice(profiles, func(i, j int) bool {
		if profiles[i].depth != profiles[j].depth {
			return profiles[i].depth > profiles[j].depth
		}
		return profiles[i].name < profiles[j].name
	})

	names := make([]string, len(profiles))
	for i, p := range profiles {
		names[i] = p.name
	}
	return names
}

func AllSources(cfg *config.Config) []string {
	seen := make(map[string]bool)
	var sources []string

	for _, s := range cfg.Sources {
		if !seen[s] {
			seen[s] = true
			sources = append(sources, s)
		}
	}

	if cfg.Profiles != nil {
		for _, p := range cfg.Profiles {
			if p == nil {
				continue
			}
			for _, s := range p.Sources {
				if !seen[s] {
					seen[s] = true
					sources = append(sources, s)
				}
			}
		}
	}

	return sources
}
