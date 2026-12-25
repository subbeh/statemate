package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/util"
)

// ErrNoIdentity is returned when the secrets cache is used without a key
// to encrypt it with. The cache holds every secret the templates
// reference, so it is never written in the clear.
var ErrNoIdentity = errors.New("the secrets cache is encrypted with your own key, but none is configured (set age.identity, age.identity_command or gpg.recipients)")

// ErrUnreadableCache marks a cache that exists but is of no use, as after a change
// of identity. The next fetch replaces it.
var ErrUnreadableCache = errors.New("the secrets cache cannot be read")

// errUnencryptedCache marks a cache written in the clear by an older mate. Its
// contents are never parsed or echoed.
var errUnencryptedCache = fmt.Errorf("%w: it is not encrypted (written by an older mate)", ErrUnreadableCache)

// errNoCache means mate secrets update has never run on this machine.
var errNoCache = errors.New("no secrets cache found (run 'mate secrets update')")

// CacheKey names a secret. A provider whose item says it all, such as a command,
// leaves Type and Field empty.
type CacheKey struct {
	Provider string `json:"provider"`
	Item     string `json:"item"`
	Type     string `json:"type"`
	Field    string `json:"field"`
}

func (k CacheKey) String() string {
	if k.Type == "" {
		return k.Provider + ":" + k.Item
	}
	return fmt.Sprintf("%s:%s:%s:%s", k.Provider, k.Item, k.Type, k.Field)
}

// Label is the key as the mate secrets commands list it.
func (k CacheKey) Label() string {
	if k.Type == "" {
		return k.Item
	}
	return fmt.Sprintf("%s/%s/%s", k.Item, k.Type, k.Field)
}

type CachedValue struct {
	Value     string    `json:"value"`
	FetchedAt time.Time `json:"fetched_at"`
}

type Cache struct {
	FetchedAt time.Time               `json:"fetched_at"`
	Items     map[string]*CachedValue `json:"items"`
}

type Provider interface {
	Name() string
	Available() error
	// Fetch returns the values it found, with an error that has a line for each
	// item it did not find. The values are nil when it could not look at all.
	Fetch(items []FetchItem) (map[string]string, error)
}

// Loginer is a Provider that can log in on the terminal. Login does nothing when
// someone already is.
type Loginer interface {
	Login() error
}

type FetchItem struct {
	Key      CacheKey
	Item     string
	Type     string
	Field    string
	Filename string
}

type ProgressFunc func(key CacheKey, changed bool)

type Manager struct {
	providers  map[string]Provider
	enc        *encrypt.Encryptor
	cache      *Cache
	cachePath  string
	onProgress ProgressFunc
}

// NewManager creates a manager whose cache is encrypted to, and decrypted with,
// the identities enc was configured with -- whether they came from age.identity,
// age.identity_command or gpg. enc may be nil when neither is configured; the
// manager then refuses to read or write the cache. keepassxc may be nil too.
func NewManager(enc *encrypt.Encryptor, cachePath string, keepassxc *config.KeePassXCConfig) (*Manager, error) {
	m := &Manager{
		providers: make(map[string]Provider),
		enc:       enc,
	}

	if cachePath != "" {
		m.cachePath = expandPath(cachePath)
	} else {
		stateDir, err := defaultCacheDir()
		if err != nil {
			return nil, err
		}
		m.cachePath = filepath.Join(stateDir, "secrets.age")
	}

	m.providers["bitwarden"] = NewBitwardenProvider()
	m.providers[commandProvider] = CommandProvider{}
	m.providers["onepassword"] = &OnePasswordProvider{}
	m.providers["keepassxc"] = newKeePassXCProvider(keepassxc)

	return m, nil
}

func (m *Manager) SetProgress(fn ProgressFunc) {
	m.onProgress = fn
}

