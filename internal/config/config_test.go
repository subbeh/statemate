package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadYAML(t *testing.T) {
	dir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(dir, "nvim"), 0755); err != nil {
		t.Fatal(err)
	}

	yamlContent := `
sources:
  - nvim

target_base: "~"

profiles:
  base:
    packages:
      - git: brew
      - neovim: brew
  work:
    extends: base
    detection:
      mode: and
      hostname: "work-*"
      os: darwin

variables:
  email: test@example.com

packages:
  - ripgrep: brew
`
	if err := os.WriteFile(filepath.Join(dir, "mate.yaml"), []byte(yamlContent), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(filepath.Join(dir, "mate.yaml"))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if len(cfg.Sources) != 1 || cfg.Sources[0] != "nvim" {
		t.Errorf("expected sources=[nvim], got %v", cfg.Sources)
	}

	if got := cfg.Profiles["work"].Extends; !slices.Equal(got, StringList{"base"}) {
		t.Errorf("expected work extends base, got %q", got)
	}

	if cfg.Profiles["work"].Detection.Mode != "and" {
		t.Errorf("expected detection mode=and, got %q", cfg.Profiles["work"].Detection.Mode)
	}

	if cfg.Variables["email"] != "test@example.com" {
		t.Errorf("expected email=test@example.com, got %v", cfg.Variables["email"])
	}

	if len(cfg.Packages) != 1 || cfg.Packages[0].Managers["brew"] != "ripgrep" {
		t.Errorf("expected packages=[ripgrep: brew], got %v", cfg.Packages)
	}
}

func TestLoadTOML(t *testing.T) {
	dir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(dir, "zsh"), 0755); err != nil {
		t.Fatal(err)
	}

	tomlContent := `
sources = ["zsh"]
target_base = "~"
packages = [{fd = "brew"}, {ripgrep = "brew"}]

[variables]
editor = "nvim"
`
	if err := os.WriteFile(filepath.Join(dir, "mate.toml"), []byte(tomlContent), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(filepath.Join(dir, "mate.toml"))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if len(cfg.Sources) != 1 || cfg.Sources[0] != "zsh" {
		t.Errorf("expected sources=[zsh], got %v", cfg.Sources)
	}

	if cfg.Variables["editor"] != "nvim" {
		t.Errorf("expected editor=nvim, got %v", cfg.Variables["editor"])
	}
}

func TestLoadExtendsList(t *testing.T) {
	for name, content := range map[string]string{
		"mate.yaml": "profiles:\n  a: {}\n  b: {}\n  c: {extends: [a, b]}\n",
		"mate.toml": "[profiles.a]\n[profiles.b]\n[profiles.c]\nextends = [\"a\", \"b\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load failed: %v", err)
			}
			if got := cfg.Profiles["c"].Extends; !slices.Equal(got, StringList{"a", "b"}) {
				t.Errorf("extends = %q, want [a b]", got)
			}
		})
	}
}

func TestLoadDirConfig(t *testing.T) {
	dir := t.TempDir()

	yamlContent := `
targets:
  etc: /etc

packages:
  - neovim: brew
`
	if err := os.WriteFile(filepath.Join(dir, ".mate.yaml"), []byte(yamlContent), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadDirConfig(dir)
	if err != nil {
		t.Fatalf("LoadDirConfig failed: %v", err)
	}

	if got := cfg.Targets["etc"]; len(got) != 1 || got[0] != "/etc" {
		t.Errorf("expected targets[etc]=/etc, got %v", cfg.Targets["etc"])
	}

	if len(cfg.Packages) != 1 || cfg.Packages[0].Managers["brew"] != "neovim" {
		t.Errorf("expected packages=[neovim: brew], got %v", cfg.Packages)
	}
}

// The scripts: key was removed from .mate.yaml (it never did anything). A file
// that still has it must keep loading, since unknown keys are ignored.
func TestLoadDirConfig_IgnoresRemovedScriptsKey(t *testing.T) {
	for name, content := range map[string]string{
		".mate.yaml": "scripts:\n  before_apply: [bin/prepare.sh]\npackages:\n  - neovim: brew\n",
		".mate.toml": "packages = [{neovim = \"brew\"}]\n\n[scripts]\nbefore_apply = [\"bin/prepare.sh\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
				t.Fatal(err)
			}

			cfg, err := LoadDirConfig(dir)
			if err != nil {
				t.Fatalf("LoadDirConfig failed: %v", err)
			}
			if len(cfg.Packages) != 1 {
				t.Errorf("rest of the file should still load, got packages %+v", cfg.Packages)
			}
		})
	}
}

