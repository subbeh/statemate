package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

const commandProvider = "command"

// CommandProvider reads a secret from the output of a shell command, which is
// the item's name.
type CommandProvider struct{}

func (CommandProvider) Name() string { return commandProvider }

func (CommandProvider) Available() error { return nil }

func (CommandProvider) Fetch(items []FetchItem) (map[string]string, error) {
	results := make(map[string]string)
	var failed []error
	for _, item := range items {
		cmd := util.Command("sh", "-c", item.Key.Item)
		// On the terminal, so a password manager can ask to be unlocked.
		cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
		out, err := cmd.Output()
		value := strings.TrimSuffix(string(out), "\n")
		// A pipeline exits 0 when its first command fails, as with a locked store.
		if err == nil && value == "" {
			err = errors.New("printed nothing")
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", item.Key, err))
			continue
		}
		results[item.Key.String()] = value
	}
	return results, errors.Join(failed...)
}
