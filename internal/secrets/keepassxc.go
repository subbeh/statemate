package secrets

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/util"
	"golang.org/x/term"
)

// KeePassXCProvider reads attributes of entries with keepassxc-cli.
type KeePassXCProvider struct {
	database, keyFile string
	// password is nil until it has opened the database.
	password []byte
}

func newKeePassXCProvider(cfg *config.KeePassXCConfig) *KeePassXCProvider {
	if cfg == nil {
		return &KeePassXCProvider{}
	}
	return &KeePassXCProvider{database: expandPath(cfg.Database), keyFile: expandPath(cfg.KeyFile)}
}

func (k *KeePassXCProvider) Name() string { return "keepassxc" }

func (k *KeePassXCProvider) Available() error {
	if k.database == "" {
		return errors.New("keepassxc.database is not set in the config")
	}
	if _, err := exec.LookPath("keepassxc-cli"); err != nil {
		return errors.New("keepassxc-cli not found in PATH")
	}
	return nil
}

func (k *KeePassXCProvider) Fetch(items []FetchItem) (map[string]string, error) {
	if k.password == nil {
		if err := k.unlock(); err != nil {
			return nil, err
		}
	}
	return fetchEach(items, func(item FetchItem) ([]byte, error) {
		return k.run(k.password, "show", []string{"--show-protected", "--attributes=" + item.Field}, item.Item)
	})
}

// unlock asks for the database password and checks it, so that a wrong one is
// one error instead of one for each secret.
func (k *KeePassXCProvider) unlock() error {
	fmt.Printf("KeePassXC password for %s: ", util.ShortenPath(k.database))
	password, err := readPassword()
	fmt.Println()
	if err != nil {
		return fmt.Errorf("reading password: %w", err)
	}
	if _, err := k.run(password, "ls", nil); err != nil {
		return fmt.Errorf("opening %s: %w", util.ShortenPath(k.database), err)
	}
	k.password = password
	return nil
}

func readPassword() ([]byte, error) {
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		return term.ReadPassword(fd)
	}
	line, err := util.ReadLine()
	return []byte(line), err
}

// run hands the password over on stdin: arguments are visible to every user.
func (k *KeePassXCProvider) run(password []byte, command string, flags []string, entry ...string) ([]byte, error) {
	args := append([]string{command}, flags...)
	if k.keyFile != "" {
		args = append(args, "--key-file", k.keyFile)
	}
	args = append(args, "--", k.database)
	cmd := util.Command("keepassxc-cli", append(args, entry...)...)
	cmd.Stdin = bytes.NewReader(append(bytes.Clone(password), '\n'))
	out, err := cmd.Output()
	if err = stderrError(err); err != nil {
		// Not --quiet, which hides the reason too, so cut the password prompt.
		if _, reason, ok := strings.Cut(err.Error(), "\n"); ok {
			err = errors.New(reason)
		}
	}
	return out, err
}
