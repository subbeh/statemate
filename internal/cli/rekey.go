package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/profile"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/secrets"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/util"
)

var rekeyCmd = &cobra.Command{
	Use:   "rekey [key]",
	Short: "Replace the age or gpg key",
	Long: `Replace the key that #enc files are encrypted to, and re-encrypt them all.

Give the new key as an age public key or a full gpg fingerprint; moving from one
tool to the other works too. mate must be able to decrypt with the new key on this
machine: an age key has to be in the identity file, next to the old one, or be
printed by identity_command along with it. A gpg key has to be in the keyring or
on a card.

With --generate, mate creates a post-quantum age key and adds it to the identity
file. With identity_command it only writes the key to a new file, and says how to
go on.

This changes the recipients in mate.yaml, every #enc file in the repository and
in the sources, var_files and includes outside it, and the secrets cache. With
several recipients it asks which one to replace.

Every file is decrypted and encrypted again in memory first, so when one fails,
nothing has changed. Then mate says what it will change and asks before it does;
--yes skips that question, and is needed without a terminal.

After an interruption every file can still be read, and running the same command
again finishes the job. The old key is never deleted, and nothing is committed.`,
	Example: `  mate rekey --generate
  mate rekey --generate --dry-run
  mate rekey 0123456789ABCDEF0123456789ABCDEF01234567`,
	Args:              cobra.MaximumNArgs(1),
	RunE:              runRekey,
	ValidArgsFunction: cobra.NoFileCompletions,
}

func init() {
	rekeyCmd.Flags().Bool("generate", false, "create a post-quantum age key and switch to it")
	rekeyCmd.Flags().Bool("dry-run", false, "list the files that would be re-encrypted, and change nothing")
	rekeyCmd.Flags().BoolP("yes", "y", false, "make the changes without asking")
	rootCmd.AddCommand(rekeyCmd)
}

