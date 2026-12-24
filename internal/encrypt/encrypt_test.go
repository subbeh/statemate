package encrypt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}

	enc, err := NewAgeEncryptor(identity.String(), "", []string{identity.Recipient().String()})
	if err != nil {
		t.Fatalf("NewAgeEncryptor failed: %v", err)
	}

	plaintext := []byte("secret data")

	ciphertext, err := enc.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	if string(ciphertext) == string(plaintext) {
		t.Error("ciphertext should not equal plaintext")
	}

	decrypted, err := enc.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("decrypted data doesn't match: got %q, want %q", decrypted, plaintext)
	}
}

func TestLoadIdentityFromFile(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key.txt")

	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(keyFile, []byte(identity.String()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	enc, err := NewAgeEncryptor(keyFile, "", []string{identity.Recipient().String()})
	if err != nil {
		t.Fatalf("NewAgeEncryptor failed: %v", err)
	}

	if !enc.CanDecrypt() {
		t.Error("expected CanDecrypt to be true")
	}
	if !enc.CanEncrypt() {
		t.Error("expected CanEncrypt to be true")
	}

	plaintext := []byte("test data")
	ciphertext, err := enc.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	decrypted, err := enc.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("round-trip failed: got %q, want %q", decrypted, plaintext)
	}
}

func TestLoadIdentityInline(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}

	enc, err := NewAgeEncryptor(identity.String(), "", []string{identity.Recipient().String()})
	if err != nil {
		t.Fatalf("NewAgeEncryptor with inline identity failed: %v", err)
	}

	if !enc.CanDecrypt() {
		t.Error("expected CanDecrypt to be true with inline identity")
	}
}

func TestLoadIdentityFromCommand(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}

	enc, err := NewAgeEncryptor("", "echo "+identity.String(), []string{identity.Recipient().String()})
	if err != nil {
		t.Fatalf("NewAgeEncryptor with command failed: %v", err)
	}

	if !enc.CanDecrypt() {
		t.Error("expected CanDecrypt to be true with command identity")
	}

	plaintext := []byte("secret from command")
	ciphertext, err := enc.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	decrypted, err := enc.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("round-trip with command identity failed")
	}
}

func TestEncryptDecryptFile(t *testing.T) {
	dir := t.TempDir()
	encryptedFile := filepath.Join(dir, "secret.age")

	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}

	enc, err := NewAgeEncryptor(identity.String(), "", []string{identity.Recipient().String()})
	if err != nil {
		t.Fatalf("NewAgeEncryptor failed: %v", err)
	}

	plaintext := []byte("file content")

	if err := enc.EncryptToFile(plaintext, encryptedFile); err != nil {
		t.Fatalf("EncryptToFile failed: %v", err)
	}

	info, err := os.Stat(encryptedFile)
	if err != nil {
		t.Fatalf("encrypted file not created: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("expected 0600 permissions, got %o", info.Mode().Perm())
	}

	decrypted, err := enc.DecryptFile(encryptedFile)
	if err != nil {
		t.Fatalf("DecryptFile failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("file round-trip failed")
	}
}

func TestNoIdentityDecryptFails(t *testing.T) {
	enc := &AgeEncryptor{}

	_, err := enc.Decrypt([]byte("dummy"))
	if err == nil {
		t.Error("expected error when decrypting without identity")
	}
}

func TestNoRecipientsEncryptFails(t *testing.T) {
	identity, _ := age.GenerateX25519Identity()
	enc, _ := NewAgeEncryptor(identity.String(), "", nil)

	_, err := enc.Encrypt([]byte("test"))
	if err == nil {
		t.Error("expected error when encrypting without recipients")
	}
}

func TestPostQuantumKeys(t *testing.T) {
	pq, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	classic, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	recipient := pq.Recipient().String()

	// A file from age-keygen that also holds the old key, as while changing keys.
	keyFile := filepath.Join(t.TempDir(), "key.txt")
	content := "# public key: " + recipient + "\n" + classic.String() + "\n" + pq.String() + "\n"
	if err := os.WriteFile(keyFile, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	for name, src := range map[string]struct{ identity, command string }{
		"inline":             {identity: pq.String()},
		"command":            {command: "echo " + pq.String()},
		"command, both keys": {command: "cat " + keyFile},
	} {
		t.Run(name, func(t *testing.T) {
			enc, err := NewAgeEncryptor(src.identity, src.command, []string{recipient})
			if err != nil {
				t.Fatal(err)
			}
			for _, encrypt := range []func([]byte) ([]byte, error){enc.Encrypt, enc.EncryptToIdentity} {
				ciphertext, err := encrypt([]byte("secret"))
				if err != nil {
					t.Fatal(err)
				}
				if got, err := enc.Decrypt(ciphertext); err != nil || string(got) != "secret" {
					t.Errorf("Decrypt = %q, %v", got, err)
				}
			}
		})
	}

	_, err = NewAgeEncryptor("", "", []string{classic.Recipient().String(), recipient})
	if err == nil || !strings.Contains(err.Error(), "mix post-quantum") {
		t.Errorf("mixed recipients: err = %v", err)
	}
}
