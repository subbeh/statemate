package packages

import (
	"os"
	"os/exec"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

const rpmFormat = `%{NAME}\t%{ARCH}\t%{EVR}\t%{SUMMARY}\n`

type DnfManager struct{}

func NewDnfManager() *DnfManager {
	return &DnfManager{}
}

func (d *DnfManager) Name() string {
	return "dnf"
}

func (d *DnfManager) IsAvailable() bool {
	_, err := exec.LookPath("dnf")
	return err == nil
}

// ListInstalled reports nothing, so --prune never removes a dnf package: dnf
// marks packages of the base system as user-installed too.
func (d *DnfManager) ListInstalled() ([]Package, error) {
	return nil, nil
}

func (d *DnfManager) QueryInstalled(pkgs []string) ([]Package, error) {
	if len(pkgs) == 0 {
		return nil, nil
	}

	out, err := query("rpm", "-qa", "--qf", rpmFormat)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]Package)
	for line := range strings.Lines(out) {
		if pkg, arch, ok := parseRPM(line); ok {
			byName[pkg.Name] = pkg
			byName[pkg.Name+"."+arch] = pkg // as in glibc.i686
		}
	}

	var packages []Package
	for _, name := range pkgs {
		pkg, ok := byName[name]
		if !ok {
			// rpm fails when nothing provides the name.
			out, err := util.Command("rpm", "-q", "--whatprovides", "--qf", rpmFormat, name).Output()
			if err != nil {
				continue
			}
			first, _, _ := strings.Cut(string(out), "\n")
			if pkg, _, ok = parseRPM(first); !ok {
				continue
			}
			pkg.InstalledAs = pkg.Name
		}
		pkg.Name = name
		packages = append(packages, pkg)
	}
	return packages, nil
}

// parseRPM reads a line in rpmFormat.
func parseRPM(line string) (pkg Package, arch string, ok bool) {
	fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
	if len(fields) != 4 {
		return Package{}, "", false
	}
	return Package{Name: fields[0], Version: fields[2], Description: fields[3]}, fields[1], true
}

// Describe returns descriptions for the installed packages among pkgs. Like
// pacman it says nothing about the others, so it reports none as Unknown.
func (d *DnfManager) Describe(pkgs []string) (Descriptions, error) {
	installed, err := d.QueryInstalled(pkgs)
	if err != nil {
		return Descriptions{}, err
	}
	byName := make(map[string]string)
	for _, pkg := range installed {
		byName[pkg.Name] = pkg.Description
	}
	return Descriptions{ByName: byName}, nil
}

func (d *DnfManager) Install(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	return dnf(append([]string{"install", "-y"}, pkgs...)...)
}

func (d *DnfManager) Uninstall(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	return dnf(append([]string{"remove", "-y"}, pkgs...)...)
}

func dnf(args ...string) error {
	cmd := util.Command("sudo", append([]string{"dnf"}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
