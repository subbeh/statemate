package packages

import (
	"os"
	"os/exec"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

type AptManager struct{}

func NewAptManager() *AptManager {
	return &AptManager{}
}

func (a *AptManager) Name() string {
	return "apt"
}

func (a *AptManager) IsAvailable() bool {
	_, err := exec.LookPath("apt-get")
	return err == nil
}

// ListInstalled reports nothing, so --prune never removes an apt package: apt
// marks packages of the base system as manually installed too.
func (a *AptManager) ListInstalled() ([]Package, error) {
	return nil, nil
}

func (a *AptManager) QueryInstalled(pkgs []string) ([]Package, error) {
	if len(pkgs) == 0 {
		return nil, nil
	}

	out, err := query("dpkg-query", "-W", "-f",
		`${db:Status-Status}\t${Package}\t${Architecture}\t${Version}\t${binary:Summary}\t${Provides}\n`)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]Package)
	provided := make(map[string]Package)
	for line := range strings.Lines(out) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		// A removed package stays listed while its config files do.
		if len(fields) != 6 || fields[0] != "installed" {
			continue
		}
		pkg := Package{Name: fields[1], Version: fields[3], Description: fields[4]}
		byName[pkg.Name] = pkg
		byName[pkg.Name+":"+fields[2]] = pkg // as in libc6:i386
		for provide := range strings.SplitSeq(fields[5], ", ") {
			name, _, _ := strings.Cut(provide, " ") // drops the version of "libssl3 (= 3.5)"
			provided[name] = pkg
		}
	}

	var packages []Package
	for _, name := range pkgs {
		pkg, ok := byName[name]
		if !ok {
			if pkg, ok = provided[name]; !ok {
				continue
			}
			pkg.InstalledAs = pkg.Name
		}
		pkg.Name = name
		packages = append(packages, pkg)
	}
	return packages, nil
}

// Describe returns descriptions for the installed packages among pkgs. Like
// pacman it says nothing about the others, so it reports none as Unknown.
func (a *AptManager) Describe(pkgs []string) (Descriptions, error) {
	installed, err := a.QueryInstalled(pkgs)
	if err != nil {
		return Descriptions{}, err
	}
	byName := make(map[string]string)
	for _, pkg := range installed {
		byName[pkg.Name] = pkg.Description
	}
	return Descriptions{ByName: byName}, nil
}

// Install updates the package lists first: a fresh machine has none.
func (a *AptManager) Install(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	if err := aptGet("update"); err != nil {
		return err
	}
	return aptGet(append([]string{"install", "-y"}, pkgs...)...)
}

func (a *AptManager) Uninstall(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	return aptGet(append([]string{"remove", "-y"}, pkgs...)...)
}

func aptGet(args ...string) error {
	cmd := util.Command("sudo", append([]string{"apt-get"}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
