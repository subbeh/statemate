// Package encrypt encrypts and decrypts #enc files and the secrets cache, with
// age or with gpg.
package encrypt

import (
	"errors"
	"fmt"
)

// ErrNoIdentity means a file is encrypted and there is no age identity to read it with.
var ErrNoIdentity = errors.New("encrypted but no age identity is configured")

// Encryptor decrypts a file with the tool that encrypted it, and encrypts with
// the one that is configured. A nil Encryptor has no keys.
type Encryptor struct {
	Age *AgeEncryptor
	GPG *GPG
	// With is encrypt_with: "age" or "gpg", or empty when only one has recipients.
	With string
}

// IsEncrypted reports whether data is an age or a gpg file.
func IsEncrypted(data []byte) bool {
	return IsAgeFile(data) || IsGPGFile(data)
}

// CanDecrypt reports whether anything is configured to decrypt with. It may still
// be the wrong kind for a given file, or fail.
func (e *Encryptor) CanDecrypt() bool {
	return e != nil && (e.GPG != nil || e.Age.CanDecrypt())
}

func (e *Encryptor) Decrypt(ciphertext []byte) ([]byte, error) {
	switch {
	case IsGPGFile(ciphertext):
		if e == nil || e.GPG == nil {
			return nil, fmt.Errorf("%w: gpg.recipients is not configured", ErrNoGPGKey)
		}
		return e.GPG.Decrypt(ciphertext)
	case e == nil || !e.Age.CanDecrypt():
		return nil, ErrNoIdentity
	}
	return e.Age.Decrypt(ciphertext)
}

func (e *Encryptor) hasAgeRecipients() bool {
	return e != nil && e.Age != nil && e.Age.CanEncrypt()
}

func (e *Encryptor) CanEncrypt() bool {
	return e != nil && e.GPG != nil || e.hasAgeRecipients()
}

func (e *Encryptor) Encrypt(plaintext []byte) ([]byte, error) {
	if !e.CanEncrypt() {
		return nil, errors.New("no recipients configured (set age.recipients or gpg.recipients)")
	}
	hasAge, hasGPG := e.hasAgeRecipients(), e.GPG != nil
	switch {
	case e.With == "" && hasAge && hasGPG:
		return nil, errors.New("both age and gpg recipients are configured: set encrypt_with to age or gpg")
	case e.With == "age" && !hasAge, e.With == "gpg" && !hasGPG:
		return nil, fmt.Errorf("encrypt_with is %s, but %s.recipients is not configured", e.With, e.With)
	case e.With == "gpg", !hasAge:
		return e.GPG.Encrypt(plaintext)
	}
	return e.Age.Encrypt(plaintext)
}

// localGPG reports whether local state is encrypted with gpg. An age identity
// goes first unless encrypt_with says gpg, since it needs no PIN or touch.
func (e *Encryptor) localGPG() bool {
	return e.GPG != nil && (e.With == "gpg" || !e.Age.CanDecrypt())
}

// EncryptToIdentity encrypts local state, such as the secrets cache, to the keys
// this machine can decrypt with. See AgeEncryptor.EncryptToIdentity.
func (e *Encryptor) EncryptToIdentity(plaintext []byte) ([]byte, error) {
	if e.localGPG() {
		return e.GPG.EncryptToSelf(plaintext)
	}
	return e.Age.EncryptToIdentity(plaintext)
}

// LoadIdentity finds out whether EncryptToIdentity has a key to work with, before
// anything depends on it.
func (e *Encryptor) LoadIdentity() error {
	if e.localGPG() {
		_, err := e.GPG.SecretKeys()
		return err
	}
	return e.Age.LoadIdentity()
}
