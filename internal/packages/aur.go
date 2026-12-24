package packages

import (
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

// AURManager installs and removes packages with an AUR helper. They end up in
// pacman's database, so it asks pacman about them.
type AURManager struct {
	PacmanManager
	helper string
}

// defaultAURHelpers are tried in order when aur_helper is not configured.
var defaultAURHelpers = []string{"yay", "paru"}

func NewAURManager(helper string) *AURManager {
	if helper == "" {
		helper = detectAURHelper()
	}
	return &AURManager{helper: helper}
}

// detectAURHelper returns the first default helper found on PATH. Assuming yay
// made the AUR manager unavailable on a paru-only machine, silently ignoring
// every aur: package. With neither installed it still returns yay, so the
// manager reports itself unavailable as before.
func detectAURHelper() string {
	for _, h := range defaultAURHelpers {
		if _, err := exec.LookPath(h); err == nil {
			return h
		}
	}
	return defaultAURHelpers[0]
}

func (a *AURManager) Name() string {
	return "aur"
}

func (a *AURManager) IsAvailable() bool {
	_, err := exec.LookPath(a.helper)
	return err == nil
}

func (a *AURManager) ListInstalled() ([]Package, error) {
	// -Qmtt lists foreign (AUR) packages that are unrequired and not optdeps
	packages, err := pacmanList("-Qmtt")
	return slices.DeleteFunc(packages, func(p Package) bool {
		return strings.HasSuffix(p.Name, "-debug")
	}), err
}

func (a *AURManager) Install(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	args := append([]string{"-S", "--noconfirm"}, pkgs...)
	cmd := util.Command(a.helper, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func (a *AURManager) Uninstall(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	args := append([]string{"-R", "--noconfirm"}, pkgs...)
	cmd := util.Command(a.helper, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
