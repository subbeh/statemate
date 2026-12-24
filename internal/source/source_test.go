package source

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseAttrs(t *testing.T) {
	tests := []struct {
		input    string
		wantName string
		wantAttr Attrs
	}{
		{
			input:    "config.yaml",
			wantName: "config.yaml",
			wantAttr: Attrs{},
		},
		{
			input:    "config.yaml#profile:work",
			wantName: "config.yaml",
			wantAttr: Attrs{Profile: "work"},
		},
		{
			input:    "config.yaml#perm:600",
			wantName: "config.yaml",
			wantAttr: Attrs{Perm: 0600},
		},
		{
			input:    "config.yaml#enc",
			wantName: "config.yaml",
			wantAttr: Attrs{Encrypted: true},
		},
		{
			input:    "config.yaml#tmpl",
			wantName: "config.yaml",
			wantAttr: Attrs{Template: true},
		},
		{
			input:    "config.yaml#enc#tmpl",
			wantName: "config.yaml",
			wantAttr: Attrs{Encrypted: true, Template: true},
		},
		{
			input:    "config.yaml#link",
			wantName: "config.yaml",
			wantAttr: Attrs{Symlink: true},
		},
		{
			input:    "config.yaml#profile:work#perm:600#enc#tmpl",
			wantName: "config.yaml",
			wantAttr: Attrs{Profile: "work", Perm: 0600, Encrypted: true, Template: true},
		},
		{
			input:    "config.yaml#owner:root#group:wheel",
			wantName: "config.yaml",
			wantAttr: Attrs{Owner: "root", Group: "wheel"},
		},
		{
			input:    "link#link",
			wantName: "link",
			wantAttr: Attrs{Symlink: true},
		},
		{
			input:    "settings.json#import",
			wantName: "settings.json",
			wantAttr: Attrs{Import: true},
		},
		{
			input:    "settings.json#profile:work#enc#import",
			wantName: "settings.json",
			wantAttr: Attrs{Profile: "work", Encrypted: true, Import: true},
		},
		// A leading _ is stripped, so tools that act on their directory do not
		// pick the file up inside the repository; __ escapes a real leading _.
		{input: "_mise.toml", wantName: "mise.toml"},
		{input: "__x", wantName: "_x"},
		{input: "_.envrc#tmpl", wantName: ".envrc", wantAttr: Attrs{Template: true}},
		{input: "_", wantName: "_"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			name, attrs := ParseAttrs(tt.input)
			if name != tt.wantName {
				t.Errorf("name: got %q, want %q", name, tt.wantName)
			}
			if attrs != tt.wantAttr {
				t.Errorf("attrs: got %+v, want %+v", attrs, tt.wantAttr)
			}
		})
	}
}

// AttrNames is hand-maintained and drives the documentation test, so a name that
// no longer parses would silently document a feature that does not exist.
func TestAttrNamesAreParsed(t *testing.T) {
	for _, attr := range AttrNames {
		// Value-taking attributes need a value to have any effect.
		suffix := attr
		if strings.HasSuffix(attr, ":") {
			switch attr {
			case "perm:", "perm-r:":
				suffix += "600"
			default:
				suffix += "x"
			}
		}

		name, attrs := ParseAttrs("f#" + suffix)
		if name != "f" {
			t.Errorf("#%s: base name is %q, want \"f\"", suffix, name)
		}
		if attrs == (Attrs{}) {
			t.Errorf("#%s parses to no attributes -- AttrNames is out of step with ParseAttrs", suffix)
		}
	}
}

// mate decrypt drops the #enc attribute from a filename; it may sit
// anywhere among the attributes, not only last.
func TestRemoveAttr(t *testing.T) {
	tests := []struct {
		name, attr, want string
	}{
		{"x#enc", "enc", "x"},
		{"x#enc#tmpl", "enc", "x#tmpl"},
		{"x#perm:600#enc#tmpl", "enc", "x#perm:600#tmpl"},
		{"x#tmpl", "enc", "x#tmpl"},
		{"x#enc-backup", "enc", "x#enc-backup"},
		{"x#enc#tmpl", "enc", "x#tmpl"},
		{"x#perm:600#enc", "enc", "x#perm:600"},
		{"x", "enc", "x"},
	}
	for _, tc := range tests {
		if got := RemoveAttr(tc.name, tc.attr); got != tc.want {
			t.Errorf("RemoveAttr(%q, %q) = %q, want %q", tc.name, tc.attr, got, tc.want)
		}
	}
}

