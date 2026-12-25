package cli

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	texttemplate "text/template"
	"unicode/utf8"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/packages"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/secrets"
	"github.com/subbeh/statemate/internal/template"
	"github.com/subbeh/statemate/internal/util"
)

var errNoTerminal = errors.New("mate init needs a terminal to ask questions; re-run with --yes to accept defaults")

func promptErr(err error) error {
	if err == nil || errors.Is(err, util.ErrInterrupted) {
		return err
	}
	return errNoTerminal
}

func initConfirm(prompt string, defaultYes bool) (bool, error) {
	if initYes {
		fmt.Println(prompt + "y")
		return true, nil
	}
	ok, err := util.Confirm(prompt, defaultYes)
	return ok, promptErr(err)
}

// bootstrap sets up this machine for a repository, up to the first apply.
type bootstrap struct {
	cfgPath string
	profile string
	env     *plan.Env
	secrets *secrets.Manager
	gate    *scripts.Gate
	// skipped holds the encrypted files already reported as left out.
	skipped map[string]bool
}

func bootstrapMachine(cmd *cobra.Command, repo repoURL, dir, configName string) error {
	fmt.Printf("Found existing config: %s\n", configName)
	registered, err := registerSourceDir(dir)
	if err != nil {
		return err
	}

	b := &bootstrap{cfgPath: filepath.Join(dir, configName), gate: &scripts.Gate{Force: initYes}, skipped: make(map[string]bool)}
	b.profile, _ = cmd.Flags().GetString("profile")
	if err := b.load(); err != nil {
		return err
	}
	if b.secrets, err = secrets.NewManager(nil, "", b.env.Config.KeePassXC); err != nil {
		return err
	}
	if err := checkInit(b.env.Config); err != nil {
		return err
	}

	if registered {
		if err := b.pinProfile(); err != nil {
			return err
		}
	}
	if err := b.installPackages(); err != nil {
		return err
	}
	if err := b.runScripts(scripts.TimingBefore); err != nil {
		return err
	}
	if err := b.writeFiles(); err != nil {
		return err
	}
	if err := switchRemote(repo, dir, initYes); err != nil {
		return err
	}
	if err := b.runScripts(scripts.TimingAfter); err != nil {
		return err
	}
	return offerApply(cmd, b.cfgPath)
}

// load resolves the Env again, picking up what the steps so far have written.
func (b *bootstrap) load() error {
	env, err := plan.NewEnv(b.cfgPath, b.profile, config.SkipEncrypted(func(path string) {
		if !b.skipped[path] {
			b.skipped[path] = true
			fmt.Printf("Skipping %s: no key to decrypt it with yet\n", path)
		}
	}))
	if err != nil {
		return err
	}
	env.TmplCtx.SecretLookup = func(provider, item, typ, field string) (string, error) {
		return b.secrets.GetLive(secrets.CacheKey{Provider: provider, Item: item, Type: typ, Field: field})
	}
	b.env = env
	return nil
}

// pinProfile offers to fix this machine's profile when detection finds none.
func (b *bootstrap) pinProfile() error {
	names := slices.Sorted(maps.Keys(b.env.Config.Profiles))
	if len(names) == 0 || b.env.Profile != "" || initYes {
		return nil
	}

	fmt.Println("\nNo profile matches this machine:")
	for i, name := range names {
		fmt.Printf("  %d. %s\n", i+1, name)
	}
	for {
		fmt.Print("Pin a profile for this machine? [number / Enter to skip]: ")
		line, err := util.ReadLine()
		if err != nil {
			fmt.Println()
			return promptErr(err)
		}
		if line = strings.TrimSpace(line); line == "" {
			return nil
		}
		n, err := strconv.Atoi(line)
		if err != nil || n < 1 || n > len(names) {
			continue
		}
		if err := config.SaveLocalProfile(names[n-1]); err != nil {
			return fmt.Errorf("saving local config: %w", err)
		}
		fmt.Printf("Pinned %s in %s\n", names[n-1], util.ShortenPath(config.LocalConfigPath()))
		return b.load()
	}
}

func (b *bootstrap) installPackages() error {
	cfg := b.env.Config
	if cfg.Init == nil || len(cfg.Init.Packages) == 0 {
		return nil
	}
	for _, name := range unavailableManagers(cfg.Init.Packages, cfg.AURHelper) {
		fmt.Printf("Skipping %s packages: %s is not available on this machine\n", name, name)
	}

	results, err := packages.ComputeSync(&config.Config{Packages: cfg.Init.Packages, AURHelper: cfg.AURHelper}, "", nil)
	if err != nil {
		return fmt.Errorf("init.packages: %w", err)
	}
	for _, r := range results {
		if r.Err != nil {
			return fmt.Errorf("init.packages: %w", r.Err)
		}
	}
	if err := installMissing(results, cfg.AURHelper, plan.Scope{}, b.gate); err != nil {
		return err
	}
	if len(b.gate.Unasked) > 0 {
		return errNoTerminal
	}
	return nil
}

