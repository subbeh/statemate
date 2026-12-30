package cli

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/hooks"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/target"
	"github.com/subbeh/statemate/internal/util"
)

var renameCmd = &cobra.Command{
	Use:   "rename <source> <new-name>",
	Short: "Rename a managed file",
	Long: `Rename a managed file in both source and target.

This renames every target of the file and then the source file, and updates
tracking. If a target cannot be renamed, the source keeps its name and the
command can be run again. A target you edited by hand is renamed as it is, and
still shows as a conflict. A target that another source file deployed, such as
the variant for another profile, stays. So does one that mate never deployed,
when the file is not for this profile.

<source> names the file by its source, with or without the attributes, or by
its target. It is a path like any other: absolute, under ~, or relative to the
current directory, and a relative path that is not there is also looked up in
the source directory. A bare file name is not searched for.

Attributes belong to the source file only; the target is always named
without them. If <new-name> has no attributes, the source keeps the ones it
already has. If it has any, they replace the source's attributes, so give the
full set. #enc cannot be added or dropped this way, since that would
not change the content: use 'mate encrypt' or 'mate decrypt'.

Hooks matching the old or the new target path run afterwards, with a
confirmation prompt (see 'mate hooks').`,
	Example: `  mate rename nvim/.config/nvim/init.lua init.vim
  mate rename ~/.zshrc .zshrc.bak
  mate rename git/.gitconfig#tmpl .gitconfig.local
      (source becomes .gitconfig.local#tmpl, target .gitconfig.local)
  mate rename ssh/.ssh/config config#perm:600
      (changes only the attributes; the target keeps its name)`,
	Args:              cobra.ExactArgs(2),
	RunE:              runRename,
	ValidArgsFunction: completeFilePaths,
}

func init() {
	rootCmd.AddCommand(renameCmd)
}

func runRename(cmd *cobra.Command, args []string) error {
	env, err := newEnv(cmd)
	if err != nil {
		return err
	}

	newName := args[1]
	entries, err := env.ResolveTargets(args[0])
	if err != nil {
		return err
	}
	// They differ only in their target.
	entry := entries[0]

	newSourceName, newTargetName, err := renamedNames(filepath.Base(entry.SourcePath), newName)
	if err != nil {
		return err
	}
	// Changing only the attributes leaves the targets where they are.
	targetRenamed := newTargetName != entry.Name
	// The key would no longer match the renamed file, so it would deploy elsewhere.
	if entry.Pinned && targetRenamed {
		return fmt.Errorf("%s is named by a targets key in its source's .mate.yaml: rename the key and the file by hand", entry.RelPath)
	}
	newSourcePath := filepath.Join(filepath.Dir(entry.SourcePath), newSourceName)
	newTargetPath := func(e *source.Entry) string {
		if !targetRenamed {
			return e.TargetPath
		}
		return filepath.Join(filepath.Dir(e.TargetPath), newTargetName)
	}

	if _, err := os.Lstat(newSourcePath); err == nil {
		return fmt.Errorf("target already exists: %s", newSourcePath)
	}

	db, err := plan.OpenState(env.Config)
	if err != nil {
		return fmt.Errorf("opening state database: %w", err)
	}
	defer func() { _ = db.Close() }()

	entries, err = ownTargets(env, entries, db)
	if err != nil {
		return err
	}
	// Checked before anything moves. A target that already moved is no clash: an
	// earlier run may have stopped halfway.
	for _, e := range entries {
		to := newTargetPath(e)
		if targetRenamed && target.Exists(e.TargetPath) && target.Exists(to) {
			return fmt.Errorf("target already exists: %s", util.ShortenPath(to))
		}
	}

	// The old target is gone and the new one is written; both can trigger
	// hooks. Only sources of the active profile contribute source hooks.
	srcDir := hooks.OwningSource(entry.SourcePath, env.SourcePaths)
	removal, err := newRemovalHooks(env, db)
	if err != nil {
		return err
	}
	// The source goes last: when a target cannot be renamed, the command can be
	// run again.
	for _, e := range entries {
		to := newTargetPath(e)
		if err := target.Move(e.TargetPath, to, newSourcePath, db); err != nil {
			return fmt.Errorf("renaming target: %w", err)
		}
		if targetRenamed && target.Exists(to) {
			slog.Info("moved", "target", e.TargetPath, "to", to)
			for _, path := range []string{e.TargetPath, to} {
				if err := removal.note(hooks.Change{Path: path, SourceDir: srcDir}); err != nil {
					return err
				}
			}
		}
	}
	if err := os.Rename(entry.SourcePath, newSourcePath); err != nil {
		return fmt.Errorf("renaming file: %w", err)
	}
	slog.Info("source", "action", "rename", "path", entry.SourcePath, "to", newSourcePath)

	fmt.Println(bold("Renamed:"))
	fmt.Printf("  source: %s -> %s\n", util.ShortenPath(entry.SourcePath), util.ShortenPath(newSourcePath))
	for _, e := range entries {
		if targetRenamed {
			fmt.Printf("  target: %s -> %s\n", util.ShortenPath(e.TargetPath), util.ShortenPath(newTargetPath(e)))
		} else {
			fmt.Printf("  target: %s (unchanged)\n", util.ShortenPath(e.TargetPath))
		}
	}
	return removal.run(false)
}

// renamedNames works out the new source and target file names for renaming the
// source file sourceName to newName. Attributes belong to the source only, so
// the target is always the attribute-free name. A newName without attributes
// keeps the source's existing ones, so a plain rename does not silently turn
// a template or encrypted file into an ordinary one; a newName with attributes
// replaces them.
//
// #enc describes the content rather than how it is deployed, so it can
// only be changed by mate encrypt and mate decrypt, which convert the content
// to match.
func renamedNames(sourceName, newName string) (newSourceName, newTargetName string, err error) {
	newBase, newAttrs := source.ParseAttrs(newName)
	_, oldAttrs := source.ParseAttrs(sourceName)
	if newBase == "" {
		return "", "", fmt.Errorf("new name %q has no file name before its attributes", newName)
	}

	newSourceName = newName
	if !strings.Contains(newName, "#") {
		if i := strings.Index(sourceName, "#"); i != -1 {
			newSourceName = newName + sourceName[i:]
		}
		newAttrs = oldAttrs
	}
	// A bad attribute would make every later source scan fail.
	if err := source.CheckAttrs(newSourceName); err != nil {
		return "", "", err
	}

	if newAttrs.Encrypted != oldAttrs.Encrypted {
		if oldAttrs.Encrypted {
			return "", "", fmt.Errorf("%s drops #enc from %s: use 'mate decrypt' to decrypt it", newName, sourceName)
		}
		return "", "", fmt.Errorf("%s adds #enc to %s: use 'mate encrypt' to encrypt it", newName, sourceName)
	}

	return newSourceName, newBase, nil
}