func TestValidateInvalidExtends(t *testing.T) {
	cfg := &Config{
		Sources: []string{"."},
		Profiles: map[string]*Profile{
			"base": {},
			"work": {Extends: StringList{"base", "nonexistent"}},
		},
	}

	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), `"work" extends unknown profile "nonexistent"`) {
		t.Errorf("expected an error naming the unknown parent, got %v", err)
	}
}

func TestEnvTOMLAndReservedNames(t *testing.T) {
	cfg, err := parseData("mate.toml", []byte("[env]\nA = \"top\"\n[profiles.work.env]\nB = \"work\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env["A"] != "top" || cfg.Profiles["work"].Env["B"] != "work" {
		t.Errorf("env parsed wrong: %v, %v", cfg.Env, cfg.Profiles["work"].Env)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}

	for name, hint := range map[string]string{"STATEMATE_DIR": "source_dir", "STATEMATE_PROFILE": "", "HOME": "", "XDG_DATA_HOME": ""} {
		env := map[string]string{name: "x"}
		if err := (&Config{Env: env}).Validate(); err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), hint) {
			t.Errorf("%s at the top level: got %v", name, err)
		}
		err := (&Config{Profiles: map[string]*Profile{"work": {Env: env}}}).Validate()
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), `"work"`) {
			t.Errorf("%s in a profile: got %v", name, err)
		}
	}
}

func TestValidateEnvReferences(t *testing.T) {
	for value, ok := range map[string]bool{
		"${A}/$B:${_C1}": true, "$${A:-b}": true,
		"${A:-$HOME/.local}/npm": false, "${A%/}": false, "${}": false, "${A": false, "$$${A:-b}": false,
	} {
		err := (&Config{Profiles: map[string]*Profile{"work": {Env: map[string]string{"KEY": value}}}}).Validate()
		if ok && err != nil {
			t.Errorf("%s: %v", value, err)
		}
		if !ok && (err == nil || !strings.Contains(err.Error(), "KEY") || !strings.Contains(err.Error(), `"work"`)) {
			t.Errorf("%s: want an error naming the key and the profile, got %v", value, err)
		}
	}
}

func TestValidateInvalidDetectionMode(t *testing.T) {
	cfg := &Config{
		Sources: []string{"."},
		Profiles: map[string]*Profile{
			"work": {
				Detection: &Detection{Mode: "invalid"},
			},
		},
	}

	err := cfg.Validate()
	if err == nil {
		t.Error("expected validation error for invalid detection mode")
	}
}

func TestFindConfigAutodetect(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "mate.yaml"), []byte("sources: []"), 0644); err != nil {
		t.Fatal(err)
	}

	path, err := findConfigInDir(dir)
	if err != nil {
		t.Fatalf("findConfigInDir failed: %v", err)
	}

	if filepath.Base(path) != "mate.yaml" {
		t.Errorf("expected mate.yaml, got %s", path)
	}
}

// A config found in, or passed relative to, the current directory must still
// give an absolute source dir: it ends up in template output (.SourceDir), in
// every source and script path, and in the state database.
func TestLoadRelativePathGivesAbsoluteSourceDir(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("STATEMATE_DIR", "")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mate.yaml"), []byte("sources: [nvim]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	want, _ := os.Getwd()

	for _, path := range []string{"", "mate.yaml"} {
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%q): %v", path, err)
		}
		if cfg.SourceDir() != want {
			t.Errorf("Load(%q): SourceDir() = %q, want %q", path, cfg.SourceDir(), want)
		}
		if got := cfg.ResolveSourcePaths(cfg.Sources); got[0] != filepath.Join(want, "nvim") {
			t.Errorf("Load(%q): source path = %q, want it under %q", path, got[0], want)
		}
	}
}

