package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/tw"
	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/profile"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/util"
)

var managedCmd = &cobra.Command{
	Use:   "managed [path]",
	Short: "List all managed files",
	Long: `List all files in source directories that are managed by mate.

Files from every source are listed, including those only some profiles use;
ACTIVE marks the ones the current profile deploys.

With no argument, lists every managed file. With an argument, filters the list:

  - A path to an existing file (absolute, or relative to the current directory)
    matches only that file, whether you give its target or its source path.
  - A path to an existing directory lists every managed file under it, whether
    you give a target or a source directory ('.' is the current directory).
  - Anything else is treated as a name fragment, so 'mate managed nvim' lists
    every file in the nvim source, and 'mate managed profile.d' every file in
    any directory of that name.`,
	Example: `  mate managed                    # all managed files
  mate managed ~/.ssh/config      # just that file
  mate managed .                  # managed files under the current directory
  mate managed profile.d          # files in any directory named profile.d
  mate managed config             # that file if it exists here, else all matches
  mate managed nvim               # everything in the nvim source`,
	Args:              cobra.MaximumNArgs(1),
	RunE:              runManaged,
	ValidArgsFunction: completeSourceDirs,
}

func init() {
	rootCmd.AddCommand(managedCmd)
	supportJSON(managedCmd)
}

func runManaged(cmd *cobra.Command, args []string) error {
	env, err := newEnv(cmd)
	if err != nil {
		return err
	}
	cfg, profileName := env.Config, env.Profile

	allSources := profile.AllSources(cfg)
	allSourcePaths := cfg.ResolveSourcePaths(allSources)

	// Without a profile apply deploys every #profile: file, as here.
	var profileChain []string
	if profileName != "" {
		profileChain = profile.InheritanceChain(cfg, profileName)
	}

	activeSources := profile.ResolveSources(cfg, profileName)
	activeSourceSet := make(map[string]bool)
	for _, s := range activeSources {
		activeSourceSet[s] = true
	}

	tree, err := env.Scanner.Scan(allSourcePaths)
	if err != nil {
		return fmt.Errorf("scanning sources: %w", err)
	}

	var filterPath string
	if len(args) > 0 {
		filterPath = args[0]
	}

	var data [][]string
	payload := []managedJSON{}
	for _, e := range tree.Files() {
		srcPath := filepath.Join(filepath.Base(e.SourceDir), e.RelPath)

		if filterPath != "" && !matchesManagedFilter(e, srcPath, filterPath) {
			continue
		}

		active := isActiveForProfile(e, profileChain, activeSourceSet, cfg.SourceDir())
		payload = append(payload, managedJSON{
			Target:     e.TargetPath,
			Source:     e.SourcePath,
			SourceName: extractSourceDir(e),
			Active:     active,
			Attrs:      attrsPayload(e.Attrs),
		})
		destPath := util.ShortenPath(e.TargetPath)
		attrs := formatAttrs(e.Attrs)

		status := ""
		if active {
			status = "*"
		}

		data = append(data, []string{destPath, srcPath, status, attrs})
	}

	if wantsJSON(cmd) {
		return printJSON(payload)
	}

	table := tablewriter.NewTable(os.Stdout,
		tablewriter.WithHeader([]string{"TARGET", "SOURCE", "ACTIVE", "ATTRIBUTES"}),
		tablewriter.WithAlignment(tw.Alignment{tw.AlignLeft, tw.AlignLeft, tw.AlignCenter, tw.AlignLeft}),
		tablewriter.WithRendition(tw.Rendition{
			Borders: tw.BorderNone,
			Settings: tw.Settings{
				Separators: tw.SeparatorsNone,
				Lines:      tw.LinesNone,
			},
		}),
	)

	_ = table.Bulk(data)
	_ = table.Render()
	return nil
}

