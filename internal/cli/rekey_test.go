package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/encrypt/gpgtest"
)

type rekeyRepo struct {
	*hookRepo
	t *testing.T
	// key is the identity file, and enc what the files are encrypted with at first.
	key string
	enc *encrypt.AgeEncryptor
}

// rekeyFiles are the #enc files of a rekeyRepo: one for every way to refer to them.
var rekeyFiles = map[string]string{
	"app/.config/app/secret#enc#perm:600":     "app\n",
	"laptop/.config/laptop#enc":               "profile\n",
	"inc.yaml#enc":                            "variables: {a: 1}\n",
	".matedata/vars.yaml#enc":                 "b: 2\n",
	".matedata/not-referenced-by-any.txt#enc": "c\n",
}

// newRekeyRepo is newHookRepo with rekeyFiles, encrypted to a classic key and to extra.
func newRekeyRepo(t *testing.T, extra ...string) *rekeyRepo {
	t.Helper()
	t.Cleanup(func() {
		for _, f := range []string{"generate", "dry-run", "yes"} {
			_ = rekeyCmd.Flags().Set(f, "false")
		}
	})
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	r := &rekeyRepo{hookRepo: newHookRepo(t, ""), t: t}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r.home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(r.home, ".local/state"))
	r.key = filepath.Join(r.home, "key.txt")
	// Without a newline at the end, which the new key must not be glued to.
	writeFile(t, r.key, id.String(), 0600)

	recipients := append([]string{id.Recipient().String()}, extra...)
	writeFile(t, filepath.Join(r.dir, "mate.yaml"), `# comment
sources: [app, other]
profiles:
  laptop: {sources: [laptop]}
include: [inc.yaml]
var_files: [.matedata/vars.yaml]
age:
  identity: "`+r.key+`"
  recipients:
    - `+strings.Join(recipients, "\n    - ")+"\n", 0644)
	if r.enc, err = encrypt.NewAgeEncryptor(id.String(), "", recipients); err != nil {
		t.Fatal(err)
	}
	for path, content := range rekeyFiles {
		r.encrypted(path, content)
	}
	return r
}

func (r *rekeyRepo) encrypted(path, content string) {
	r.t.Helper()
	data, err := r.enc.Encrypt([]byte(content))
	if err != nil {
		r.t.Fatal(err)
	}
	writeFile(r.t, filepath.Join(r.dir, path), string(data), 0600)
}

func (r *rekeyRepo) rekey(args ...string) (string, error) {
	r.t.Helper()
	return r.ask(append(args, "--yes")...)
}

// ask is rekey without --yes.
func (r *rekeyRepo) ask(args ...string) (string, error) {
	r.t.Helper()
	for _, f := range []string{"generate", "dry-run", "yes"} {
		_ = rekeyCmd.Flags().Set(f, "false")
	}
	return execute(r.t, append([]string{"rekey"}, args...)...)
}

func (r *rekeyRepo) read(path string) string {
	r.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// snapshot is every file under the repository and the home directory.
func (r *rekeyRepo) snapshot() string {
	r.t.Helper()
	files := map[string]string{}
	for _, root := range []string{r.dir, r.home} {
		if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				files[path] = r.read(path)
			}
			return err
		}); err != nil {
			r.t.Fatal(err)
		}
	}
	out, _ := json.Marshal(files)
	return string(out)
}

// readable fails the test unless mate can read every file.
func (r *rekeyRepo) readable() {
	r.t.Helper()
	for path, want := range rekeyFiles {
		if got, err := execute(r.t, "cat", filepath.Join(r.dir, path)); err != nil || got != want {
			r.t.Errorf("mate cat %s = %q, %v, want %q", path, got, err, want)
		}
	}
}

// onlyKey fails the test unless identity alone reads every file.
func (r *rekeyRepo) onlyKey(identity string) {
	r.t.Helper()
	enc, err := encrypt.NewAgeEncryptor(identity, "", nil)
	if err != nil {
		r.t.Fatal(err)
	}
	for path, want := range rekeyFiles {
		if got, err := enc.DecryptFile(filepath.Join(r.dir, path)); err != nil || string(got) != want {
			r.t.Errorf("%s with the new key = %q, %v, want %q", path, got, err, want)
		}
	}
}

