package source

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
	"github.com/subbeh/statemate/internal/config"
)

type Scanner struct {
	targetBase       string
	repoRoot         string
	dirConfigs       map[string]*config.DirConfig
	ignore           *gitignore.GitIgnore
	templateRenderer config.TemplateRenderer
}

func NewScanner(targetBase, repoRoot string) *Scanner {
	return NewScannerWithRenderer(targetBase, repoRoot, nil)
}

func NewScannerWithRenderer(targetBase, repoRoot string, renderer config.TemplateRenderer) *Scanner {
	return &Scanner{
		targetBase:       targetBase,
		repoRoot:         repoRoot,
		dirConfigs:       make(map[string]*config.DirConfig),
		templateRenderer: renderer,
	}
}

func NewScannerWithIgnore(targetBase, repoRoot string, renderer config.TemplateRenderer, patterns []string) *Scanner {
	s := NewScannerWithRenderer(targetBase, repoRoot, renderer)
	if len(patterns) > 0 {
		s.ignore = gitignore.CompileIgnoreLines(patterns...)
	}
	return s
}

func (s *Scanner) Scan(sources []string) (*Tree, error) {
	tree := &Tree{}

	for _, source := range sources {
		if err := s.scanSource(source, tree); err != nil {
			return nil, err
		}
	}

	tree.CheckConflicts()
	return tree, nil
}

