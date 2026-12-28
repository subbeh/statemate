package profile

import (
	"slices"

	"github.com/subbeh/statemate/internal/config"
)

func Resolve(cfg *config.Config, profileName string) *config.Profile {
	if profileName == "" {
		return nil
	}

	profile, ok := cfg.Profiles[profileName]
	if !ok {
		return nil
	}

	if len(profile.Extends) == 0 {
		return profile
	}

	resolved := &config.Profile{
		Detection: profile.Detection,
		Variables: make(map[string]any),
		Env:       make(map[string]string),
	}

	for _, name := range InheritanceChain(cfg, profileName) {
		p := cfg.Profiles[name]
		if p == nil {
			continue
		}
		if p.Packages != nil {
			resolved.Packages = slices.Concat(resolved.Packages, p.Packages)
		}
		for k, v := range p.Variables {
			resolved.Variables[k] = v
		}
		for k, v := range p.Env {
			resolved.Env[k] = v
		}
	}

	return resolved
}
