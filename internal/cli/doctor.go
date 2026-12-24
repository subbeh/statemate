package cli

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/packages"
	"github.com/subbeh/statemate/internal/profile"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/util"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check configuration and dependencies",
	Long: `Check that the configuration loads and validates, that every source directory
exists, that every active hook matches some managed file, that every #enc
file in any source really is encrypted, that the age and gpg keys work, and
which package managers are available.

Exits 1 if any check reports an error. Run it first when something behaves
unexpectedly.`,
	RunE: runDoctor,
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}

func runDoctor(cmd *cobra.Command, args []string) error {
	fmt.Println(bold("Statemate Doctor"))
	fmt.Println(bold("================"))
	fmt.Println()

	issues := 0

	cfgPath, _ := cmd.Flags().GetString("config")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Printf("%s Configuration: %v\n", tag("ERROR"), err)
		issues++
	} else {
		fmt.Println(tag("OK"), "Configuration loaded")

		if err := cfg.Validate(); err != nil {
			fmt.Printf("%s Configuration validation: %v\n", tag("ERROR"), err)
			issues++
		} else {
			fmt.Println(tag("OK"), "Configuration valid")
		}

		for _, source := range cfg.AbsoluteSources() {
			if info, err := os.Stat(source); err != nil {
				fmt.Printf("%s Source directory missing: %s\n", tag("ERROR"), source)
				issues++
			} else if !info.IsDir() {
				fmt.Printf("%s Source is not a directory: %s\n", tag("ERROR"), source)
				issues++
			} else {
				fmt.Printf("%s Source directory: %s\n", tag("OK"), source)
			}
		}
	}

	if cfg != nil {
		issues += checkHooks(cmd, cfg)
		issues += checkEncrypted(cfg)
	}

	fmt.Println()
	fmt.Println(bold("Dependencies:"))

	if cfg != nil {
		var checks []func(*config.Config) (level, msg string)
		if cfg.Age != nil || cfg.GPG == nil {
			checks = append(checks, ageStatus)
		}
		if cfg.GPG != nil {
			checks = append(checks, gpgStatus)
		}
		for _, check := range checks {
			level, msg := check(cfg)
			fmt.Println(tag(level), msg)
			if level == "ERROR" {
				issues++
			}
		}
	}

	if _, err := exec.LookPath("diff"); err != nil {
		fmt.Println(tag("WARN"), "diff not found (diff output unavailable)")
	} else {
		fmt.Println(tag("OK"), "diff")
	}

	fmt.Println()
	fmt.Println(bold("Package Managers:"))

	aurHelper := ""
	if cfg != nil {
		aurHelper = cfg.AURHelper
	}
	managers := packages.GetAvailableManagersWithHelper(aurHelper)
	if len(managers) == 0 {
		fmt.Println(tag("WARN"), "No package managers found")
	} else {
		for _, m := range managers {
			fmt.Printf("%s %s\n", tag("OK"), m.Name())
		}
	}

	fmt.Println()
	if issues > 0 {
		fmt.Println(color.RedString("Found %d issue(s)", issues))
		os.Exit(1)
	} else {
		fmt.Println(color.GreenString("No issues found"))
	}

	return nil
}

// tag colors a check's [OK], [WARN] or [ERROR] label.
func tag(level string) string {
	switch level {
	case "OK":
		return color.GreenString("[OK]")
	case "WARN":
		return color.YellowString("[WARN]")
	default:
		return color.RedString("[ERROR]")
	}
}

