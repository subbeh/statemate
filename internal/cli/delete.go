package cli

import (
	"fmt"
	"log/slog"
	"os"
	"slices"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/plan"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/target"
	"github.com/subbeh/statemate/internal/util"
)

var deleteCmd = &cobra.Command{
	Use:   "delete <path>",
	Short: "Delete file from source and target",
	Long: `Delete a managed file from the source and the target, and stop tracking it.

Give the target path, meaning the deployed file, or the source file. It is a
path like any other: absolute, under ~, or relative to the current directory,
and a relative path that is not there is also looked up in the source
directory. The file may come from any source, not only the current profile's.
Every target of the file is deleted as well unless --keep-target is given, and
the deletion is confirmed unless --force (or --noconfirm) is. A target that
another source file deployed, such as the variant for another profile, stays.
So does one that mate never deployed, when the file is not for this profile.

The source is deleted last. If a target cannot be removed, the source is still
there and the command can be run again.

Hooks matching a removed target run afterwards (see 'mate hooks'); --force
also confirms them. Nothing runs with --keep-target.`,
	Example: `  mate delete ~/.config/nvim/init.lua
  mate delete --keep-target ~/.zshrc`,
	Args:              cobra.ExactArgs(1),
	RunE:              runDelete,
	ValidArgsFunction: completeManagedFiles,
}

var (
	deleteForce      bool
	deleteKeepTarget bool
)

func init() {
	rootCmd.AddCommand(deleteCmd)
	deleteCmd.Flags().BoolVarP(&deleteForce, "force", "f", false, "don't prompt for confirmation")
	deleteCmd.Flags().BoolVar(&deleteForce, "noconfirm", false, "same as --force")
	deleteCmd.Flags().BoolVar(&deleteKeepTarget, "keep-target", false, "keep the target file, only delete source")
}

func runDelete(cmd *cobra.Command, args []string) error {
	env, err := newEnv(cmd)
	if err != nil {
		return err
	}

	entries, err := env.ResolveTargets(args[0])
	if err != nil {
		return err
	}
	sourcePath := entries[0].SourcePath

	db, err := plan.OpenState(env.Config)
	if err != nil {
		return fmt.Errorf("opening state database: %w", err)
	}
	defer func() { _ = db.Close() }()

	entries, err = ownTargets(env, entries, db)
	if err != nil {
		return err
	}

	removal, err := newRemovalHooks(env, db)
	if err != nil {
		return err
	}

	if !deleteForce {
		fmt.Println(bold("Will remove:"))
		fmt.Printf("  Source: %s\n", util.ShortenPath(sourcePath))
		if !deleteKeepTarget {
			for _, e := range entries {
				fmt.Printf("  Target: %s\n", util.ShortenPath(e.TargetPath))
			}
		}
		ok, err := util.Confirm("Continue? [y/N] ", false)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Println("Aborted")
			return nil
		}
	}

	// The source goes last: when a target cannot be removed, nothing is lost and
	// the command can be run again.
	for _, e := range entries {
		if deleteKeepTarget {
			if err := db.DeleteFile(e.TargetPath); err != nil {
				return fmt.Errorf("removing from database: %w", err)
			}
			continue
		}
		if err := target.Remove(e.TargetPath, db); err != nil {
			return fmt.Errorf("removing target: %w", err)
		}
		slog.Info("removed", "target", e.TargetPath)
		fmt.Printf("Removed target: %s\n", util.ShortenPath(e.TargetPath))
		if err := removal.note(hookChanges([]*source.Entry{e}, env.SourcePaths)[0]); err != nil {
			return err
		}
	}

	if err := os.Remove(sourcePath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing source: %w", err)
	}
	slog.Info("source", "action", "delete", "path", sourcePath)
	fmt.Printf("Removed source: %s\n", util.ShortenPath(sourcePath))

	return removal.run(deleteForce)
}

// ownTargets leaves out the targets that another source file put in place, such
// as this profile's variant of a file that is deleted for another profile. One
// without a record is only ours when this profile deploys the file there.
func ownTargets(env *plan.Env, entries []*source.Entry, db *state.DB) ([]*source.Entry, error) {
	p, err := env.Plan()
	if err != nil {
		return nil, err
	}
	deployed := func(e *source.Entry) bool {
		return slices.ContainsFunc(p.Tree.Files(), func(d *source.Entry) bool {
			return d.SourcePath == e.SourcePath && d.TargetPath == e.TargetPath
		})
	}
	var own []*source.Entry
	for _, e := range entries {
		rec, err := db.GetFile(e.TargetPath)
		if err != nil {
			return nil, err
		}
		if (rec == nil && deployed(e)) || (rec != nil && !otherFile(rec.SourcePath, e.SourcePath)) {
			own = append(own, e)
		}
	}
	return own, nil
}

// otherFile reports whether recorded is a different file than path. One that is
// gone is not: it was renamed or encrypted into path.
func otherFile(recorded, path string) bool {
	a, errA := os.Lstat(recorded)
	b, errB := os.Lstat(path)
	return errA == nil && errB == nil && !os.SameFile(a, b)
}
