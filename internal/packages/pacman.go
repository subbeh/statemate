package packages

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

type PacmanManager struct{}

func NewPacmanManager() *PacmanManager {
	return &PacmanManager{}
}

func (p *PacmanManager) Name() string {
	return "pacman"
}

func (p *PacmanManager) IsAvailable() bool {
	_, err := exec.LookPath("pacman")
	return err == nil
}

func (p *PacmanManager) ListInstalled() ([]Package, error) {
	return pacmanList("-Qen")
}

// pacmanList returns the packages a pacman query lists, one "name version" a line.
func pacmanList(flags string) ([]Package, error) {
	out, err := query("pacman", flags)
	var exit *exec.ExitError
	if errors.As(err, &exit) && out == "" && len(exit.Stderr) == 0 {
		return nil, nil // pacman fails without a word when nothing matches
	}
	if err != nil {
		return nil, err
	}

	var packages []Package
	for line := range strings.Lines(out) {
		if name, version, _ := strings.Cut(strings.TrimSpace(line), " "); name != "" {
			packages = append(packages, Package{Name: name, Version: version})
		}
	}
	return packages, nil
}

// QueryInstalled looks among all installed packages, wherever they came from: a
// package can move between the AUR and the official repositories.
func (p *PacmanManager) QueryInstalled(pkgs []string) ([]Package, error) {
	if len(pkgs) == 0 {
		return nil, nil
	}

	installed, err := pacmanList("-Q")
	if err != nil {
		return nil, err
	}
	byName := make(map[string]Package, len(installed))
	for _, pkg := range installed {
		byName[pkg.Name] = pkg
	}

	var packages []Package
	for _, name := range pkgs {
		if pkg, ok := byName[name]; ok {
			packages = append(packages, pkg)
			continue
		}
		// Asked by name, pacman also finds the package that provides it, such as
		// man-db for man.
		out, err := util.Command("pacman", "-Q", name).Output()
		if err != nil {
			continue
		}
		if provider, version, _ := strings.Cut(strings.TrimSpace(string(out)), " "); provider != "" {
			packages = append(packages, Package{Name: name, InstalledAs: provider, Version: version})
		}
	}
	return packages, nil
}

// Describe returns descriptions for the installed packages among pkgs.
//
// It reports nothing as Unknown: `pacman -Qi` queries the local database, so a name
// it has no entry for is simply not installed, which says nothing about whether the
// package exists. Only a manager that can consult the full catalogue (see
// BrewManager.Describe) can make that claim.
func (p *PacmanManager) Describe(pkgs []string) (Descriptions, error) {
	if len(pkgs) == 0 {
		return Descriptions{}, nil
	}
	args := append([]string{"-Qi"}, pkgs...)
	cmd := util.Command("pacman", args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	// pacman -Qi exits non-zero when any argument is not installed, but still
	// prints the entries it did find. Status lists packages that are missing by
	// definition, so treating that exit code as fatal would blank every
	// description instead of just the ones pacman has nothing to say about.
	_ = cmd.Run()

	result := make(map[string]string)
	var currentName string
	scanner := bufio.NewScanner(&out)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "Name") {
			currentName = strings.TrimSpace(strings.TrimPrefix(line, "Name            :"))
		} else if strings.HasPrefix(line, "Description") {
			desc := strings.TrimSpace(strings.TrimPrefix(line, "Description     :"))
			if currentName != "" {
				result[currentName] = desc
			}
		}
	}
	return Descriptions{ByName: result}, scanner.Err()
}

func (p *PacmanManager) Install(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	args := append([]string{"-S", "--noconfirm"}, pkgs...)
	cmd := util.Command("sudo", append([]string{"pacman"}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func (p *PacmanManager) Uninstall(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	args := append([]string{"-R", "--noconfirm"}, pkgs...)
	cmd := util.Command("sudo", append([]string{"pacman"}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