func (s *Scanner) scanSource(sourceDir string, tree *Tree) error {
	dirCfg, err := config.LoadDirConfigRaw(sourceDir, s.templateRenderer)
	// Skipping a .mate.yaml that fails to render or parse would drop its
	// target_base and targets, deploying the source's files under the global
	// target base instead (~ rather than /). Without a renderer the file is read
	// unrendered, where template syntax is often not valid YAML, so only a
	// rendering scanner can tell a broken file from a templated one.
	if err != nil && s.templateRenderer != nil {
		return fmt.Errorf("%s: %w", dirConfigPath(sourceDir), err)
	}
	if dirCfg != nil {
		if _, err := strconv.ParseUint(dirCfg.Perm, 8, 32); dirCfg.Perm != "" && err != nil {
			return fmt.Errorf("%s: perm: %q is not an octal mode such as 600", dirConfigPath(sourceDir), dirCfg.Perm)
		}
		s.dirConfigs[sourceDir] = dirCfg
	}

	var dirIgnore *gitignore.GitIgnore
	if dirCfg != nil && len(dirCfg.Ignore) > 0 {
		dirIgnore = gitignore.CompileIgnoreLines(dirCfg.Ignore...)
	}

	if dirCfg != nil && len(dirCfg.Generate) > 0 {
		if err := s.processGenerateDirectives(sourceDir, dirCfg, tree); err != nil {
			return err
		}
	}

	sourceName := filepath.Base(sourceDir)
	if err := CheckAttrs(sourceName); err != nil {
		return fmt.Errorf("%s: %w", sourceDir, err)
	}

	start := len(tree.Entries)
	err = filepath.WalkDir(sourceDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relToSource, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}

		if relToSource == "." {
			return nil
		}

		if s.shouldSkip(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if s.isIgnored(filepath.Join(sourceName, relToSource), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if matchesIgnore(dirIgnore, relToSource, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if err := CheckAttrs(d.Name()); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		for _, entry := range s.buildEntries(sourceDir, path, relToSource, info, dirCfg) {
			tree.AddEntry(entry)
		}

		return nil
	})
	if err != nil {
		return err
	}
	tree.Entries = append(tree.Entries[:start], dropRemappedDirs(tree.Entries[start:], sourceDir)...)
	return nil
}

// dropRemappedDirs drops the directories whose contents a deeper `targets` key
// deploys elsewhere, so that apply does not create them empty. A directory with
// nothing beneath it in the source still deploys.
func dropRemappedDirs(entries []*Entry, sourceDir string) []*Entry {
	dirs := make(map[string][]*Entry)
	for _, e := range entries {
		if e.IsDir {
			dirs[e.SourcePath] = append(dirs[e.SourcePath], e)
		}
	}
	filled := make(map[string]bool) // source directories with entries beneath them
	used := make(map[*Entry]bool)   // directories with an entry beneath their target
	for _, e := range entries {
		for p := filepath.Dir(e.SourcePath); len(p) > len(sourceDir); p = filepath.Dir(p) {
			filled[p] = true
			for _, d := range dirs[p] {
				if strings.HasPrefix(e.TargetPath, d.TargetPath+string(filepath.Separator)) {
					used[d] = true
				}
			}
		}
	}
	kept := entries[:0]
	for _, e := range entries {
		if !e.IsDir || !filled[e.SourcePath] || used[e] {
			kept = append(kept, e)
		}
	}
	return kept
}

// buildEntries returns one entry per target path: a file under a `targets`
// mapping with several paths is deployed to each of them.
func (s *Scanner) buildEntries(sourceDir, fullPath, relPath string, info os.FileInfo, dirCfg *config.DirConfig) []*Entry {
	name, attrs := ParseAttrs(filepath.Base(fullPath))

	_, sourceDirAttrs := ParseAttrs(filepath.Base(sourceDir))
	parentAttrs := s.getParentAttrs(filepath.Dir(relPath))
	parentAttrs.Merge(sourceDirAttrs)
	attrs.Merge(parentAttrs)

	if dirCfg != nil {
		if dirCfg.Profile != "" && attrs.Profile == "" {
			attrs.Profile = dirCfg.Profile
		}
		if dirCfg.Owner != "" && attrs.Owner == "" {
			attrs.Owner = dirCfg.Owner
		}
		if dirCfg.Group != "" && attrs.Group == "" {
			attrs.Group = dirCfg.Group
		}
		// perm: is the default mode for files. A file mode such as 644 lacks the
		// execute bit a directory needs to be entered, so applying it to
		// directories would lock apply out of them.
		if dirCfg.Perm != "" && attrs.Perm == 0 && !info.IsDir() {
			if p, err := strconv.ParseUint(dirCfg.Perm, 8, 32); err == nil {
				attrs.Perm = uint32(p)
			}
		}
	}

	mode := info.Mode()
	// The link itself is always 0777 on Linux; its content deserves the mode of the file.
	if mode&os.ModeSymlink != 0 && !attrs.Symlink {
		if dest, err := os.Stat(fullPath); err == nil && !dest.IsDir() {
			mode = os.ModeSymlink | dest.Mode().Perm()
		}
	}

	var entries []*Entry
	targetPaths, pinned := s.resolveTargets(relPath, name, dirCfg)
	for _, targetPath := range targetPaths {
		entries = append(entries, &Entry{
			SourcePath: fullPath,
			SourceDir:  sourceDir,
			TargetPath: targetPath,
			RelPath:    relPath,
			Name:       name,
			Attrs:      attrs,
			IsDir:      info.IsDir(),
			Mode:       mode,
			Pinned:     pinned,
		})
	}
	return entries
}

// resolveTargets returns the entry's target paths, and whether a `targets` key
// names the entry's whole path.
func (s *Scanner) resolveTargets(relPath, name string, dirCfg *config.DirConfig) ([]string, bool) {
	parts := strings.Split(relPath, string(filepath.Separator))
	cleanParts := make([]string, 0, len(parts))

	for _, p := range parts {
		baseName, _ := ParseAttrs(p)
		cleanParts = append(cleanParts, baseName)
	}

	if len(cleanParts) > 0 {
		cleanParts[len(cleanParts)-1] = name
	}

	targetBase := s.targetBase
	if dirCfg != nil {
		if dirCfg.TargetBase != "" {
			targetBase = expandHome(dirCfg.TargetBase)
		} else if overrides, n := longestTargetKey(dirCfg.Targets, cleanParts); n > 0 {
			rest := filepath.Join(cleanParts[n:]...)
			targets := make([]string, 0, len(overrides))
			for _, override := range overrides {
				targets = append(targets, filepath.Join(s.mappedBase(override), rest))
			}
			return targets, n == len(cleanParts)
		}
	}

	return []string{filepath.Join(targetBase, filepath.Join(cleanParts...))}, false
}

// longestTargetKey returns the values of the `targets` key with the most path
// components that prefixes parts, and that count; 0 when no key matches.
func longestTargetKey(targets map[string]config.StringList, parts []string) (config.StringList, int) {
	var best config.StringList
	bestLen := 0
	for key, values := range targets {
		keyParts := strings.Split(filepath.Clean(key), string(filepath.Separator))
		if len(values) == 0 || len(keyParts) <= bestLen || len(keyParts) > len(parts) || !slices.Equal(keyParts, parts[:len(keyParts)]) {
			continue
		}
		best, bestLen = values, len(keyParts)
	}
	return best, bestLen
}

// mappedBase resolves a `targets` path. A relative path is taken relative to the
// global target base, so `.config` means ~/.config.
func (s *Scanner) mappedBase(path string) string {
	path = expandHome(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.targetBase, path)
	}
	return path
}

