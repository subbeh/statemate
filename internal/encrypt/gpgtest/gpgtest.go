// Package gpgtest gives a test gpg keys in a throwaway keyring.
package gpgtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// cancel is a pinentry that cancels every prompt.
const cancel = `#!/bin/sh
echo "OK"
while read -r cmd; do
	case "$cmd" in
	GETPIN*) echo "ERR 83886179 Operation cancelled" ;;
	BYE*) echo "OK"; exit ;;
	*) echo "OK" ;;
	esac
done
`

// Keyring makes GNUPGHOME an empty keyring for the rest of the test, and skips
// the test without gpg. Every passphrase prompt in it is cancelled.
func Keyring(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	// Not t.TempDir, whose path can be too long for the gpg-agent socket.
	dir, err := os.MkdirTemp("", "gpg")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GNUPGHOME", dir)
	t.Cleanup(func() {
		killAgent(t, dir)
		_ = os.RemoveAll(dir)
	})
	// A common hardening option, which makes gpg try every secret key to decrypt.
	if err := os.WriteFile(filepath.Join(dir, "gpg.conf"), []byte("throw-keyids\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pinentry := filepath.Join(dir, "pinentry")
	if err := os.WriteFile(pinentry, []byte(cancel), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gpg-agent.conf"), []byte("pinentry-program "+pinentry+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

// NewKey adds a key to the keyring of Keyring and returns its fingerprint. A key
// with a passphrase cannot decrypt, since the prompt for it is cancelled.
func NewKey(t *testing.T, name, passphrase string) string {
	t.Helper()
	run(t, "--pinentry-mode", "loopback", "--passphrase", passphrase, "--quick-generate-key", name, "default", "default", "never")
	// The agent remembers the passphrase of a key it has just made.
	killAgent(t, os.Getenv("GNUPGHOME"))
	for line := range strings.Lines(run(t, "--with-colons", "--list-keys", name)) {
		if f := strings.Split(line, ":"); f[0] == "fpr" {
			return f[9]
		}
	}
	t.Fatalf("no key %s in the keyring", name)
	return ""
}

// DeleteSecretKey leaves only the public key.
func DeleteSecretKey(t *testing.T, fingerprint string) {
	t.Helper()
	run(t, "--yes", "--delete-secret-keys", fingerprint)
}

func run(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("gpg", append([]string{"--batch", "--quiet"}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("gpg %v: %v\n%s", args, err, stderr.String())
	}
	return string(out)
}

func killAgent(t *testing.T, home string) {
	t.Helper()
	if out, err := exec.Command("gpgconf", "--homedir", home, "--kill", "gpg-agent").CombinedOutput(); err != nil {
		t.Logf("stopping gpg-agent: %v\n%s", err, out)
	}
}
