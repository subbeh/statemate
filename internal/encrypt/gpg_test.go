package encrypt

import (
	"errors"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/subbeh/statemate/internal/encrypt/gpgtest"
)

func TestEncryptor_AgeAndGPG(t *testing.T) {
	gpgtest.Keyring(t)
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	ageEnc, err := NewAgeEncryptor(id.String(), "", []string{id.Recipient().String()})
	if err != nil {
		t.Fatal(err)
	}
	enc := &Encryptor{Age: ageEnc, GPG: NewGPG([]string{gpgtest.NewKey(t, "me", "")})}

	if _, err := enc.Encrypt([]byte("x")); err == nil || !strings.Contains(err.Error(), "encrypt_with") {
		t.Errorf("without a choice: err = %v, want it to name encrypt_with", err)
	}

	const secret = "secret\x00\xff\n"
	for with, isKind := range map[string]func([]byte) bool{"age": IsAgeFile, "gpg": IsGPGFile} {
		enc.With = with
		for _, encrypt := range []func([]byte) ([]byte, error){enc.Encrypt, enc.EncryptToIdentity} {
			ciphertext, err := encrypt([]byte(secret))
			if err != nil {
				t.Fatalf("%s: %v", with, err)
			}
			if !isKind(ciphertext) {
				t.Errorf("encrypt_with %s wrote %q", with, ciphertext[:30])
			}
			// The header decides, not encrypt_with.
			enc.With = ""
			if got, err := enc.Decrypt(ciphertext); err != nil || string(got) != secret {
				t.Errorf("%s: Decrypt = %q, %v", with, got, err)
			}
			enc.With = with
		}
	}
}

// Only a key that is not there makes a file unreadable for good. The others may
// work on the next try, so a secrets cache must not be replaced over them.
func TestGPG_WhyItCannotDecrypt(t *testing.T) {
	gpgtest.Keyring(t)
	gone, locked := gpgtest.NewKey(t, "gone", ""), gpgtest.NewKey(t, "locked", "passphrase")
	toGone, err := NewGPG([]string{gone}).Encrypt([]byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	toLocked, err := NewGPG([]string{locked}).Encrypt([]byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	gpgtest.DeleteSecretKey(t, gone)

	g := NewGPG([]string{gone, locked})
	if _, err := g.Decrypt(toGone); !errors.Is(err, ErrNoGPGKey) {
		t.Errorf("no secret key: err = %v, want ErrNoGPGKey", err)
	}
	if _, err := g.Decrypt(toLocked); !errors.Is(err, ErrGPG) || errors.Is(err, ErrNoGPGKey) {
		t.Errorf("cancelled prompt: err = %v, want ErrGPG", err)
	}
	if keys, err := g.SecretKeys(); err != nil || len(keys) != 1 || keys[0] != locked {
		t.Errorf("SecretKeys = %v, %v, want only %s", keys, err, locked)
	}
	t.Setenv("PATH", "")
	if _, err := g.Decrypt(toLocked); !errors.Is(err, ErrGPG) {
		t.Errorf("gpg not installed: err = %v, want ErrGPG", err)
	}
}