func runRekey(cmd *cobra.Command, args []string) error {
	generate, _ := cmd.Flags().GetBool("generate")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	yes, _ := cmd.Flags().GetBool("yes")
	if generate == (len(args) == 1) {
		return errors.New("give either the new key or --generate")
	}

	cfgPath, _ := cmd.Flags().GetString("config")
	if cfgPath == "" {
		var err error
		if cfgPath, err = config.FindConfig(); err != nil {
			return err
		}
	}
	// The profile's env may be what gpg or identity_command needs.
	profileName, _ := cmd.Flags().GetString("profile")
	cfg, _, err := plan.LoadConfig(cfgPath, profileName)
	if err != nil {
		return err
	}
	if config.LocalKeys() {
		return fmt.Errorf("%s sets age, gpg or encrypt_with, which replaces what mate.yaml says: change the key by hand", util.ShortenPath(config.LocalConfigPath()))
	}
	enc, err := cfg.Encryptor()
	if err != nil {
		return fmt.Errorf("invalid encryption config: %w", err)
	}

	tool, key := "age", ""
	if !generate {
		if tool, key, err = parseKey(args[0]); err != nil {
			return err
		}
	}
	paths, err := encryptedFiles(cfg)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Printf("Would re-encrypt %d file(s):\n", len(paths))
		for _, p := range paths {
			fmt.Printf("  %s\n", util.ShortenPath(p))
		}
		return nil
	}

	defaultIdentity := filepath.Join(filepath.Dir(config.LocalConfigPath()), "key.txt")
	if generate && cfg.Age != nil && cfg.Age.IdentityCommand != "" {
		return generateForCommand(filepath.Join(filepath.Dir(defaultIdentity), "new-key.txt"))
	}

	// Before anything that may ask for a PIN.
	if !yes && !scripts.IsInteractive() {
		return errors.New("there is no terminal to ask on: pass --yes to replace the key without asking")
	}

	files, err := decryptAll(paths, enc)
	if err != nil {
		return err
	}

	// The new key's private half, until it is in the identity file.
	var generated *age.HybridIdentity
	var keyFile string
	if generate {
		if key, err = unfinishedKey(cfg, enc, files); err != nil {
			return err
		}
		if key != "" {
			fmt.Println("Some files are not encrypted to the key in mate.yaml, as after an interrupted run. This finishes that and creates no new key.")
		} else {
			if keyFile, err = identityFile(cfg, defaultIdentity); err != nil {
				return err
			}
			if generated, err = age.GenerateHybridIdentity(); err != nil {
				return err
			}
			key = generated.Recipient().String()
		}
	}

	recipients, err := newRecipients(cfg, tool, key)
	if err != nil {
		return err
	}
	oldConfig, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	newConfig, err := config.SetRecipients(cfgPath, oldConfig, tool, recipients, util.ShortenPath(defaultIdentity))
	if err != nil {
		return err
	}

	next, err := nextEncryptor(enc, tool, key, recipients, generated)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.ciphertext, err = next.Encrypt(f.plaintext); err != nil {
			return fmt.Errorf("encrypting %s: %w", util.ShortenPath(f.path), err)
		}
		// gpg could ask for a PIN or a touch each time; nextEncryptor has tried its key.
		if tool == "gpg" {
			continue
		}
		if _, err := next.Decrypt(f.ciphertext); err != nil {
			return fmt.Errorf("%s cannot be read back with the new key: %w", util.ShortenPath(f.path), err)
		}
	}

	saveCache := func(*encrypt.Encryptor) error { return nil }
	if mgr, err := secrets.NewManager(enc, cfg.SecretsCache, cfg.KeePassXC); err == nil {
		save, err := mgr.Rekey()
		switch {
		case err == nil:
			saveCache = save
		case errors.Is(err, secrets.ErrUnreadableCache):
			fmt.Fprintf(os.Stderr, "%s %v\n", color.YellowString("Warning:"), err)
		default:
			return fmt.Errorf("reading the secrets cache: %w", err)
		}
	}

	fmt.Println("\nThis will:")
	if generated != nil {
		fmt.Printf("  - add a new age key to %s\n", util.ShortenPath(keyFile))
	}
	if !bytes.Equal(oldConfig, newConfig) {
		fmt.Printf("  - change the recipients in %s\n", util.ShortenPath(cfgPath))
	}
	fmt.Printf("  - re-encrypt %d file(s) and the secrets cache to %s\n", len(files), shortKey(key))
	if !yes {
		ok, err := util.Confirm("Continue? [y/N]: ", false)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("nothing was changed")
		}
	}

	// Nothing has changed up to here. The key goes first and the files last, so
	// that whatever is on disk can be read, and a file that is left with the old key
	// shows an interrupted run.
	if err := func() error {
		if generated != nil {
			if err := appendKey(keyFile, generated); err != nil {
				return err
			}
		}
		if !bytes.Equal(oldConfig, newConfig) {
			if err := rewrite(cfgPath, newConfig); err != nil {
				return err
			}
		}
		if err := saveCache(next); err != nil {
			return err
		}
		for _, f := range files {
			if err := rewrite(f.path, f.ciphertext); err != nil {
				return err
			}
			slog.Info("source", "action", "rekey", "path", f.path)
		}
		return nil
	}(); err != nil {
		return fmt.Errorf("%w (every file can still be read: run the command again to finish)", err)
	}

	fmt.Printf("Re-encrypted %d file(s) to %s\n", len(files), shortKey(key))
	printRekeySteps(tool, keyFile, defaultIdentity)
	return nil
}

func printRekeySteps(tool, keyFile, defaultIdentity string) {
	fmt.Println("\n" + bold("Left to do:"))
	if keyFile != "" {
		fmt.Printf("  - Back up the new key, which is the last one in %s\n", util.ShortenPath(keyFile))
		if os.Getenv("STATEMATE_KEY_FILE") != "" {
			fmt.Printf("  - Put it where age in mate.yaml looks for it too, before you unset STATEMATE_KEY_FILE\n")
		}
	} else if tool == "age" {
		fmt.Println("  - Make sure that the new key is backed up")
	}
	fmt.Println("  - Give your other machines the new key before they pull this")
	fmt.Println("  - Commit mate.yaml and the #enc files")
	fmt.Println("  - Run mate apply: until then, mate status lists the #enc files as changed")
	fmt.Println("  - Keep the old key somewhere safe, to read old commits")
}

// parseKey tells which tool a new key is for. The error leaves the key out, which
// could be a private one.
func parseKey(arg string) (tool, key string, err error) {
	arg = strings.TrimSpace(arg)
	if config.IsGPGFingerprint(arg) {
		return "gpg", strings.ToUpper(arg), nil
	}
	if _, err := encrypt.NewAgeEncryptor("", "", []string{arg}); err != nil || arg == "" {
		return "", "", errors.New("the new key must be an age public key (age1…) or a full gpg fingerprint (see 'gpg --list-keys')")
	}
	return "age", arg, nil
}

