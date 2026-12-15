package config

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
)

// InitConfig is what 'mate init' sets up on a new machine before the first apply.
type InitConfig struct {
	Packages PackageList `yaml:"packages" toml:"packages"`
	Files    []InitFile  `yaml:"files" toml:"files"`
}

// InitFile is a credential file 'mate init' writes. Target and Content are templates.
type InitFile struct {
	Target  string `yaml:"target" toml:"target"`
	Content string `yaml:"content" toml:"content"`
	Perm    string `yaml:"perm" toml:"perm"`
	Profile string `yaml:"profile" toml:"profile"`
}

// Mode is the file's permissions, 0600 unless perm says otherwise.
func (f InitFile) Mode() (os.FileMode, error) {
	if f.Perm == "" {
		return 0600, nil
	}
	p, err := strconv.ParseUint(f.Perm, 8, 9)
	if err != nil {
		return 0, fmt.Errorf("perm %q is not an octal mode such as 600", f.Perm)
	}
	return os.FileMode(p), nil
}

// ValidateInit checks everything about init: but its templates.
func (c *Config) ValidateInit() error {
	if c.Init == nil {
		return nil
	}
	for i, f := range c.Init.Files {
		name := f.Target
		if name == "" {
			return fmt.Errorf("init.files item %d has no target", i+1)
		}
		if f.Content == "" {
			return fmt.Errorf("init.files %s has no content", name)
		}
		if _, err := f.Mode(); err != nil {
			return fmt.Errorf("init.files %s: %w", name, err)
		}
		if _, ok := c.Profiles[f.Profile]; f.Profile != "" && !ok {
			return fmt.Errorf("init.files %s: unknown profile %q", name, f.Profile)
		}
	}
	return nil
}

func (c *InitConfig) merge(add *InitConfig) *InitConfig {
	if c == nil {
		return add
	}
	if add == nil {
		return c
	}
	return &InitConfig{
		Packages: slices.Concat(c.Packages, add.Packages),
		Files:    slices.Concat(c.Files, add.Files),
	}
}

// ErrNoIdentity means a file is encrypted and there is no age identity to read it with.
var ErrNoIdentity = errors.New("encrypted but no age identity is configured")

// LoadOption adjusts Load.
type LoadOption func(*Config)

// SkipEncrypted leaves out the #enc includes and var_files that have no age
// identity to decrypt them, passing each to note, instead of failing.
func SkipEncrypted(note func(path string)) LoadOption {
	return func(c *Config) { c.skipEncrypted = note }
}

// Skips reports whether err, from reading path, is one SkipEncrypted ignores.
func (c *Config) Skips(path string, err error) bool {
	if c.skipEncrypted == nil || !errors.Is(err, ErrNoIdentity) {
		return false
	}
	c.skipEncrypted(path)
	return true
}
