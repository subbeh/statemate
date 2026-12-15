package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// init: reads the same from YAML and TOML, and an include adds to it.
func TestLoadInit(t *testing.T) {
	for name, content := range map[string]string{
		"mate.yaml": `include: [more.yaml]
init:
  packages: [jq]
  files:
    - {target: ~/a, content: x, perm: 644}
`,
		"mate.toml": `include = ["more.yaml"]
[init]
packages = ["jq"]
[[init.files]]
target = "~/a"
content = "x"
perm = "644"
`,
	} {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		for f, c := range map[string]string{name: content, "more.yaml": "init:\n  packages: [bw: brew]\n  files:\n    - {target: ~/b, content: y}\n"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(c), 0644); err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := Load(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(cfg.Init.Packages) != 2 || len(cfg.Init.Files) != 2 {
			t.Fatalf("%s: init = %+v", name, cfg.Init)
		}
		for i, want := range []os.FileMode{0644, 0600} {
			if got, err := cfg.Init.Files[i].Mode(); err != nil || got != want {
				t.Errorf("%s: file %d mode = %o, %v; want %o", name, i, got, err, want)
			}
		}
	}
}

func TestValidateInit(t *testing.T) {
	for want, f := range map[string]InitFile{
		"no target":       {Content: "x"},
		"no content":      {Target: "a"},
		"octal":           {Target: "a", Content: "x", Perm: "rw"},
		"unknown profile": {Target: "a", Content: "x", Profile: "nope"},
	} {
		cfg := &Config{Init: &InitConfig{Files: []InitFile{f}}}
		if err := cfg.ValidateInit(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", f, err, want)
		}
	}
}

// A repository with an #enc include has to load before its key is there.
func TestLoadSkipEncrypted(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	for f, c := range map[string]string{"mate.yaml": "include: [secret.yaml]\n", "secret.yaml#enc": "ciphertext"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(c), 0644); err != nil {
			t.Fatal(err)
		}
	}

	path := filepath.Join(dir, "mate.yaml")
	if _, err := Load(path); err == nil {
		t.Error("Load without SkipEncrypted succeeded")
	}
	var skipped []string
	if _, err := Load(path, SkipEncrypted(func(p string) { skipped = append(skipped, p) })); err != nil {
		t.Error(err)
	}
	if len(skipped) != 1 || skipped[0] != "secret.yaml" {
		t.Errorf("skipped = %v", skipped)
	}
}