// checkHooks reports hooks that fail to load, and warns about active hooks
// whose patterns match none of the managed files -- usually a typo.
func checkHooks(cmd *cobra.Command, cfg *config.Config) int {
	env, err := loadHookEnv(cmd, config.KeepIdentity(cfg))
	if err != nil {
		fmt.Println()
		fmt.Println(bold("Hooks:"))
		fmt.Printf("%s %v\n", tag("ERROR"), err)
		return 1
	}
	if len(env.set) == 0 {
		return 0
	}

	fmt.Println()
	fmt.Println(bold("Hooks:"))

	matched := make(map[string]bool)
	for _, t := range env.set.Trigger(hookChanges(env.files, env.sourcePaths), env.profileChain) {
		matched[t.Name] = true
	}
	for _, h := range env.set {
		switch {
		case !h.IsEnabled(), !h.ActiveFor(env.profileChain):
			continue
		case matched[h.Name]:
			fmt.Printf("%s %s\n", tag("OK"), h.Name)
		default:
			fmt.Printf("%s %s matches no managed files\n", tag("WARN"), h.Name)
		}
	}
	return 0
}

// gpgStatus reports whether gpg can encrypt and has a secret key. It decrypts
// nothing, so it asks for no PIN.
func gpgStatus(cfg *config.Config) (level, msg string) {
	enc, err := cfg.Encryptor()
	if err == nil {
		_, err = enc.Encrypt(nil)
	}
	if err != nil {
		return "ERROR", fmt.Sprintf("gpg: files cannot be encrypted: %v", err)
	}
	if _, err := enc.GPG.SecretKeys(); err != nil {
		return "WARN", fmt.Sprintf("gpg: %v (#enc files encrypted with gpg cannot be deployed)", err)
	}
	return "OK", "gpg: recipients and secret key"
}

// ageStatus reports whether encryption works with the configured keys. age is
// built into mate, so the age binary being installed or not says nothing; what
// matters is whether the identity loads and both halves are present.
func ageStatus(cfg *config.Config) (level, msg string) {
	if cfg.Age == nil || (cfg.Age.Identity == "" && cfg.Age.IdentityCommand == "" && len(cfg.Age.Recipients) == 0) {
		return "OK", "age: not configured (no #enc files or secrets cache)"
	}
	enc, err := cfg.Encryptor()
	if err == nil {
		err = enc.Age.LoadIdentity()
	}
	if err != nil {
		return "ERROR", fmt.Sprintf("age: %v", err)
	}
	switch {
	case !enc.Age.CanDecrypt():
		return "WARN", "age: recipients but no identity (#enc files cannot be deployed, secrets cannot be fetched)"
	case !enc.Age.CanEncrypt() && cfg.GPG != nil:
		return "OK", "age: identity only, to decrypt with"
	case !enc.Age.CanEncrypt():
		return "WARN", "age: identity but no recipients (files cannot be encrypted)"
	}
	return "OK", "age: identity and recipients"
}

// checkEncrypted reports #enc files whose content is not encrypted,
// meaning the plaintext is committed. It covers every source of every profile,
// since a plaintext secret is committed no matter which machine it is for, and it
// needs no identity: the age or gpg header is enough.
func checkEncrypted(cfg *config.Config) int {
	scanner := source.NewScannerWithIgnore(cfg.TargetBase, cfg.SourceDir(), nil, cfg.Ignore)
	tree, err := scanner.Scan(cfg.ResolveSourcePaths(profile.AllSources(cfg)))
	if err != nil {
		fmt.Println()
		fmt.Println(bold("Encrypted files:"))
		fmt.Printf("%s scanning sources: %v\n", tag("ERROR"), err)
		return 1
	}

	checked := 0
	var plain []string
	for _, e := range tree.Files() {
		if !e.Attrs.Encrypted || e.Generated {
			continue
		}
		checked++
		if data, err := os.ReadFile(e.SourcePath); err != nil || !encrypt.IsEncrypted(data) {
			plain = append(plain, e.SourcePath)
		}
	}
	if checked == 0 {
		return 0
	}

	fmt.Println()
	fmt.Println(bold("Encrypted files:"))
	for _, p := range plain {
		fmt.Printf("%s %s is marked #enc but is not encrypted\n", tag("ERROR"), util.ShortenPath(p))
	}
	if len(plain) == 0 {
		fmt.Printf("%s %d #enc file(s) encrypted\n", tag("OK"), checked)
	}
	return len(plain)
}
