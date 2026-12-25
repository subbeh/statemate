package config

import (
	"fmt"
	"os"
	"regexp"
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

	for name, profile := range c.Profiles {
		if profile == nil {
			continue
		}
		if profile.Extends != "" {
			if _, ok := c.Profiles[profile.Extends]; !ok {
				return fmt.Errorf("profile %q extends unknown profile %q", name, profile.Extends)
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
