package secrets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/encrypt/gpgtest"
)

const testSecret = "hunter2-very-secret"

var testKey = CacheKey{Provider: "bitwarden", Item: "github", Type: "field", Field: "token"}

type fakeProvider struct {
	calls int
	// without is an item that the vault does not have.
	without string
}

func (f *fakeProvider) Name() string     { return "bitwarden" }
func (f *fakeProvider) Available() error { return nil }
func (f *fakeProvider) Fetch(items []FetchItem) (map[string]string, error) {
	f.calls++
	out := make(map[string]string)
	var err error
	for _, it := range items {
		if it.Key.Item == f.without {
			err = errors.Join(err, fmt.Errorf("%s: not found", it.Key))
			continue
		}
		out[it.Key.String()] = testSecret
	}
	return out, err
}

func newTestManager(t *testing.T, enc *encrypt.Encryptor, cachePath string) (*Manager, *fakeProvider) {
	t.Helper()
	m, err := NewManager(enc, cachePath, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	fp := &fakeProvider{}
	m.providers["bitwarden"] = fp
	return m, fp
}

// identityCommandEncryptor configures the identity the way an `identity_command`
// (a password manager, a keychain lookup) does, with no `identity` set at all.
func identityCommandEncryptor(t *testing.T) *encrypt.Encryptor {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	enc, err := encrypt.NewAgeEncryptor("", "echo "+id.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return &encrypt.Encryptor{Age: enc}
}

func assertNoSecret(t *testing.T, what, s string) {
	t.Helper()
	if strings.Contains(s, testSecret) {
		t.Fatalf("%s leaks the secret value: %q", what, s)
	}
}

func TestFetch_EncryptsCacheWithIdentityCommand(t *testing.T) {
	enc := identityCommandEncryptor(t)
	cachePath := filepath.Join(t.TempDir(), "secrets.age")

	m, _ := newTestManager(t, enc, cachePath)
	if _, err := m.Fetch([]FetchItem{{Key: testKey}}); err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	assertNoSecret(t, "cache file", string(data))

	// A fresh manager (a later mate run) reads it back.
	m2, _ := newTestManager(t, enc, cachePath)
	got, err := m2.Get(testKey)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != testSecret {
		t.Errorf("Get = %q, want %q", got, testSecret)
	}
}

func TestFetch_RefusesWithoutIdentity(t *testing.T) {
	recipientOnly, err := encrypt.NewAgeEncryptor("", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	for name, enc := range map[string]*encrypt.Encryptor{
		"no age block":    nil,
		"no identity set": &encrypt.Encryptor{Age: recipientOnly},
	} {
		t.Run(name, func(t *testing.T) {
			cachePath := filepath.Join(t.TempDir(), "secrets.age")
			m, fp := newTestManager(t, enc, cachePath)

			_, err := m.Fetch([]FetchItem{{Key: testKey}})
			if !errors.Is(err, ErrNoIdentity) {
				t.Fatalf("Fetch error = %v, want ErrNoIdentity", err)
			}
			// Nothing is fetched from the vault only to be thrown away.
			if fp.calls != 0 {
				t.Errorf("provider called %d times", fp.calls)
			}
			if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
				t.Errorf("cache file written without an identity (stat err %v)", err)
			}
		})
	}
}

// writePlaintextCache writes a cache the way mate did before the cache was always
// encrypted.
func writePlaintextCache(t *testing.T, path string) {
	t.Helper()
	data, err := json.Marshal(&Cache{Items: map[string]*CachedValue{
		testKey.String(): {Value: testSecret},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGet_PlaintextCacheIsNotReadAndNotEchoed(t *testing.T) {
	enc := identityCommandEncryptor(t)
	cachePath := filepath.Join(t.TempDir(), "secrets.age")
	writePlaintextCache(t, cachePath)

	m, _ := newTestManager(t, enc, cachePath)
	_, err := m.Get(testKey)
	if err == nil {
		t.Fatal("Get succeeded on an unencrypted cache")
	}
	assertNoSecret(t, "error", err.Error())

	if cached := m.ListCached(); cached != nil {
		t.Errorf("ListCached returned %d entries from an unencrypted cache", len(cached))
	}
}

func TestFetch_ReplacesPlaintextCacheWithEncrypted(t *testing.T) {
	enc := identityCommandEncryptor(t)
	cachePath := filepath.Join(t.TempDir(), "secrets.age")
	writePlaintextCache(t, cachePath)

	m, _ := newTestManager(t, enc, cachePath)
	if _, err := m.Fetch([]FetchItem{{Key: testKey}}); err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	assertNoSecret(t, "cache file", string(data))
}

func TestGet_WithoutIdentityDoesNotReadPlaintext(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "secrets.age")
	writePlaintextCache(t, cachePath)

	m, _ := newTestManager(t, nil, cachePath)
	_, err := m.Get(testKey)
	if !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("Get error = %v, want ErrNoIdentity", err)
	}
	assertNoSecret(t, "error", err.Error())
}

// Before the first fetch there is no cache at all, which for a template is the
// same as the secret missing from it.
func TestGetWithoutCacheReportsNotCached(t *testing.T) {
	m, _ := newTestManager(t, identityCommandEncryptor(t), filepath.Join(t.TempDir(), "secrets.age"))
	key := CacheKey{Provider: "bitwarden", Item: "vps", Type: "ssh", Field: "private"}

	_, err := m.Get(key)
	var notCached *NotCachedError
	if !errors.As(err, &notCached) || !slices.Equal(notCached.Keys, []CacheKey{key}) {
		t.Fatalf("expected NotCachedError for %s, got %v", key, err)
	}
}

// A fetch that changes no secret logs at debug, so the audit log (info) does
// not record it as a change.
func TestFetch_UnchangedLogsAtDebug(t *testing.T) {
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(orig) })

	m, _ := newTestManager(t, identityCommandEncryptor(t), filepath.Join(t.TempDir(), "secrets.age"))
	for range 2 {
		if _, err := m.Fetch([]FetchItem{{Key: testKey}}); err != nil {
			t.Fatalf("Fetch: %v", err)
		}
	}
	if n := strings.Count(buf.String(), `msg="secrets fetched"`); n != 1 {
		t.Errorf("info log has %d fetches, want 1 (the second changed nothing):\n%s", n, buf.String())
	}
}

// One bad reference does not cost the secrets that were found, nor the value it
// had before.
func TestFetch_KeepsWhatItFound(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "secrets.age")
	enc := identityCommandEncryptor(t)
	m, fp := newTestManager(t, enc, cachePath)
	old, found := testKey, CacheKey{Provider: "bitwarden", Item: "new", Type: "field", Field: "f"}
	if _, err := m.Fetch([]FetchItem{{Key: old}}); err != nil {
		t.Fatal(err)
	}

	fp.without = old.Item
	res, err := m.Fetch([]FetchItem{{Key: old}, {Key: found}})
	if err == nil || !strings.Contains(err.Error(), "could not fetch 1 of 2 secrets") || !strings.Contains(err.Error(), old.String()) {
		t.Errorf("err = %v, want it to name %s", err, old)
	}
	if res == nil || res.Total != 1 {
		t.Errorf("result = %+v, want 1 fetched", res)
	}
	m, _ = newTestManager(t, enc, cachePath)
	if missing, err := m.Missing([]FetchItem{{Key: old}, {Key: found}}); err != nil || len(missing) != 0 {
		t.Errorf("missing = %v, %v, want both cached", missing, err)
	}
}

// A cache for another key says so, and only a fetch that found something replaces it.
func TestUnreadableCache(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "secrets.age")
	items := []FetchItem{{Key: testKey}}
	m, _ := newTestManager(t, identityCommandEncryptor(t), cachePath)
	if _, err := m.Fetch(items); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}

	m, fp := newTestManager(t, identityCommandEncryptor(t), cachePath)
	if missing, err := m.Missing(items); !errors.Is(err, ErrUnreadableCache) || len(missing) != 1 {
		t.Errorf("missing = %v, %v, want all of them and ErrUnreadableCache", missing, err)
	}
	fp.without = testKey.Item
	if _, err := m.Fetch(items); err == nil {
		t.Error("a fetch that finds nothing should fail")
	}
	if after, _ := os.ReadFile(cachePath); !bytes.Equal(before, after) {
		t.Error("a fetch that found nothing replaced the cache")
	}
	fp.without = ""
	if _, err := m.Fetch(items); err != nil {
		t.Fatal(err)
	}
	if missing, err := m.Missing(items); err != nil || len(missing) != 0 {
		t.Errorf("missing = %v, %v after the fetch", missing, err)
	}
}