func TestAttrsMerge(t *testing.T) {
	parent := Attrs{Profile: "work", Perm: 0755}
	child := Attrs{Perm: 0600}

	child.Merge(parent)

	if child.Profile != "work" {
		t.Errorf("expected Profile=work, got %q", child.Profile)
	}
	if child.Perm != 0600 {
		t.Errorf("expected Perm=0600, got %o", child.Perm)
	}
}

func TestScannerBasic(t *testing.T) {
	dir := t.TempDir()

	nvimDir := filepath.Join(dir, "nvim", ".config", "nvim")
	if err := os.MkdirAll(nvimDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nvimDir, "init.lua"), []byte("-- nvim config"), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "nvim")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}

	if files[0].Name != "init.lua" {
		t.Errorf("expected name=init.lua, got %q", files[0].Name)
	}
	if files[0].TargetPath != "/home/testuser/.config/nvim/init.lua" {
		t.Errorf("expected target=/home/testuser/.config/nvim/init.lua, got %q", files[0].TargetPath)
	}
}

func TestScannerWithProfile(t *testing.T) {
	dir := t.TempDir()

	configDir := filepath.Join(dir, "app", ".config", "app")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte("default: true"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml#profile:work"), []byte("work: true"), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if len(tree.Files()) != 2 {
		t.Fatalf("expected 2 files, got %d", len(tree.Files()))
	}

	filtered := tree.FilterByProfile([]string{"work"})
	files := filtered.Files()

	var hasDefault, hasWork bool
	for _, f := range files {
		if f.Attrs.Profile == "" {
			hasDefault = true
		}
		if f.Attrs.Profile == "work" {
			hasWork = true
		}
	}

	if !hasDefault || !hasWork {
		t.Error("expected both default and work profile files after filter")
	}
}

func TestScannerConflictDetection(t *testing.T) {
	dir := t.TempDir()

	app1Dir := filepath.Join(dir, "app1", ".config", "app")
	app2Dir := filepath.Join(dir, "app2", ".config", "app")

	for _, d := range []string{app1Dir, app2Dir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "config.yaml"), []byte("test"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{
		filepath.Join(dir, "app1"),
		filepath.Join(dir, "app2"),
	})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if !tree.HasConflicts() {
		t.Error("expected conflict to be detected")
	}

	if len(tree.Conflicts) != 1 {
		t.Errorf("expected 1 conflict, got %d", len(tree.Conflicts))
	}

	if tree.Conflicts[0].TargetPath != "/home/testuser/.config/app/config.yaml" {
		t.Errorf("unexpected conflict target: %s", tree.Conflicts[0].TargetPath)
	}
}

// _a deploys as a, so the two compete for one target like any other pair.
func TestScannerUnderscorePrefix(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "app")
	for _, f := range []string{"_a", "a", "_d/__f"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(app, f)), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, f), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	tree, err := NewScanner("/home/testuser", "").Scan([]string{app})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if len(tree.Conflicts) != 1 || tree.Conflicts[0].TargetPath != "/home/testuser/a" {
		t.Errorf("conflicts = %+v; want one on /home/testuser/a", tree.Conflicts)
	}
	var found bool
	for _, f := range tree.Files() {
		found = found || f.TargetPath == "/home/testuser/d/_f"
	}
	if !found {
		t.Error("_d/__f should deploy as d/_f")
	}
}

