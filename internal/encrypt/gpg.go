package encrypt

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/subbeh/statemate/internal/util"
)

// ErrGPG means gpg could not use a key, which may work on another try: gpg is not
// installed, the PIN prompt was cancelled, or the card is not plugged in.
var ErrGPG = errors.New("gpg failed")

// ErrNoGPGKey means a file is encrypted to gpg keys that are not on this machine.
var ErrNoGPGKey = errors.New("encrypted with gpg but there is no key to decrypt it with")

// GPG runs the gpg command, so that gpg-agent and pinentry handle passphrases,
// smartcards and their PINs.
type GPG struct {
	recipients []string
}

// NewGPG takes the full fingerprints of the keys to encrypt to.
func NewGPG(recipients []string) *GPG {
	return &GPG{recipients: recipients}
}

// IsGPGFile reports whether data is an armored gpg message, which is what mate writes.
func IsGPGFile(data []byte) bool {
	return bytes.HasPrefix(data, []byte("-----BEGIN PGP MESSAGE-----"))
}

func (g *GPG) Decrypt(ciphertext []byte) ([]byte, error) {
	return runGPG(ciphertext, "--decrypt")
}

func (g *GPG) Encrypt(plaintext []byte) ([]byte, error) {
	return encryptGPG(plaintext, g.recipients)
}

// EncryptToSelf encrypts to the recipients whose secret key is on this machine.
func (g *GPG) EncryptToSelf(plaintext []byte) ([]byte, error) {
	keys, err := g.SecretKeys()
	if err != nil {
		return nil, err
	}
	return encryptGPG(plaintext, keys)
}

// SecretKeys returns the recipients whose secret key is on this machine or on a
// card it knows, and an error when there are none.
func (g *GPG) SecretKeys() ([]string, error) {
	var keys []string
	for _, r := range g.recipients {
		_, err := runGPG(nil, "--list-secret-keys", r)
		if errors.Is(err, ErrGPG) {
			return nil, err
		}
		if err == nil {
			keys = append(keys, r)
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("the gpg keyring has no secret key for any of gpg.recipients")
	}
	return keys, nil
}

func encryptGPG(plaintext []byte, recipients []string) ([]byte, error) {
	// A fingerprint names the exact key, so there is no ownership left to trust.
	// With throw-keyids in gpg.conf, decrypting would try, and prompt for, every key.
	args := []string{"--armor", "--trust-model", "always", "--no-throw-keyids"}
	for _, r := range recipients {
		args = append(args, "--recipient", r)
	}
	return runGPG(plaintext, append(args, "--encrypt")...)
}

func runGPG(stdin []byte, args ...string) ([]byte, error) {
	cmd := util.Command("gpg", append([]string{"--batch", "--quiet", "--status-fd", "2"}, args...)...)
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return nil, fmt.Errorf("%w: %w", ErrGPG, err)
	}

	var messages []string
	var keyError int
	for line := range strings.Lines(string(exit.Stderr)) {
		if status, ok := strings.CutPrefix(line, "[GNUPG:] "); ok {
			_, _ = fmt.Sscanf(status, "ERROR pkdecrypt_failed %d", &keyError)
			continue
		}
		messages = append(messages, strings.TrimPrefix(strings.TrimSpace(line), "gpg: "))
	}
	reason := strings.Join(messages, "; ")

	// The low 16 bits are the libgpg-error code; 17 is GPG_ERR_NO_SECKEY.
	switch keyError & 0xffff {
	case 0:
		return nil, fmt.Errorf("gpg: %s", reason)
	case 17:
		return nil, fmt.Errorf("%w: %s", ErrNoGPGKey, reason)
	}
	return nil, fmt.Errorf("%w: %s", ErrGPG, reason)
}