func TestTargetBaseExpansion(t *testing.T) {
	dir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(dir, "app"), 0755); err != nil {
		t.Fatal(err)
	}

	yamlContent := `
sources:
  - app
target_base: "~"
`
	if err := os.WriteFile(filepath.Join(dir, "mate.yaml"), []byte(yamlContent), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(filepath.Join(dir, "mate.yaml"))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	home, _ := os.UserHomeDir()
	if cfg.TargetBase != home {
		t.Errorf("expected target_base=%s, got %s", home, cfg.TargetBase)
	}
}

func TestLoadHooks(t *testing.T) {
	dir := t.TempDir()
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)

	repo := `
hooks:
  systemd:
    match: "*.service"
    do:
      - run: sudo systemctl daemon-reload
  tmux:
    match: [.config/tmux/*.conf, .tmux.conf]
    do:
      - run: tmux source-file ~/.tmux.conf
      - script: notify.sh
  replaced:
    match: "*"
    description: from the repo
    do:
      - run: "true"
`
	local := `
hooks:
  systemd:
    enabled: false
  replaced:
    match: /etc/*
    do:
      - run: echo local
`
	if err := os.WriteFile(filepath.Join(dir, "mate.yaml"), []byte(repo), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(xdg, "statemate"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "statemate", "config.yaml"), []byte(local), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(filepath.Join(dir, "mate.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	if h := cfg.Hooks["systemd"]; h.IsEnabled() || !h.IsLocal() {
		t.Errorf("local enabled: false should disable the repo hook, got %+v", h)
	}
	tmux := cfg.Hooks["tmux"]
	if len(tmux.Match) != 2 || len(tmux.Do) != 2 || tmux.Do[1].Script != "notify.sh" || tmux.Dir() != dir {
		t.Errorf("tmux hook parsed wrong: %+v", tmux)
	}
	// A local override replaces the whole hook rather than merging fields.
	if r := cfg.Hooks["replaced"]; r.Description != "" || r.Match[0] != "/etc/*" || r.Dir() != filepath.Join(xdg, "statemate") {
		t.Errorf("local override should replace the repo hook, got %+v", r)
	}
}

func TestLoadHooksTOML(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	content := `
[hooks.single]
match = "*.service"
[[hooks.single.do]]
run = "true"

[hooks.list]
match = ["a", "b"]
[[hooks.list.do]]
script = "x.sh"
`
	if err := os.WriteFile(filepath.Join(dir, "mate.toml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(filepath.Join(dir, "mate.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if m := cfg.Hooks["single"].Match; len(m) != 1 || m[0] != "*.service" {
		t.Errorf("single match = %v", m)
	}
	if m := cfg.Hooks["list"].Match; len(m) != 2 || cfg.Hooks["list"].Do[0].Script != "x.sh" {
		t.Errorf("list hook = %+v", cfg.Hooks["list"])
	}
}

func TestValidateHooks(t *testing.T) {
	cfg := &Config{Hooks: map[string]*Hook{"h": {Match: StringList{"*"}}}}
	if err := cfg.Validate(); err == nil {
		t.Error("a hook with no steps should fail validation")
	}
}

// Registering a repository must only touch source_dir: the local config is also
// where a machine keeps its profile, editor and hook overrides.
func TestSaveLocalSourceDirPreservesOtherKeys(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	path := LocalConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	existing := "# this machine\nprofile: work\nsource_dir: /old/dotfiles\neditor: nvim\nhooks:\n  reload:\n    disabled: true\n"
	if err := os.WriteFile(path, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	if err := SaveLocalSourceDir("/new/dotfiles"); err != nil {
		t.Fatalf("SaveLocalSourceDir: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)

	lc := loadLocalConfig()
	if lc == nil {
		t.Fatalf("local config no longer parses:\n%s", got)
	}
	if lc.SourceDirPath != "/new/dotfiles" {
		t.Errorf("source_dir = %q, want /new/dotfiles", lc.SourceDirPath)
	}
	if lc.Profile != "work" || lc.Editor != "nvim" {
		t.Errorf("profile/editor lost: profile=%q editor=%q\n%s", lc.Profile, lc.Editor, got)
	}
	if lc.Hooks["reload"] == nil {
		t.Errorf("hooks lost:\n%s", got)
	}
	if !strings.Contains(got, "# this machine") {
		t.Errorf("comment lost:\n%s", got)
	}
	// The key is updated in place rather than moved to the end.
	if strings.Index(got, "profile:") > strings.Index(got, "source_dir:") ||
		strings.Index(got, "source_dir:") > strings.Index(got, "editor:") {
		t.Errorf("key order changed:\n%s", got)
	}
}

func TestSaveLocalSourceDirAddsKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	// No local config yet.
	if err := SaveLocalSourceDir("/a/dotfiles"); err != nil {
		t.Fatalf("SaveLocalSourceDir: %v", err)
	}
	if lc := loadLocalConfig(); lc == nil || lc.SourceDirPath != "/a/dotfiles" {
		t.Fatalf("source_dir not written to a new local config: %+v", lc)
	}

	// A local config without source_dir gains the key and keeps the rest.
	if err := os.WriteFile(LocalConfigPath(), []byte("profile: home\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := SaveLocalSourceDir("/b/dotfiles"); err != nil {
		t.Fatalf("SaveLocalSourceDir: %v", err)
	}
	lc := loadLocalConfig()
	if lc == nil || lc.SourceDirPath != "/b/dotfiles" || lc.Profile != "home" {
		t.Errorf("got %+v, want source_dir /b/dotfiles and profile home", lc)
	}
}

// The local config is config.yaml, or config.yml when only that exists. The
// old mate.yaml name is not read.
func TestLocalConfigPathNames(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	dir := filepath.Join(xdg, "statemate")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}

	write := func(name, sourceDir string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("source_dir: "+sourceDir+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	write("mate.yaml", "/old")
	if got := LocalSourceDir(); got != "" {
		t.Errorf("mate.yaml was read: source_dir %q", got)
	}
	write("config.yml", "/yml")
	if got := LocalSourceDir(); got != "/yml" {
		t.Errorf("with config.yml: source_dir %q, want /yml", got)
	}
	write("config.yaml", "/yaml")
	if got := LocalSourceDir(); got != "/yaml" {
		t.Errorf("with config.yaml and config.yml: source_dir %q, want /yaml", got)
	}
}

// A local config that does not parse is left alone rather than replaced.
func TestSaveLocalSourceDirRefusesUnparseableConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	path := LocalConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	broken := "profile: [unclosed\n"
	if err := os.WriteFile(path, []byte(broken), 0644); err != nil {
		t.Fatal(err)
	}

	if err := SaveLocalSourceDir("/new/dotfiles"); err == nil {
		t.Error("expected an error for an unparseable local config")
	}
	if data, _ := os.ReadFile(path); string(data) != broken {
		t.Errorf("unparseable local config was rewritten:\n%s", data)
	}
}

// STATEMATE_KEY_FILE replaces the configured identity and identity_command, and
// works when the config has no age section at all.
func TestLoadKeyFileEnvOverridesIdentity(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("STATEMATE_KEY_FILE", "~/key.txt")

	for _, body := range []string{
		"sources: [nvim]\n",
		"sources: [nvim]\nage:\n  identity: /other.txt\n  identity_command: rbw get key\n",
	} {
		path := filepath.Join(t.TempDir(), "mate.yaml")
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Age.Identity != "~/key.txt" || cfg.Age.IdentityCommand != "" {
			t.Errorf("config %q: got identity %q, command %q", body, cfg.Age.Identity, cfg.Age.IdentityCommand)
		}
	}
}
