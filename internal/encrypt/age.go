package encrypt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"filippo.io/age"
	"filippo.io/age/armor"
	"github.com/subbeh/statemate/internal/util"
)

// ErrIdentity is why nothing can be decrypted when the configured identity does
// not load.
var ErrIdentity = errors.New("the age identity failed to load")

type AgeEncryptor struct {
	// identities loads the identity on first use and keeps the outcome, since
	// identity_command may prompt. It is nil when no identity is configured.
	identities func() ([]age.Identity, error)
	recipients []age.Recipient
}

// NewAgeEncryptor checks the recipients. The identity is not loaded until
// something has to be decrypted.
func NewAgeEncryptor(identitySource string, identityCommand string, recipientStrs []string) (*AgeEncryptor, error) {
	enc := &AgeEncryptor{}

	if identityCommand != "" {
		enc.identities = sync.OnceValues(func() ([]age.Identity, error) {
			identity, err := loadIdentityFromCommand(identityCommand)
			if err != nil {
				return nil, fmt.Errorf("%w: loading identity from command: %w", ErrIdentity, err)
			}
			return []age.Identity{identity}, nil
		})
	} else if identitySource != "" {
		enc.identities = sync.OnceValues(func() ([]age.Identity, error) {
			identities, err := loadIdentity(identitySource)
			if err != nil {
				return nil, fmt.Errorf("%w: loading identity: %w", ErrIdentity, err)
			}
			return identities, nil
		})
	}

	for _, r := range recipientStrs {
		recipient, err := age.ParseX25519Recipient(r)
		if err != nil {
			return nil, fmt.Errorf("parsing recipient %q: %w", r, err)
		}
		enc.recipients = append(enc.recipients, recipient)
	}

	return enc, nil
}

func loadIdentity(source string) ([]age.Identity, error) {
	if strings.HasPrefix(source, "AGE-SECRET-KEY-") {
		identity, err := age.ParseX25519Identity(source)
		if err != nil {
			return nil, err
		}
		return []age.Identity{identity}, nil
	}

	path := expandPath(source)
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	return age.ParseIdentities(f)
}

func loadIdentityFromCommand(cmd string) (age.Identity, error) {
	out, err := util.Command("sh", "-c", cmd).Output()
	if err != nil {
		return nil, err
	}

	identityStr := strings.TrimSpace(string(out))
	return age.ParseX25519Identity(identityStr)
}

func expandPath(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, path[2:])
	}
	return path
}

func (e *AgeEncryptor) Decrypt(ciphertext []byte) ([]byte, error) {
	if !e.CanDecrypt() {
		return nil, fmt.Errorf("no identities configured for decryption")
	}
	identities, err := e.identities()
	if err != nil {
		return nil, err
	}

	var reader io.Reader = bytes.NewReader(ciphertext)

	if bytes.HasPrefix(ciphertext, []byte("-----BEGIN AGE ENCRYPTED FILE-----")) {
		reader = armor.NewReader(reader)
	}

	r, err := age.Decrypt(reader, identities...)
	if err != nil {
		return nil, fmt.Errorf("decrypting: %w", err)
	}

	return io.ReadAll(r)
}

func (e *AgeEncryptor) Encrypt(plaintext []byte) ([]byte, error) {
	if len(e.recipients) == 0 {
		return nil, fmt.Errorf("no recipients configured for encryption")
	}

	var buf bytes.Buffer
	armorWriter := armor.NewWriter(&buf)

	w, err := age.Encrypt(armorWriter, e.recipients...)
	if err != nil {
		return nil, fmt.Errorf("creating encryptor: %w", err)
	}

	if _, err := w.Write(plaintext); err != nil {
		return nil, fmt.Errorf("writing plaintext: %w", err)
	}

	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("closing encryptor: %w", err)
	}

	if err := armorWriter.Close(); err != nil {
		return nil, fmt.Errorf("closing armor: %w", err)
	}

	return buf.Bytes(), nil
}

// EncryptToIdentity encrypts plaintext to the configured identities themselves
// rather than to the configured recipients. It is meant for local state such as
// the secrets cache, which only has to be readable on this machine: the shared
// recipients list need not include the local key, and an identity that comes from
// identity_command has no recipient configured anywhere.
func (e *AgeEncryptor) EncryptToIdentity(plaintext []byte) ([]byte, error) {
	if !e.CanDecrypt() {
		return nil, fmt.Errorf("no identity configured that can be encrypted to")
	}
	identities, err := e.identities()
	if err != nil {
		return nil, err
	}
	var recipients []age.Recipient
	for _, id := range identities {
		switch id := id.(type) {
		case *age.X25519Identity:
			recipients = append(recipients, id.Recipient())
		case *age.HybridIdentity:
			recipients = append(recipients, id.Recipient())
		}
	}
	if len(recipients) == 0 {
		return nil, fmt.Errorf("no identity configured that can be encrypted to")
	}
	return (&AgeEncryptor{recipients: recipients}).Encrypt(plaintext)
}

func (e *AgeEncryptor) DecryptFile(path string) ([]byte, error) {
	ciphertext, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return e.Decrypt(ciphertext)
}

func (e *AgeEncryptor) EncryptToFile(plaintext []byte, path string) error {
	ciphertext, err := e.Encrypt(plaintext)
	if err != nil {
		return err
	}
	return os.WriteFile(path, ciphertext, 0600)
}

// CanDecrypt reports whether an identity is configured. It may still fail to load.
func (e *AgeEncryptor) CanDecrypt() bool {
	return e != nil && e.identities != nil
}

// LoadIdentity loads the identity, if one is configured, to find out that it
// fails before anything depends on it.
func (e *AgeEncryptor) LoadIdentity() error {
	if !e.CanDecrypt() {
		return nil
	}
	_, err := e.identities()
	return err
}

func (e *AgeEncryptor) CanEncrypt() bool {
	return len(e.recipients) > 0
}

// IsAgeFile reports whether data is an age file, binary or armored.
func IsAgeFile(data []byte) bool {
	return bytes.HasPrefix(data, []byte("age-encryption.org/")) ||
		bytes.HasPrefix(data, []byte("-----BEGIN AGE ENCRYPTED FILE-----"))
}