// unavailableManagers lists the managers the packages name that this machine lacks.
func unavailableManagers(list config.PackageList, aurHelper string) []string {
	var names []string
	for _, name := range config.PackageManagers {
		used := slices.ContainsFunc(list, func(p config.Package) bool { return p.Managers[name] != "" })
		if m, err := packages.GetManager(name, aurHelper); used && err == nil && !m.IsAvailable() {
			names = append(names, name)
		}
	}
	return names
}

func (b *bootstrap) runScripts(timing scripts.Timing) error {
	all, err := scripts.NewDiscoverer(b.env.Config.SourceDir(), b.env.SourcePaths).Discover()
	if err != nil {
		return fmt.Errorf("discovering scripts: %w", err)
	}
	due := all.ByFrequency(scripts.FreqInit).ByProfile(b.env.Chain).ByTiming(timing)
	if len(due) == 0 {
		return nil
	}
	asks := slices.ContainsFunc(due, func(s *scripts.Script) bool { return !s.NoConfirm })
	if asks && !initYes && !scripts.IsInteractive() {
		return errNoTerminal
	}

	if _, err := scripts.NewExecutor(nil, b.env.TmplCtx, b.gate).Execute(due); err != nil {
		return err
	}
	return b.load()
}

func (b *bootstrap) writeFiles() error {
	if b.env.Config.Init == nil {
		return nil
	}
	wrote := false
	for _, f := range b.env.Config.Init.Files {
		if f.Profile != "" && !slices.Contains(b.env.Chain, f.Profile) {
			continue
		}
		ok, err := b.writeFile(f)
		if err != nil {
			return fmt.Errorf("init.files %s: %w", f.Target, err)
		}
		wrote = wrote || ok
	}
	if !wrote {
		return nil
	}
	return b.load()
}

// writeFile reports whether it wrote f; a target that is already there may be kept.
func (b *bootstrap) writeFile(f config.InitFile) (bool, error) {
	mode, err := f.Mode()
	if err != nil {
		return false, err
	}
	rendered, err := template.Render([]byte(f.Target), b.env.TmplCtx)
	if err != nil {
		return false, err
	}
	target := string(rendered)
	if !filepath.IsAbs(target) {
		target = filepath.Join(b.env.TmplCtx.HomeDir, strings.TrimPrefix(target, "~/"))
	}

	if _, err := os.Lstat(target); err == nil {
		if initYes && !initForce {
			fmt.Printf("%s exists, kept\n", util.ShortenPath(target))
			return false, nil
		}
		if ok, err := initConfirm(util.ShortenPath(target)+" exists. Overwrite? [y/N]: ", false); err != nil || !ok {
			return false, err
		}
	}

	content, err := template.Render([]byte(f.Content), b.env.TmplCtx)
	if err != nil {
		return false, err
	}
	// ssh refuses a private key that does not end in a newline.
	if utf8.Valid(content) && !strings.HasSuffix(string(content), "\n") {
		content = append(content, '\n')
	}
	if err := writeFileAtomic(target, content, mode); err != nil {
		return false, err
	}
	fmt.Printf("wrote %s\n", util.ShortenPath(target))
	slog.Info("wrote", "target", target)
	return true, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mate-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// checkInit validates init:, including that its templates parse.
func checkInit(cfg *config.Config) error {
	if err := cfg.ValidateInit(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	if cfg.Init == nil {
		return nil
	}
	for _, f := range cfg.Init.Files {
		for _, text := range []string{f.Target, f.Content} {
			if _, err := texttemplate.New("").Funcs(template.FuncMap(nil)).Parse(text); err != nil {
				return fmt.Errorf("invalid config: init.files %s: %w", f.Target, err)
			}
		}
	}
	return nil
}

func offerApply(cmd *cobra.Command, cfgPath string) error {
	apply := initYes || initApply
	if !apply {
		// Without an answer the machine is set up all the same, so this is not an error.
		apply, _ = util.Confirm("\nApply now? [Y/n]: ", true)
	}
	if !apply {
		fmt.Println("\n" + bold("Next steps:"))
		fmt.Println("  1. Check what would change: mate status")
		fmt.Println("  2. Apply it: mate apply")
		return nil
	}

	if err := cmd.Flags().Set("config", cfgPath); err != nil {
		return err
	}
	return applyWith(cmd, nil, applyOptions{yes: initYes})
}

// warnMisplacedInit names each init: that mate init ignores.
func warnMisplacedInit(env *plan.Env) {
	warn := func(where string) {
		fmt.Fprintf(os.Stderr, "%s init: in %s is ignored; it belongs at the root of mate.yaml\n", color.YellowString("Warning:"), where)
	}
	for _, name := range slices.Sorted(maps.Keys(env.Config.Profiles)) {
		if p := env.Config.Profiles[name]; p != nil && p.Init != nil {
			warn("profile " + name)
		}
	}
	for _, dir := range env.SourcePaths {
		if c := env.Scanner.DirConfig(dir); c != nil && c.Init != nil {
			warn(util.ShortenPath(dir) + "/.mate.yaml")
		}
	}
}