// matchesManagedFilter reports whether an entry matches the user's filter.
//
// A filter that resolves to a real path (absolute, or relative to the current
// directory) matches only the entry with that exact target or source path. This
// makes a path an unambiguous lookup -- "mate managed ~/.ssh/config" from any
// directory returns exactly that file rather than every target ending in
// "/config".
//
// A filter that resolves to a directory matches every entry under it, by target
// or source path.
//
// Anything else is treated as a name fragment and matched loosely, which keeps
// "mate managed nvim" listing a whole source.
func matchesManagedFilter(e *source.Entry, srcPath, filter string) bool {
	if abs, ok := resolveFilterPath(filter); ok {
		target, src := resolveSymlinks(e.TargetPath), resolveSymlinks(e.SourcePath)
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			return strings.HasPrefix(target, abs+"/") || strings.HasPrefix(src, abs+"/")
		}
		return target == abs || src == abs
	}

	// A fragment also names a directory (or run of them) anywhere in the path.
	// Only directories count: a file name stays with the matches below.
	seg := "/" + strings.Trim(filter, "/") + "/"
	if strings.Contains(filepath.Dir(e.TargetPath)+"/", seg) || strings.Contains(filepath.Dir(e.SourcePath)+"/", seg) {
		return true
	}

	// Match against source relative path
	if strings.HasPrefix(srcPath, filter) || strings.HasSuffix(srcPath, "/"+filter) {
		return true
	}
	// Match against target path (absolute or basename)
	if e.TargetPath == filter || strings.HasSuffix(e.TargetPath, "/"+filter) {
		return true
	}
	// Match against relative path within source
	if e.RelPath == filter || strings.HasPrefix(e.RelPath, filter+"/") || strings.HasSuffix(e.RelPath, "/"+filter) {
		return true
	}
	return false
}

// resolveFilterPath resolves a filter to an absolute path when it names an
// existing file, reporting false when it should be treated as a name fragment.
//
// A bare name like "config" is only treated as a path when it exists in the
// current directory; otherwise it stays a fragment so loose matching still works
// from unrelated directories.
func resolveFilterPath(filter string) (string, bool) {
	abs, err := util.AbsPath(filter)
	if err != nil {
		return "", false
	}
	if _, err := os.Lstat(abs); err != nil {
		return "", false
	}
	return resolveSymlinks(abs), true
}

// isActiveForProfile reports whether apply would deploy the entry. A #profile:
// file is deployed for any profile in the inheritance chain, not only the
// active one -- the same rule as source.Tree.FilterByProfile. A nil chain means
// no profile is active, in which case apply does not filter by profile at all.
func isActiveForProfile(e *source.Entry, profileChain []string, activeSources map[string]bool, sourceDir string) bool {
	if e.Attrs.Profile != "" && profileChain != nil && !slices.Contains(profileChain, e.Attrs.Profile) {
		return false
	}

	for src := range activeSources {
		fullPath := src
		if !filepath.IsAbs(src) {
			fullPath = filepath.Join(sourceDir, src)
		}
		if strings.HasPrefix(e.SourcePath, fullPath+"/") || e.SourcePath == fullPath {
			return true
		}
	}

	return false
}

func attrsPayload(a source.Attrs) attrsJSON {
	perm := ""
	if a.Perm != 0 {
		perm = fmt.Sprintf("%04o", a.Perm)
	}
	return attrsJSON{
		Profile: a.Profile,
		Perm:    perm,
		Owner:   a.Owner,
		Group:   a.Group,
		Enc:     a.Encrypted,
		Tmpl:    a.Template,
		Link:    a.Symlink,
		Import:  a.Import,
	}
}

func formatAttrs(a source.Attrs) string {
	var parts []string

	if a.Profile != "" {
		parts = append(parts, "profile:"+a.Profile)
	}
	if a.Perm != 0 {
		parts = append(parts, fmt.Sprintf("perm:%04o", a.Perm))
	}
	if a.Owner != "" {
		parts = append(parts, "owner:"+a.Owner)
	}
	if a.Group != "" {
		parts = append(parts, "group:"+a.Group)
	}
	if a.Encrypted {
		parts = append(parts, "enc")
	}
	if a.Template {
		parts = append(parts, "tmpl")
	}
	if a.Symlink {
		parts = append(parts, "link")
	}
	if a.Import {
		parts = append(parts, "import")
	}

	return strings.Join(parts, ", ")
}
