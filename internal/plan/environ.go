package plan

import (
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/profile"
)

// replacedVar is an environment variable as it was before setEnv, and what setEnv made it.
type replacedVar struct {
	old    string
	wasSet bool
	new    string
}

var replacedVars = make(map[string]replacedVar)

// setEnv sets the env of the config and the profile on mate's own process, which
// everything it runs inherits. Values expand from the environment mate was started
// with, so what an earlier load in this run set is undone first.
func setEnv(cfg *config.Config, profileName string) error {
	for name, r := range replacedVars {
		// Something else set it since, such as BW_SESSION after an unlock.
		if os.Getenv(name) != r.new {
			continue
		}
		if r.wasSet {
			_ = os.Setenv(name, r.old)
		} else {
			_ = os.Unsetenv(name)
		}
	}
	clear(replacedVars)

	vars := make(map[string]string)
	maps.Copy(vars, cfg.Env)
	if p := profile.Resolve(cfg, profileName); p != nil {
		maps.Copy(vars, p.Env)
	}
	// All of them before the first is set, so that one cannot refer to another.
	for name, value := range vars {
		vars[name] = expandEnvValue(value)
	}
	for name, value := range vars {
		old, wasSet := os.LookupEnv(name)
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("setting env %q: %w", name, err)
		}
		replacedVars[name] = replacedVar{old: old, wasSet: wasSet, new: value}
	}
	return nil
}

// expandEnvValue expands $VAR, ${VAR} and $$ (a literal $), and ~ at the start and
// after each colon. Config.Validate has rejected any ${...} that holds a colon.
func expandEnvValue(value string) string {
	home, _ := os.UserHomeDir()
	lookup := func(name string) string {
		if name == "$" {
			return "$"
		}
		return os.Getenv(name)
	}
	parts := strings.Split(value, ":")
	for i, part := range parts {
		prefix := ""
		if part == "~" || strings.HasPrefix(part, "~/") {
			prefix, part = home, part[1:]
		}
		parts[i] = prefix + os.Expand(part, lookup)
	}
	return strings.Join(parts, ":")
}