// Per-profile variants of one target are what #profile: is for, so only the
// variants that survive filtering can conflict with each other.
func TestConflictsAreProfileAware(t *testing.T) {
	dir := t.TempDir()

	appDir := filepath.Join(dir, "app", ".claude")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"settings.json#profile:personal",
		"settings.json#profile:work",
		"settings.json#profile:base",
	} {
		if err := os.WriteFile(filepath.Join(appDir, name), []byte("{}"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if filtered := tree.FilterByProfile([]string{"work"}); filtered.HasConflicts() {
		t.Errorf("mutually exclusive profiles must not conflict, got %v", filtered.Conflicts)
	}

	// Inheritance is different: both entries deploy under a profile extending
	// base, so that is a real conflict.
	filtered := tree.FilterByProfile([]string{"work", "base"})
	if !filtered.HasConflicts() {
		t.Fatal("expected a conflict between an inherited and an own variant")
	}
	if len(filtered.Conflicts[0].Sources) != 2 {
		t.Errorf("expected 2 conflicting sources, got %v", filtered.Conflicts[0].Sources)
	}
}

// A .mate.yaml that does not parse must fail the scan. Skipping it dropped its
// target_base, so a source meant for / deployed its files under ~ instead.
func TestScannerInvalidDirConfigFails(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "etc")
	if err := os.MkdirAll(filepath.Join(srcDir, "etc"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "etc", "hosts"), []byte("127.0.0.1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".mate.yaml"), []byte("target_base: /\n  bad: indent\n"), 0644); err != nil {
		t.Fatal(err)
	}

	render := func(data []byte) ([]byte, error) { return data, nil }
	scanner := NewScannerWithRenderer("/home/user", dir, render)
	_, err := scanner.Scan([]string{srcDir})
	if err == nil {
		t.Fatal("expected Scan to fail on an invalid .mate.yaml")
	}
	if !strings.Contains(err.Error(), filepath.Join(srcDir, ".mate.yaml")) {
		t.Errorf("error should name the file, got: %v", err)
	}
}

// A scanner without a renderer reads .mate.yaml unrendered, where template
// syntax is often not valid YAML, so it cannot treat a parse error as fatal.
func TestScannerUnrenderedDirConfigErrorTolerated(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "app")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "config"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".mate.yaml"), []byte("{{ if eq .OS \"linux\" }}\ntarget_base: /\n{{ end }}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/user", dir)
	if _, err := scanner.Scan([]string{srcDir}); err != nil {
		t.Fatalf("unrendered scan should tolerate template syntax, got: %v", err)
	}
}

func TestScannerWithDirConfig(t *testing.T) {
	dir := t.TempDir()

	appDir := filepath.Join(dir, "app", "etc", "app")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "config.yaml"), []byte("system: true"), 0644); err != nil {
		t.Fatal(err)
	}

	dirCfgContent := `
targets:
  etc: /etc
`
	if err := os.WriteFile(filepath.Join(dir, "app", ".mate.yaml"), []byte(dirCfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}

	if files[0].TargetPath != "/etc/app/config.yaml" {
		t.Errorf("expected target=/etc/app/config.yaml, got %q", files[0].TargetPath)
	}
}

func TestScannerDirConfigTargetsMultiple(t *testing.T) {
	tests := []struct {
		name, file, content string
	}{
		{"yaml", ".mate.yaml", "targets:\n  .claude.shared:\n    - .claude.personal\n    - /opt/claude\n"},
		{"toml", ".mate.toml", "[targets]\n\".claude.shared\" = [\".claude.personal\", \"/opt/claude\"]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			sharedDir := filepath.Join(dir, "claude", ".claude.shared")
			if err := os.MkdirAll(sharedDir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sharedDir, "CLAUDE.md"), []byte("# shared"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "claude", tt.file), []byte(tt.content), 0644); err != nil {
				t.Fatal(err)
			}

			tree, err := NewScanner("/home/testuser", "").Scan([]string{filepath.Join(dir, "claude")})
			if err != nil {
				t.Fatalf("Scan failed: %v", err)
			}

			var got []string
			for _, f := range tree.Files() {
				got = append(got, f.TargetPath)
			}
			want := []string{"/home/testuser/.claude.personal/CLAUDE.md", "/opt/claude/CLAUDE.md"}
			if !slices.Equal(got, want) {
				t.Errorf("targets = %v, want %v", got, want)
			}
			tree.CheckConflicts()
			if tree.HasConflicts() {
				t.Errorf("unexpected conflicts: %v", tree.Conflicts)
			}
		})
	}
}