// Fetch caches the values of items. When some cannot be found it caches the
// others and returns both the result and an error that names each.
func (m *Manager) Fetch(items []FetchItem) (*FetchResult, error) {
	result := &FetchResult{}

	// Check before contacting any provider: without an identity the values
	// could not be stored, so fetching them would only unlock the vault for
	// nothing.
	if !m.canUseCache() {
		return nil, ErrNoIdentity
	}
	if err := m.enc.LoadIdentity(); err != nil {
		return nil, err
	}

	cache := &Cache{Items: make(map[string]*CachedValue)}
	unreadable := m.loadCache()
	switch {
	case unreadable == nil:
		cache = m.cache
	case errors.Is(unreadable, errNoCache):
		unreadable = nil
	case !errors.Is(unreadable, ErrUnreadableCache):
		return nil, unreadable
	}

	// Group items by provider
	byProvider := make(map[string][]FetchItem)
	for _, item := range items {
		byProvider[item.Key.Provider] = append(byProvider[item.Key.Provider], item)
	}

	var failed error
	// Sorted, so that prompts come in the same order every time.
	for _, providerName := range slices.Sorted(maps.Keys(byProvider)) {
		provItems := byProvider[providerName]
		// One provider that fails must not cost what the others found.
		provider, err := m.provider(providerName)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}

		values, err := provider.Fetch(provItems)
		if values == nil && err != nil {
			failed = errors.Join(failed, fmt.Errorf("fetching from %s: %w", providerName, err))
			continue
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("could not fetch %d of %d secrets from %s:\n%s",
				len(provItems)-len(values), len(provItems), providerName, util.IndentLines(2, err.Error())))
		}

		now := time.Now()
		for _, item := range provItems {
			keyStr := item.Key.String()
			value, ok := values[keyStr]
			if !ok {
				continue
			}
			old, exists := cache.Items[keyStr]
			changed := !exists || old.Value != value
			if changed {
				result.Changed++
			}
			cache.Items[keyStr] = &CachedValue{
				Value:     value,
				FetchedAt: now,
			}
			result.Total++

			if m.onProgress != nil {
				m.onProgress(item.Key, changed)
			}
		}
	}

	if result.Total > 0 {
		if unreadable != nil {
			fmt.Fprintf(os.Stderr, "%s replacing %s: %v\n", color.YellowString("Warning:"), util.ShortenPath(m.cachePath), unreadable)
		}
		cache.FetchedAt = time.Now()
		m.cache = cache
		if err := m.saveCache(); err != nil {
			return nil, fmt.Errorf("saving cache: %w", err)
		}
	}

	result.Unchanged = result.Total - result.Changed
	// At info the log records what changed, and a fetch that changed no secret changed nothing.
	level := slog.LevelInfo
	if result.Changed == 0 {
		level = slog.LevelDebug
	}
	slog.Log(context.Background(), level, "secrets fetched", "total", result.Total, "changed", result.Changed)
	return result, failed
}

func (m *Manager) provider(name string) (Provider, error) {
	provider, ok := m.providers[name]
	if !ok {
		return nil, fmt.Errorf("unknown provider: %s", name)
	}
	if err := provider.Available(); err != nil {
		return nil, fmt.Errorf("provider %s not available: %w", name, err)
	}
	return provider, nil
}

// GetLive reads a secret straight from its provider, logging in first when
// nobody is. It never touches the cache: mate init needs secrets before the
// key that encrypts the cache exists.
func (m *Manager) GetLive(key CacheKey) (string, error) {
	provider, err := m.provider(key.Provider)
	if err != nil {
		return "", err
	}
	if l, ok := provider.(Loginer); ok {
		if err := l.Login(); err != nil {
			return "", err
		}
	}

	item := FetchItem{Key: key, Item: key.Item, Type: key.Type, Field: key.Field}
	if key.Type == "attachment" {
		item.Filename = key.Field
	}
	values, err := provider.Fetch([]FetchItem{item})
	if err != nil {
		return "", fmt.Errorf("fetching from %s: %w", key.Provider, err)
	}
	return values[key.String()], nil
}

// NotCachedError reports secrets missing from the cache. The fix is always
// 'mate secrets update', so the CLI recognises it and prints that instead of the
// template and scanning context it was wrapped in.
type NotCachedError struct {
	Keys []CacheKey
}

// NotCached is a NotCachedError for items.
func NotCached(items []FetchItem) error {
	e := &NotCachedError{}
	for _, item := range items {
		e.Keys = append(e.Keys, item.Key)
	}
	return e
}

