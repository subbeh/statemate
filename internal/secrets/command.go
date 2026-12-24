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
	return fetchEach(items, func(item FetchItem) ([]byte, error) {
		cmd := util.Command("sh", "-c", item.Key.Item)
		// On the terminal, so a password manager can ask to be unlocked.
		cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
		return cmd.Output()
	})
}

// fetchEach is a Provider's Fetch for a CLI that prints one secret per call. It
// removes the newline that ends the output.
func fetchEach(items []FetchItem, read func(FetchItem) ([]byte, error)) (map[string]string, error) {
	results := make(map[string]string)
	var failed []error
	for _, item := range items {
		out, err := read(item)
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