// With gpg alone the cache works without an age identity. A cancelled PIN prompt
// does not make it unreadable, or the next fetch would replace it.
func TestCache_GPG(t *testing.T) {
	gpgtest.Keyring(t)
	items := []FetchItem{{Key: testKey}}

	enc := &encrypt.Encryptor{GPG: encrypt.NewGPG([]string{gpgtest.NewKey(t, "open", "")})}
	cachePath := filepath.Join(t.TempDir(), "secrets.age")
	m, _ := newTestManager(t, enc, cachePath)
	if _, err := m.Fetch(items); err != nil {
		t.Fatal(err)
	}
	m, _ = newTestManager(t, enc, cachePath)
	if got, err := m.Get(testKey); err != nil || got != testSecret {
		t.Errorf("Get = %q, %v", got, err)
	}

	enc = &encrypt.Encryptor{GPG: encrypt.NewGPG([]string{gpgtest.NewKey(t, "locked", "passphrase")})}
	cachePath = filepath.Join(t.TempDir(), "secrets.age")
	m, _ = newTestManager(t, enc, cachePath)
	if _, err := m.Fetch(items); err != nil {
		t.Fatal(err)
	}
	m, fp := newTestManager(t, enc, cachePath)
	if _, err := m.Fetch(items); !errors.Is(err, encrypt.ErrGPG) || errors.Is(err, ErrUnreadableCache) || fp.calls != 0 {
		t.Errorf("err = %v after %d provider calls, want ErrGPG before any", err, fp.calls)
	}
}