func (e *NotCachedError) Error() string {
	if len(e.Keys) == 1 {
		return fmt.Sprintf("secret not cached: %s (run 'mate secrets update')", e.Keys[0])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d secrets not cached (run 'mate secrets update'):", len(e.Keys))
	for _, k := range e.Keys {
		fmt.Fprintf(&b, "\n  %s", k)
	}
	return b.String()
}

func (m *Manager) Get(key CacheKey) (string, error) {
	if err := m.loadCache(); errors.Is(err, errNoCache) {
		return "", &NotCachedError{Keys: []CacheKey{key}}
	} else if err != nil {
		return "", withFix(err)
	}

	cached, ok := m.cache.Items[key.String()]
	if !ok {
		return "", &NotCachedError{Keys: []CacheKey{key}}
	}
	return cached.Value, nil
}

// Missing returns the items that the cache does not hold: all of them without a
// cache, and also, with an ErrUnreadableCache, when it cannot be read.
func (m *Manager) Missing(items []FetchItem) ([]FetchItem, error) {
	if len(items) == 0 {
		return nil, nil
	}
	err := m.loadCache()
	switch {
	case errors.Is(err, errNoCache), errors.Is(err, ErrNoIdentity):
		err = nil
	case errors.Is(err, ErrUnreadableCache):
		err = withFix(err)
	case err != nil:
		return nil, fmt.Errorf("reading the secrets cache: %w", err)
	}

	cached := m.ListCached()
	var missing []FetchItem
	for _, item := range items {
		if _, ok := cached[item.Key.String()]; !ok {
			missing = append(missing, item)
		}
	}
	return missing, err
}

func withFix(err error) error {
	if errors.Is(err, ErrUnreadableCache) {
		return fmt.Errorf("%w (run 'mate secrets update' to replace it)", err)
	}
	return err
}

func (m *Manager) ListCached() map[string]*CachedValue {
	_ = m.loadCache()
	if m.cache == nil {
		return nil
	}
	return m.cache.Items
}

func (m *Manager) CachePath() string {
	return m.cachePath
}

func (m *Manager) canUseCache() bool {
	return m.enc != nil && m.enc.CanDecrypt()
}

func (m *Manager) loadCache() error {
	if m.cache != nil {
		return nil
	}

	if !m.canUseCache() {
		return ErrNoIdentity
	}

	data, err := os.ReadFile(m.cachePath)
	if err != nil {
		if os.IsNotExist(err) {
			return errNoCache
		}
		return err
	}

	// Older versions wrote the cache as plain JSON when no age.identity was
	// set. Handing that to age fails with an error quoting the first line of
	// the file -- the secrets themselves -- so recognise it up front and never
	// let its contents reach an error message.
	if !encrypt.IsEncrypted(data) {
		return errUnencryptedCache
	}

	plaintext, err := m.enc.Decrypt(data)
	// Not the cache's fault: a cancelled PIN prompt must not get it replaced.
	if errors.Is(err, encrypt.ErrIdentity) || errors.Is(err, encrypt.ErrGPG) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadableCache, err)
	}

	cache := &Cache{}
	if err := json.Unmarshal(plaintext, cache); err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadableCache, err)
	}
	m.cache = cache
	return nil
}

func (m *Manager) saveCache() error {
	if err := os.MkdirAll(filepath.Dir(m.cachePath), 0700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(m.cache, "", "  ")
	if err != nil {
		return err
	}

	ciphertext, err := m.enc.EncryptToIdentity(data)
	if err != nil {
		return fmt.Errorf("encrypting secrets cache: %w", err)
	}
	return os.WriteFile(m.cachePath, ciphertext, 0600)
}

// Rekey reads the cache with the current key. The function it returns writes the
// cache again with the key of enc, and does nothing when there is no cache.
func (m *Manager) Rekey() (func(enc *encrypt.Encryptor) error, error) {
	err := m.loadCache()
	if errors.Is(err, errNoCache) || errors.Is(err, ErrNoIdentity) {
		return func(*encrypt.Encryptor) error { return nil }, nil
	}
	if err != nil {
		return nil, withFix(err)
	}
	return func(enc *encrypt.Encryptor) error {
		m.enc = enc
		return m.saveCache()
	}, nil
}

type FetchResult struct {
	Total     int
	Changed   int
	Unchanged int
}

func defaultCacheDir() (string, error) {
	stateDir := os.Getenv("XDG_STATE_HOME")
	if stateDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		stateDir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateDir, "statemate"), nil
}

func expandPath(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, path[2:])
	}
	return path
}