func expandHome(path string) string {
	if path == "~" {
		home, _ := os.UserHomeDir()
		return home
	}
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, path[2:])
	}
	return path
}

func (s *Scanner) getParentAttrs(relDir string) Attrs {
	var attrs Attrs
	parts := strings.Split(relDir, string(filepath.Separator))
	for _, p := range parts {
		_, partAttrs := ParseAttrs(p)
		if partAttrs.Profile != "" {
			attrs.Profile = partAttrs.Profile
		}
		if partAttrs.Perm != 0 {
			attrs.Perm = partAttrs.Perm
		}
		if partAttrs.PermR != 0 {
			attrs.PermR = partAttrs.PermR
		}
		if partAttrs.Owner != "" {
			attrs.Owner = partAttrs.Owner
		}
		if partAttrs.OwnerR != "" {
			attrs.OwnerR = partAttrs.OwnerR
		}
		if partAttrs.Group != "" {
			attrs.Group = partAttrs.Group
		}
		if partAttrs.GroupR != "" {
			attrs.GroupR = partAttrs.GroupR
		}
	}
	return attrs
}

// dirConfigPath names the source's .mate config file for error messages, in the
// order config.LoadDirConfigRaw looks for it.
func dirConfigPath(sourceDir string) string {
	for _, name := range []string{".mate.yaml", ".mate.yml", ".mate.toml"} {
		path := filepath.Join(sourceDir, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return filepath.Join(sourceDir, ".mate.yaml")
}

func (s *Scanner) shouldSkip(name string) bool {
	switch name {
	case ".git", ".mate.yaml", ".mate.yml", ".mate.toml", ".matescripts":
		return true
	}
	return false
}

func (s *Scanner) isIgnored(relPath string, isDir bool) bool {
	return matchesIgnore(s.ignore, relPath, isDir)
}

func matchesIgnore(ignore *gitignore.GitIgnore, relPath string, isDir bool) bool {
	if ignore == nil {
		return false
	}

	checkPath := relPath
	if isDir {
		checkPath = relPath + "/"
	}

	return ignore.MatchesPath(checkPath)
}

func (s *Scanner) processGenerateDirectives(sourceDir string, dirCfg *config.DirConfig, tree *Tree) error {
	for _, gen := range dirCfg.Generate {
		targetPath := expandHome(gen.Target)
		targetBase := s.targetBase
		if dirCfg.TargetBase != "" {
			targetBase = expandHome(dirCfg.TargetBase)
		}
		if !filepath.IsAbs(targetPath) {
			targetPath = filepath.Join(targetBase, targetPath)
		}

		var perm uint32
		if gen.Mode != "" {
			p, err := strconv.ParseUint(gen.Mode, 8, 32)
			if err != nil {
				return fmt.Errorf("%s: generate %s: mode %q is not an octal mode such as 600", dirConfigPath(sourceDir), gen.Target, gen.Mode)
			}
			perm = uint32(p)
		}

		entry := &Entry{
			SourcePath:       sourceDir,
			SourceDir:        sourceDir,
			TargetPath:       targetPath,
			RelPath:          strings.TrimPrefix(targetPath, s.targetBase+"/"),
			Name:             filepath.Base(targetPath),
			IsDir:            false,
			Mode:             os.FileMode(0644),
			Generated:        true,
			GeneratedContent: gen.Content,
			Attrs: Attrs{
				Perm:    perm,
				Profile: gen.Profile,
			},
		}

		if dirCfg.Owner != "" {
			entry.Attrs.Owner = dirCfg.Owner
		}
		if dirCfg.Group != "" {
			entry.Attrs.Group = dirCfg.Group
		}

		tree.AddEntry(entry)
	}

	return nil
}

func (s *Scanner) DirConfig(sourceDir string) *config.DirConfig {
	return s.dirConfigs[sourceDir]
}