// encryptedFiles returns every #enc file in the repository, whatever profile it is
// for, and in the sources, var_files and includes that lie outside it.
func encryptedFiles(cfg *config.Config) ([]string, error) {
	repo := resolveSymlinks(cfg.SourceDir())
	roots := append([]string{repo}, cfg.ResolveSourcePaths(profile.AllSources(cfg))...)
	refs := slices.Concat(cfg.VarFiles, cfg.Include)
	for _, p := range cfg.Profiles {
		if p != nil {
			refs = append(refs, p.Include...)
		}
	}
	for _, ref := range refs {
		path := cfg.ResolveRelPath(ref)
		if _, err := os.Stat(path); err != nil {
			path = util.EncryptedVariant(path)
		}
		if path != "" {
			roots = append(roots, path)
		}
	}

	var paths []string
	for _, root := range roots {
		info, err := os.Stat(root)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		// A file is looked at under its own name, which has the #enc.
		if info.IsDir() {
			root = resolveSymlinks(root)
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				// Another checkout in the repository, such as a git worktree, has its own
				// mate.yaml. One inside a source is deployed with it.
				if d.Name() == ".git" || root == repo && path != root && hasGit(path) {
					return filepath.SkipDir
				}
				return nil
			}
			_, attrs := source.ParseAttrs(d.Name())
			if !attrs.Encrypted || attrs.Symlink {
				return nil
			}
			// A symlink is read through, so the file it points to is the encrypted one.
			path = resolveSymlinks(path)
			if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() {
				return nil
			}
			paths = append(paths, path)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("looking for #enc files: %w", err)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

// hasGit reports whether dir is a git checkout: .git is a file in a worktree or submodule.
func hasGit(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

type rekeyFile struct {
	path                       string
	old, plaintext, ciphertext []byte
}

// decryptAll names every file that cannot be decrypted, not only the first.
func decryptAll(paths []string, enc *encrypt.Encryptor) ([]*rekeyFile, error) {
	var files []*rekeyFile
	var failed []error
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !encrypt.IsEncrypted(data) {
			failed = append(failed, fmt.Errorf("%s: marked #enc but not encrypted", util.ShortenPath(path)))
			continue
		}
		plaintext, err := enc.Decrypt(data)
		// These fail for every file, and could prompt for each.
		if errors.Is(err, encrypt.ErrIdentity) || errors.Is(err, encrypt.ErrGPG) {
			return nil, fmt.Errorf("decrypting %s: %w", util.ShortenPath(path), err)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", util.ShortenPath(path), err))
			continue
		}
		files = append(files, &rekeyFile{path: path, old: data, plaintext: plaintext})
	}
	if len(failed) > 0 {
		return nil, fmt.Errorf("nothing was changed, since these files cannot be decrypted:\n%w", errors.Join(failed...))
	}
	return files, nil
}

// unfinishedKey returns this machine's key in age.recipients when it cannot read
// every file, which is how an interrupted run leaves them, or "".
func unfinishedKey(cfg *config.Config, enc *encrypt.Encryptor, files []*rekeyFile) (string, error) {
	tool, err := cfg.EncryptsWith()
	if err != nil || tool != "age" {
		return "", err
	}
	for _, r := range cfg.Recipients("age") {
		own, err := enc.Age.ForKey(r, []string{r})
		if err != nil {
			continue
		}
		for _, f := range files {
			if !encrypt.IsAgeFile(f.old) {
				return r, nil
			}
			if _, err := own.Decrypt(f.old); err != nil {
				return r, nil
			}
		}
	}
	return "", nil
}

// identityFile returns the file that a generated key is added to.
func identityFile(cfg *config.Config, defaultIdentity string) (string, error) {
	switch {
	case cfg.Age == nil:
		return defaultIdentity, nil
	case cfg.Age.Identity == "":
		return "", errors.New("age.identity is not set: name the file for the new key there")
	case strings.HasPrefix(cfg.Age.Identity, "AGE-SECRET-KEY-"):
		return "", errors.New("age.identity holds the key itself: put it in a file, and set age.identity to its path")
	}
	return util.AbsPath(cfg.Age.Identity)
}

// newRecipients returns the recipients with key in place of the one it replaces. A
// key that is one already replaces nothing, as when a run is finished.
func newRecipients(cfg *config.Config, tool, key string) ([]string, error) {
	current, err := cfg.EncryptsWith()
	if err != nil {
		return nil, err
	}
	old := cfg.Recipients(current)
	if tool == current && slices.ContainsFunc(old, func(r string) bool { return strings.EqualFold(r, key) }) {
		return old, nil
	}
	if len(old) <= 1 {
		return []string{key}, nil
	}

	fmt.Printf("mate.yaml has %d recipients:\n", len(old))
	for i, r := range old {
		fmt.Printf("  %d. %s\n", i+1, shortKey(r))
	}
	reason := ""
	switch {
	case tool != current:
		reason = "files are encrypted with either age or gpg"
	case tool == "age" && encrypt.IsPostQuantum(key) != encrypt.IsPostQuantum(old[0]):
		reason = "age does not allow post-quantum and classic keys together"
	}
	if !scripts.IsInteractive() {
		return nil, errors.New("mate.yaml has several recipients: run this in a terminal, to see what is replaced")
	}
	if reason != "" {
		fmt.Printf("The new key replaces all of them, since %s.\nUntil your other machines have the new key, they cannot read the files.\n", reason)
		return []string{key}, nil
	}

	fmt.Printf("Replace which one? [1-%d]: ", len(old))
	answer, err := util.ReadLine()
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(answer))
	if err != nil || n < 1 || n > len(old) {
		return nil, errors.New("nothing was changed: that is not one of the recipients")
	}
	recipients := slices.Clone(old)
	recipients[n-1] = key
	return recipients, nil
}

// nextEncryptor encrypts to recipients and decrypts with the new key alone, which it
// checks to be on this machine. generated is nil for a key that exists already.
func nextEncryptor(enc *encrypt.Encryptor, tool, key string, recipients []string, generated *age.HybridIdentity) (*encrypt.Encryptor, error) {
	next := &encrypt.Encryptor{With: tool}
	fail := func(err error) (*encrypt.Encryptor, error) {
		return nil, fmt.Errorf("the new key cannot be used on this machine: %w", err)
	}

	if tool == "gpg" {
		probe := encrypt.NewGPG([]string{key})
		message, err := probe.Encrypt([]byte("mate"))
		if err == nil {
			_, err = probe.Decrypt(message)
		}
		if err != nil {
			return fail(err)
		}
		next.GPG = encrypt.NewGPG(recipients)
		return next, nil
	}

	var current *encrypt.AgeEncryptor
	var err error
	if generated != nil {
		current, err = encrypt.NewAgeEncryptor(generated.String(), "", nil)
	} else if enc != nil {
		current = enc.Age
	}
	if err == nil {
		next.Age, err = current.ForKey(key, recipients)
	}
	if err != nil {
		return fail(err)
	}
	return next, nil
}

// generateForCommand writes a new key to path, for the user to store where
// identity_command finds it.
func generateForCommand(path string) error {
	next := fmt.Sprintf(`  1. Store the key so that identity_command prints both the old key and this one
  2. Run: mate rekey "$(sed -n 's/^# public key: //p' %s)"
  3. Delete %[1]s`, util.ShortenPath(path))
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s holds a key from an earlier run. Delete it if you did use or do not want that key, or go on with it:\n%s", util.ShortenPath(path), next)
	}
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return err
	}
	if err := appendKey(path, id); err != nil {
		return err
	}
	fmt.Printf("Wrote a new key to %s. Nothing is encrypted to it yet.\n\n%s\n%s\n", util.ShortenPath(path), bold("Left to do:"), next)
	return nil
}

// appendKey adds id to the key file at path, in the format of age-keygen.
func appendKey(path string, id *age.HybridIdentity) error {
	path = resolveSymlinks(path)
	mode := os.FileMode(0600)
	data, err := os.ReadFile(path)
	if err == nil {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		data = append(data, '\n')
	}
	data = fmt.Appendf(data, "# created: %s\n# public key: %s\n%s\n", time.Now().Format(time.RFC3339), id.Recipient(), id)
	if err := writeFileAtomic(path, data, mode); err != nil {
		return fmt.Errorf("adding the new key to %s: %w", util.ShortenPath(path), err)
	}
	slog.Info("wrote", "target", path)
	return nil
}

// rewrite replaces the content of an existing file and keeps its mode.
func rewrite(path string, data []byte) error {
	path = resolveSymlinks(path)
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, info.Mode().Perm())
}

// shortKey shortens a post-quantum public key, which is about 2000 characters long.
func shortKey(key string) string {
	if len(key) <= 70 {
		return key
	}
	return key[:16] + "…" + key[len(key)-8:]
}
