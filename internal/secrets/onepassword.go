package secrets

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

// OnePasswordProvider reads secret references, op://vault/item/field, with op.
type OnePasswordProvider struct {
	signInTried bool
}

func (o *OnePasswordProvider) Name() string { return "onepassword" }

func (o *OnePasswordProvider) Available() error {
	if _, err := exec.LookPath("op"); err != nil {
		return errors.New("op CLI not found in PATH")
	}
	return nil
}

func (o *OnePasswordProvider) Fetch(items []FetchItem) (map[string]string, error) {
	return fetchEach(items, func(item FetchItem) ([]byte, error) {
		out, err := opRead(item.Item)
		if err == nil || o.signInTried || !opNotSignedIn.MatchString(err.Error()) {
			return out, err
		}
		o.signInTried = true
		if err := o.signIn(); err != nil {
			return nil, err
		}
		return opRead(item.Item)
	})
}

func opRead(ref string) ([]byte, error) {
	cmd := util.Command("op", "read", "--", ref)
	// The desktop app authorizes op per terminal.
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	return out, stderrError(err)
}

var (
	opNotSignedIn = regexp.MustCompile(`not currently signed in|session expired, sign in`)
	opSession     = regexp.MustCompile(`(OP_SESSION_\w+)="([^"]+)"`)
)

// signIn is only for an account that was added to op by hand. With the desktop
// app op read asks by itself, and op signin would add a question: which account.
func (o *OnePasswordProvider) signIn() error {
	cmd := util.Command("op", "signin", "--force")
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("signing in to 1Password: %w", err)
	}
	if m := opSession.FindStringSubmatch(string(out)); m != nil {
		return os.Setenv(m[1], m[2])
	}
	return nil
}

// stderrError is err with what the command wrote to stderr as its message.
func stderrError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if msg := strings.TrimSpace(string(exit.Stderr)); msg != "" {
			return errors.New(msg)
		}
	}
	return err
}
