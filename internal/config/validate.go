package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

// gpgFingerprint leaves out names and short key IDs, which anyone can make a key for.
var gpgFingerprint = regexp.MustCompile(`^[0-9A-Fa-f]{40}([0-9A-Fa-f]{24})?$`)

// IsGPGFingerprint reports whether s is the full fingerprint of a gpg key.
func IsGPGFingerprint(s string) bool {
	return gpgFingerprint.MatchString(s)
}

func (c *Config) Validate() error {
	for _, source := range c.AbsoluteSources() {
		if _, err := os.Stat(source); os.IsNotExist(err) {
			return fmt.Errorf("source directory does not exist: %s", source)
		}
	}

	if w := c.EncryptWith; w != "" && w != "age" && w != "gpg" {
		return fmt.Errorf("encrypt_with is %q: it must be age or gpg", w)
	}
	if c.GPG != nil {
		if len(c.GPG.Recipients) == 0 {
			return fmt.Errorf("gpg has no recipients")
		}
		for _, r := range c.GPG.Recipients {
			if !IsGPGFingerprint(r) {
				return fmt.Errorf("gpg recipient %q is not a full fingerprint (see 'gpg --list-keys')", r)
			}
		}
	}

	if err := validateEnv(c.Env); err != nil {
		return err
	}

	for name, profile := range c.Profiles {
		if profile == nil {
			continue
		}
		if err := validateEnv(profile.Env); err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
		for _, parent := range profile.Extends {
			if _, ok := c.Profiles[parent]; !ok {
				return fmt.Errorf("profile %q extends unknown profile %q", name, parent)
			}
		}
		if err := validateDetection(profile.Detection); err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
	}

	if err := ValidateHooks(c.Hooks); err != nil {
		return err
	}

	return nil
}

// envRef matches $$, which is a literal $, and any ${...}, closed or not.
var (
	envRef      = regexp.MustCompile(`\$\$|\$\{[^}]*\}?`)
	plainEnvRef = regexp.MustCompile(`^\$(\$|\{[A-Za-z_][A-Za-z0-9_]*\})$`)
)

// validateEnv rejects ${...} forms that are not a plain name, and the variables mate
// itself reads before env is set. Commands that do not load the config would go on
// using the old value of those, such as another state database, and a mate started
// from a script would use the new one.
func validateEnv(env map[string]string) error {
	for name, value := range env {
		for _, ref := range envRef.FindAllString(value, -1) {
			if !plainEnvRef.MatchString(ref) {
				return fmt.Errorf("env %s: only a plain ${VAR} works, without a default or other shell syntax (write $$ for a literal $)", name)
			}
		}
		switch {
		case name == "STATEMATE_DIR":
			return fmt.Errorf("env cannot set %s: set source_dir in %s instead", name, util.ShortenPath(LocalConfigPath()))
		case strings.HasPrefix(name, "STATEMATE_"):
			return fmt.Errorf("env cannot set %s: mate reads STATEMATE_ variables before it knows the profile", name)
		case name == "HOME", name == "XDG_CONFIG_HOME", name == "XDG_DATA_HOME", name == "XDG_STATE_HOME":
			return fmt.Errorf("env cannot set %s: mate finds its own files with it", name)
		}
	}
	return nil
}

func validateDetection(d *Detection) error {
	if d == nil {
		return nil
	}
	if d.Mode != "" && d.Mode != "and" && d.Mode != "or" {
		return fmt.Errorf("detection mode must be 'and' or 'or', got %q", d.Mode)
	}
	return nil
}

func (c *DirConfig) Validate() error {
	return ValidateHooks(c.Hooks)
}