// Nested keys map a subtree or rename a single file; the key with the most
// components wins, and the file deploys only to its values.
func TestScannerDirConfigTargetsNested(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "app")
	for _, f := range []string{"etc#owner:root/keyd/default.conf", "etc#owner:root/hosts", "skills/foo/SKILL.md", "skills/bar/SKILL.md", "skills/baz/SKILL.md", ".zshrc", "docs/a/a.md"} {
		path := filepath.Join(src, f)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `targets:
  etc: /etc
  etc/keyd/default.conf: /etc/keyd/main.conf
  skills: .agents/skills
  skills/foo: .claude/skills/foo
  skills/bar: [.claude/bar, /opt/bar]
  .zshrc: .config/zsh/.zshrc
  docs/a/a.md: /opt/a.md
`
	if err := os.MkdirAll(filepath.Join(src, "docs", "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".mate.yaml"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	tree, err := NewScanner("/home/u", "").Scan([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range tree.Files() {
		got[f.TargetPath] = f.Pinned
	}
	want := map[string]bool{
		"/etc/keyd/main.conf":                 true,
		"/etc/hosts":                          false,
		"/home/u/.claude/skills/foo/SKILL.md": false,
		"/home/u/.claude/bar/SKILL.md":        false,
		"/opt/bar/SKILL.md":                   false,
		"/home/u/.agents/skills/baz/SKILL.md": false,
		"/home/u/.config/zsh/.zshrc":          true,
		"/opt/a.md":                           true,
	}
	if !maps.Equal(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
	// docs/a holds only a remapped file, so it is dropped; docs still holds the
	// empty directory, which deploys.
	var dirs []string
	for _, d := range tree.Dirs() {
		dirs = append(dirs, d.TargetPath)
	}
	slices.Sort(dirs)
	wantDirs := []string{"/etc", "/etc/keyd", "/home/u/.agents/skills", "/home/u/.agents/skills/baz", "/home/u/.claude/bar", "/home/u/.claude/skills/foo", "/home/u/docs", "/home/u/docs/empty", "/opt/bar"}
	if !slices.Equal(dirs, wantDirs) {
		t.Errorf("dirs = %v, want %v", dirs, wantDirs)
	}
}

func TestScannerDirConfigTargetsExpandsHome(t *testing.T) {
	dir := t.TempDir()

	appDir := filepath.Join(dir, "app", "config", "agent-manager")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "config.toml"), []byte("poll = 1"), 0644); err != nil {
		t.Fatal(err)
	}

	dirCfgContent := `
targets:
  config: "~/Library/Application Support"
`
	if err := os.WriteFile(filepath.Join(dir, "app", ".mate.yaml"), []byte(dirCfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(home, "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}

	want := filepath.Join(home, "Library", "Application Support", "agent-manager", "config.toml")
	if files[0].TargetPath != want {
		t.Errorf("expected target=%q, got %q", want, files[0].TargetPath)
	}
}

func TestScannerGenerateTargetExpandsHome(t *testing.T) {
	dir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(dir, "app"), 0755); err != nil {
		t.Fatal(err)
	}

	dirCfgContent := `
generate:
  - target: "~/Library/Application Support/app.conf"
    content: "key = value"
`
	if err := os.WriteFile(filepath.Join(dir, "app", ".mate.yaml"), []byte(dirCfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(home, "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}

	want := filepath.Join(home, "Library", "Application Support", "app.conf")
	if files[0].TargetPath != want {
		t.Errorf("expected target=%q, got %q", want, files[0].TargetPath)
	}
}

func TestScannerDirConfigIgnore(t *testing.T) {
	dir := t.TempDir()

	appDir := filepath.Join(dir, "app", ".config", "app")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "config.yaml"), []byte("app"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, ".stylua.toml"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	dirCfgContent := `
ignore:
  - .stylua.toml
`
	if err := os.WriteFile(filepath.Join(dir, "app", ".mate.yaml"), []byte(dirCfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file (config.yaml), got %d", len(files))
	}
	if files[0].Name != "config.yaml" {
		t.Errorf("expected config.yaml, got %q", files[0].Name)
	}
}

func TestScannerDirConfigIgnoreScopedToSource(t *testing.T) {
	dir := t.TempDir()

	// Source "a" ignores README.md; source "b" does not.
	for _, src := range []string{"a", "b"} {
		srcDir := filepath.Join(dir, src)
		if err := os.MkdirAll(srcDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, "README.md"), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	dirCfgContent := `
ignore:
  - README.md
`
	if err := os.WriteFile(filepath.Join(dir, "a", ".mate.yaml"), []byte(dirCfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "a"), filepath.Join(dir, "b")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file (b/README.md), got %d", len(files))
	}
	if !filepath.IsAbs(files[0].SourcePath) || filepath.Base(filepath.Dir(files[0].SourcePath)) != "b" {
		t.Errorf("expected the surviving file to come from source b, got %q", files[0].SourcePath)
	}
}

func TestScannerPermRInheritance(t *testing.T) {
	dir := t.TempDir()

	binDir := filepath.Join(dir, "app", ".local", "bin#perm-r:755")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "script.sh"), []byte("#!/bin/sh"), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	if files[0].Attrs.Perm != 0755 {
		t.Errorf("expected perm 0755 from perm-r inheritance, got %#o", files[0].Attrs.Perm)
	}
	if files[0].TargetPath != "/home/testuser/.local/bin/script.sh" {
		t.Errorf("expected target /home/testuser/.local/bin/script.sh, got %q", files[0].TargetPath)
	}
}

// .mate.yaml perm: is a default for files. Applied to directories too, perm:
// "644" left them without the execute bit, so nothing inside could be written.
func TestScannerDirConfigPermIsFilesOnly(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "app")
	if err := os.MkdirAll(filepath.Join(srcDir, ".config", "app"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".config", "app", "config"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".mate.yaml"), []byte("perm: \"644\"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tree, err := NewScanner("/home/testuser", dir).Scan([]string{srcDir})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 || files[0].Attrs.Perm != 0644 {
		t.Fatalf("expected one file with perm 0644, got %v", files)
	}
	for _, d := range tree.Dirs() {
		if d.Attrs.Perm != 0 {
			t.Errorf("directory %s got perm %#o from .mate.yaml, want none", d.RelPath, d.Attrs.Perm)
		}
	}
}

func TestScannerSkipsSpecialDirs(t *testing.T) {
	dir := t.TempDir()

	appDir := filepath.Join(dir, "app", ".config", "app")
	gitDir := filepath.Join(dir, "app", ".git")
	scriptsDir := filepath.Join(dir, "app", ".matescripts")

	for _, d := range []string{appDir, gitDir, scriptsDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(appDir, "config.yaml"), []byte("app"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte("git"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scriptsDir, "run_once_01-setup.sh"), []byte("#!/bin/bash"), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "app")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file (only config.yaml), got %d", len(files))
	}

	if files[0].Name != "config.yaml" {
		t.Errorf("expected config.yaml, got %q", files[0].Name)
	}
}

func TestScannerProfileInheritance(t *testing.T) {
	dir := t.TempDir()

	workDir := filepath.Join(dir, "nvim#profile:work", ".config", "nvim")
	if err := os.MkdirAll(workDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "init.lua"), []byte("-- work config"), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{filepath.Join(dir, "nvim#profile:work")})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	files := tree.Files()
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}

	if files[0].Attrs.Profile != "work" {
		t.Errorf("expected profile=work (inherited), got %q", files[0].Attrs.Profile)
	}
}

// A directory holding nothing is the only way to declare an empty directory, so
// it has to be distinguishable from the directories that merely hold files.
func TestEmptyDirTargets(t *testing.T) {
	dir := t.TempDir()

	sourceDir := filepath.Join(dir, "ssh")
	if err := os.MkdirAll(filepath.Join(sourceDir, ".cache", "ssh", "controlmasters"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sourceDir, ".ssh"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, ".ssh", "config"), []byte("Host *\n"), 0644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner("/home/testuser", "")
	tree, err := scanner.Scan([]string{sourceDir})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	empty := tree.EmptyDirTargets()

	want := "/home/testuser/.cache/ssh/controlmasters"
	if !empty[want] {
		t.Errorf("expected %s to be reported as empty, got %v", want, empty)
	}
	for _, notEmpty := range []string{
		"/home/testuser/.cache",     // holds the controlmasters directory
		"/home/testuser/.cache/ssh", // same
		"/home/testuser/.ssh",       // holds a file
	} {
		if empty[notEmpty] {
			t.Errorf("%s holds something and must not be reported as empty", notEmpty)
		}
	}
	if len(empty) != 1 {
		t.Errorf("expected exactly 1 empty directory, got %v", empty)
	}
}

// An attribute mate does not know stops the scan instead of being dropped; the
// renamed long forms say what replaced them.
func TestCheckAttrs(t *testing.T) {
	tests := []struct {
		name, wantErr string
	}{
		{"f", ""},
		{"f#enc#tmpl#link#import", ""},
		{"f#profile:work#perm:600#owner:root#group-r:wheel", ""},
		{"f##enc", ""},
		{"f#encrypted", "#encrypted was renamed to #enc"},
		{"f#template", "#template was renamed to #tmpl"},
		{"f#symlink", "#symlink was renamed to #link"},
		{"f#templte", "unknown attribute #templte"},
		{"f#perm:rw", `"rw" is not an octal mode`},
	}
	for _, tc := range tests {
		err := CheckAttrs(tc.name)
		switch {
		case tc.wantErr == "" && err != nil:
			t.Errorf("CheckAttrs(%q) = %v, want nil", tc.name, err)
		case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("CheckAttrs(%q) = %v, want %q", tc.name, err, tc.wantErr)
		}
	}
}

func TestScanRejectsUnknownAttribute(t *testing.T) {
	src := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(filepath.Join(src, ".config#typo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".config#typo", "a.conf"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	_, err := NewScanner("/home/testuser", "").Scan([]string{src})
	if err == nil || !strings.Contains(err.Error(), ".config#typo: unknown attribute #typo") {
		t.Errorf("Scan error = %v, want the directory and its unknown attribute", err)
	}
}

func TestTreeSelect(t *testing.T) {
	tree := &Tree{Entries: []*Entry{
		{TargetPath: "/h/a", IsDir: true},        // holds only an unchecked file
		{TargetPath: "/h/a/f"},                   //
		{TargetPath: "/h/b", IsDir: true},        // its own mode change is checked
		{TargetPath: "/h/b/f"},                   //
		{TargetPath: "/h/c", IsDir: true},        // still holds an unlisted file
		{TargetPath: "/h/c/f"},                   //
		{TargetPath: "/h/c/g"},                   //
		{TargetPath: "/h/empty", IsDir: true},    // checked
		{TargetPath: "/h/unwanted", IsDir: true}, // unchecked
	}}
	selected := tree.Select(map[string]bool{
		"/h/a/f": false, "/h/b": true, "/h/b/f": false, "/h/c/f": false, "/h/empty": true, "/h/unwanted": false,
	})

	var got []string
	for _, e := range selected.Entries {
		got = append(got, e.TargetPath)
	}
	if want := []string{"/h/b", "/h/c", "/h/c/g", "/h/empty"}; !slices.Equal(got, want) {
		t.Errorf("Select kept %v, want %v", got, want)
	}
}

// A mode that does not parse must not fall back to the default: the file may
// hold a secret.
func TestScannerRejectsInvalidModes(t *testing.T) {
	for _, cfg := range []string{
		"generate:\n  - {target: ~/.token, mode: 0o600, content: secret}\n",
		"perm: 0o600\n",
	} {
		dir := filepath.Join(t.TempDir(), "app")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".mate.yaml"), []byte(cfg), 0644); err != nil {
			t.Fatal(err)
		}
		_, err := NewScanner(t.TempDir(), "").Scan([]string{dir})
		if err == nil || !strings.Contains(err.Error(), `"0o600" is not an octal mode`) {
			t.Errorf("%s: got error %v", cfg, err)
		}
	}
}