func TestRekey_Generate(t *testing.T) {
	r := newRekeyRepo(t)
	cache := filepath.Join(r.home, ".local/state/statemate/secrets.age")
	data, err := r.enc.EncryptToIdentity([]byte(`{"items":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, cache, string(data), 0600)

	before := r.snapshot()
	out, err := r.rekey("--generate", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	for path := range rekeyFiles {
		if !strings.Contains(out, path) {
			t.Errorf("--dry-run leaves out %s:\n%s", path, out)
		}
	}
	if r.snapshot() != before {
		t.Error("--dry-run changed something")
	}

	// A file that cannot be decrypted, and one that never was encrypted.
	stranger, _ := age.GenerateX25519Identity()
	other, _ := encrypt.NewAgeEncryptor("", "", []string{stranger.Recipient().String()})
	foreign, _ := other.Encrypt([]byte("x"))
	writeFile(t, filepath.Join(r.dir, "app/foreign#enc"), string(foreign), 0600)
	writeFile(t, filepath.Join(r.dir, "app/plain#enc"), "x", 0600)
	before = r.snapshot()
	if _, err := r.rekey("--generate"); err == nil || !strings.Contains(err.Error(), "foreign#enc") || !strings.Contains(err.Error(), "plain#enc") {
		t.Errorf("err = %v, want it to name both files", err)
	}
	if r.snapshot() != before {
		t.Error("a failed run changed something")
	}
	for _, f := range []string{"foreign", "plain"} {
		if err := os.Remove(filepath.Join(r.dir, "app", f+"#enc")); err != nil {
			t.Fatal(err)
		}
	}

	// An interrupted run: one directory cannot be written.
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	locked := filepath.Join(r.dir, "laptop/.config")
	if err := os.Chmod(locked, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0755) })
	if _, err := r.rekey("--generate"); err == nil || !strings.Contains(err.Error(), "to finish") {
		t.Fatalf("err = %v, want it to say how to finish", err)
	}
	r.readable()
	if err := os.Chmod(locked, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.rekey("--generate"); err != nil {
		t.Fatal(err)
	}
	r.readable()

	keys := regexp.MustCompile(`(?m)^AGE-SECRET-KEY-.*$`).FindAllString(r.read(r.key), -1)
	if len(keys) != 2 || !strings.HasPrefix(keys[1], "AGE-SECRET-KEY-PQ-1") {
		t.Fatalf("the identity file has %d keys, want the old one and one new post-quantum key", len(keys))
	}
	r.onlyKey(keys[1])
	newKey, _ := encrypt.NewAgeEncryptor(keys[1], "", nil)
	if got, err := newKey.DecryptFile(cache); err != nil || !strings.Contains(string(got), "items") {
		t.Errorf("the secrets cache with the new key = %q, %v", got, err)
	}
	if yaml := r.read(filepath.Join(r.dir, "mate.yaml")); !strings.HasPrefix(yaml, "# comment\n") || strings.Count(yaml, "- age1") != 1 || !strings.Contains(yaml, "- age1pq1") {
		t.Errorf("mate.yaml = %s", yaml)
	}
	if info, _ := os.Stat(filepath.Join(r.dir, "app/.config/app/secret#enc#perm:600")); info.Mode().Perm() != 0600 {
		t.Errorf("mode = %v", info.Mode())
	}
}

// Another checkout in the repository keeps its key, unless it is in a source.
// Symlinked files are read through, so what they point to is re-encrypted.
func TestRekey_FindsFiles(t *testing.T) {
	r := newRekeyRepo(t)
	path := func(name string) string { return filepath.Join(r.dir, name) }
	r.encrypted(".worktrees/other/app/f#enc", "other\n")
	writeFile(t, path(".worktrees/other/.git"), "gitdir: x\n", 0644)
	r.encrypted("app/module/f#enc", "module\n")
	writeFile(t, path("app/module/.git"), "gitdir: x\n", 0644)
	r.encrypted("../out/linked.age", "linked\n")
	r.encrypted("../out/vars.age", "c: 3\n")
	for link, to := range map[string]string{"app/linked#enc": "../../out/linked.age", "linked-vars.yaml#enc": "../out/vars.age"} {
		if err := os.Symlink(to, path(link)); err != nil {
			t.Fatal(err)
		}
	}
	other := r.read(path(".worktrees/other/app/f#enc"))

	if _, err := r.rekey("--generate"); err != nil {
		t.Fatal(err)
	}
	if r.read(path(".worktrees/other/app/f#enc")) != other {
		t.Error("re-encrypted a file of another worktree")
	}
	if info, err := os.Lstat(path("app/linked#enc")); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the symlink was replaced: %v, %v", info, err)
	}
	keys := strings.Split(strings.TrimSpace(r.read(r.key)), "\n")
	enc, err := encrypt.NewAgeEncryptor(keys[len(keys)-1], "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"app/module/f#enc": "module\n", "app/linked#enc": "linked\n", "linked-vars.yaml#enc": "c: 3\n"} {
		if got, err := enc.DecryptFile(path(name)); err != nil || string(got) != want {
			t.Errorf("%s with the new key = %q, %v, want %q", name, got, err, want)
		}
	}
}

func TestRekey_SeveralRecipients(t *testing.T) {
	second, _ := age.GenerateX25519Identity()
	r := newRekeyRepo(t, second.Recipient().String())
	classic, _ := age.GenerateX25519Identity()
	hybrid, _ := age.GenerateHybridIdentity()
	mateYAML := filepath.Join(r.dir, "mate.yaml")

	before := r.snapshot()
	if _, err := r.rekey(classic.Recipient().String()); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Errorf("without a terminal: %v", err)
	}
	answerPrompts(t, "1\n")
	if _, err := r.rekey(classic.Recipient().String()); err == nil || !strings.Contains(err.Error(), "does not hold its private key") {
		t.Errorf("a key that is not on this machine: %v", err)
	}
	if r.snapshot() != before {
		t.Error("a failed run changed something")
	}

	writeFile(t, r.key, r.read(r.key)+"\n"+classic.String()+"\n"+hybrid.String()+"\n", 0600)
	answerPrompts(t, "1\n")
	if _, err := r.rekey(classic.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	r.onlyKey(classic.String())
	r.onlyKey(second.String())

	// age cannot mix the kinds, so this one replaces both.
	before = r.snapshot()
	answerPrompts(t, "")
	if _, err := r.rekey(hybrid.Recipient().String()); err == nil || r.snapshot() != before {
		t.Errorf("--yes without a terminal: err = %v, or it replaced every recipient", err)
	}
	for _, answer := range []string{"", "n", "\n"} {
		answerPrompts(t, answer)
		if _, err := r.ask(hybrid.Recipient().String()); err == nil || r.snapshot() != before {
			t.Errorf("answering %q: err = %v, or it changed something", answer, err)
		}
	}
	answerPrompts(t, "y")
	if _, err := r.ask(hybrid.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	r.onlyKey(hybrid.String())
	if yaml := r.read(mateYAML); strings.Count(yaml, "- age1") != 1 {
		t.Errorf("mate.yaml = %s", yaml)
	}
}

func TestRekey_IdentityCommand(t *testing.T) {
	r := newRekeyRepo(t)
	mateYAML := filepath.Join(r.dir, "mate.yaml")
	writeFile(t, mateYAML, strings.Replace(r.read(mateYAML), `identity: "`+r.key, `identity_command: "cat `+r.key, 1), 0644)
	newKey := filepath.Join(r.home, ".config/statemate/new-key.txt")

	repo := r.read(mateYAML)
	if _, err := r.rekey("--generate"); err != nil {
		t.Fatal(err)
	}
	if r.read(mateYAML) != repo {
		t.Error("--generate changed mate.yaml before the key is stored")
	}
	data := r.read(newKey)
	if _, err := r.rekey("--generate"); err == nil || r.read(newKey) != data {
		t.Errorf("a second --generate: err = %v, or it replaced the key", err)
	}

	id, err := age.ParseIdentities(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, r.key, r.read(r.key)+"\n"+data, 0600)
	hybrid := id[0].(*age.HybridIdentity)
	if _, err := r.rekey(hybrid.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	r.onlyKey(hybrid.String())
}

func TestRekey_KeyFileVariable(t *testing.T) {
	r := newRekeyRepo(t)
	other := filepath.Join(r.home, "other.txt")
	old := r.read(r.key)
	writeFile(t, other, old+"\n", 0600)
	t.Setenv("STATEMATE_KEY_FILE", other)
	out, err := r.rekey("--generate")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "STATEMATE_KEY_FILE") || !strings.Contains(r.read(other), "AGE-SECRET-KEY-PQ-1") || r.read(r.key) != old {
		t.Errorf("the key should go to STATEMATE_KEY_FILE, and the output say so: %s", out)
	}
	r.readable()
}

func TestRekey_LocalConfig(t *testing.T) {
	r := newRekeyRepo(t)
	writeFile(t, filepath.Join(r.home, ".config/statemate/config.yaml"), "encrypt_with: age\n", 0644)
	before := r.snapshot()
	if _, err := r.rekey("--generate"); err == nil || !strings.Contains(err.Error(), "config.yaml") || r.snapshot() != before {
		t.Errorf("err = %v, want it to name the local config and change nothing", err)
	}
}

func TestRekey_GPG(t *testing.T) {
	gpgtest.Keyring(t)
	r := newRekeyRepo(t)
	locked := gpgtest.NewKey(t, "locked", "secret")
	first, second := gpgtest.NewKey(t, "first", ""), gpgtest.NewKey(t, "second", "")

	before := r.snapshot()
	if _, err := r.rekey(locked); err == nil || r.snapshot() != before {
		t.Errorf("a gpg key that cannot decrypt: err = %v, or it changed something", err)
	}
	for _, key := range []string{first, second} {
		if _, err := r.rekey(key); err != nil {
			t.Fatal(err)
		}
		r.readable()
		for path := range rekeyFiles {
			if !encrypt.IsGPGFile([]byte(r.read(filepath.Join(r.dir, path)))) {
				t.Errorf("%s is not encrypted with gpg", path)
			}
		}
	}
	gpgtest.DeleteSecretKey(t, first)
	r.readable()

	if _, err := r.rekey("--generate"); err != nil {
		t.Fatal(err)
	}
	gpgtest.DeleteSecretKey(t, second)
	r.readable()
}
