package packages

import (
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

// CargoManager installs Rust CLI tools with `cargo install`.
type CargoManager struct{}

func NewCargoManager() *CargoManager {
	return &CargoManager{}
}

func (c *CargoManager) Name() string {
	return "cargo"
}

func (c *CargoManager) IsAvailable() bool {
	_, err := exec.LookPath("cargo")
	return err == nil
}

// ListInstalled parses `cargo install --list`, which prints each package as
// "ripgrep v14.1.0:", or "foo v0.1.0 (<git URL or path>):", followed by its
// indented executables.
func (c *CargoManager) ListInstalled() ([]Package, error) {
	out, err := query("cargo", "install", "--list")
	if err != nil {
		return nil, err
	}

	var packages []Package
	for line := range strings.Lines(out) {
		parts := strings.Fields(line)
		if len(parts) < 2 || strings.HasPrefix(line, " ") {
			continue
		}
		version := strings.TrimPrefix(strings.TrimSuffix(parts[1], ":"), "v")
		packages = append(packages, Package{Name: parts[0], Version: version})
	}
	return packages, nil
}

func (c *CargoManager) QueryInstalled(pkgs []string) ([]Package, error) {
	if len(pkgs) == 0 {
		return nil, nil
	}
	installed, err := c.ListInstalled()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(installed, func(p Package) bool { return !slices.Contains(pkgs, p.Name) }), nil
}

// Describe returns nothing, since cargo keeps no description of what it installed.
func (c *CargoManager) Describe([]string) (Descriptions, error) {
	return Descriptions{}, nil
}

func (c *CargoManager) Install(pkgs []string) error {
	return c.run("install", pkgs)
}

func (c *CargoManager) Uninstall(pkgs []string) error {
	return c.run("uninstall", pkgs)
}

func (c *CargoManager) run(sub string, pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	cmd := util.Command("cargo", append([]string{sub}, pkgs...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
