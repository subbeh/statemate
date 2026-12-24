package target

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"

	"github.com/fatih/color"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/template"
	"github.com/subbeh/statemate/internal/util"
)

type Applier struct {
	// DiffTool is the external tool a conflict's [d]iff runs, empty for diff -u.
	DiffTool string

	db      *state.DB
	tmplCtx *template.Context
	enc     *encrypt.AgeEncryptor
	dryRun  bool
	force   bool
	list    bool
}

type ApplyResult struct {
	Applied  int
	Skipped  int
	Imported int
	Errors   []error
	DryRun   bool
	// Written lists the files whose content was written (or, under dry-run,
	// would be). Mode-only fixes are left out: nothing on disk changed that a
	// hook would need to react to.
	Written []*source.Entry
	// Unreadable lists the targets left alone because they could not be compared.
	Unreadable []string
}

type ChangeStatus int

const (
	StatusUnchanged ChangeStatus = iota
	StatusNew
	StatusModified
	StatusConflict
	StatusStateOnly // content matches but state DB needs update
	StatusSkipped   // cannot access file (permission denied, no sudo)
	StatusImport    // #import file whose target changed: copy target back to source
)

func (s ChangeStatus) String() string {
	switch s {
	case StatusUnchanged:
		return "unchanged"
	case StatusNew:
		return "new"
	case StatusModified:
		return "modified"
	case StatusConflict:
		return "conflict"
	case StatusStateOnly:
		return "state-only"
	case StatusSkipped:
		return "skipped"
	case StatusImport:
		return "import"
	default:
		return "unknown"
	}
}

// Marker is the colored one-character prefix that lists a change.
func (s ChangeStatus) Marker() string {
	switch s {
	case StatusNew:
		return color.GreenString("+")
	case StatusModified:
		return color.YellowString("~")
	case StatusConflict:
		return color.RedString("!")
	case StatusImport:
		// Points back at the source: this file moves the other way.
		return color.CyanString("<")
	default:
		return ""
	}
}

func NewApplier(db *state.DB, tmplCtx *template.Context, enc *encrypt.AgeEncryptor, dryRun, force, list bool) *Applier {
	return &Applier{
		db:      db,
		tmplCtx: tmplCtx,
		enc:     enc,
		dryRun:  dryRun,
		force:   force,
		list:    list,
	}
}

func (a *Applier) Apply(tree *source.Tree) (*ApplyResult, error) {
	result := &ApplyResult{DryRun: a.dryRun}

	emptyDirs := tree.EmptyDirTargets()

	for _, dir := range tree.Dirs() {
		if a.dryRun {
			// Only an empty directory is worth reporting: the rest come along with
			// the files inside them, which are listed separately.
			if _, err := statDir(dir.TargetPath); os.IsNotExist(err) && emptyDirs[dir.TargetPath] {
				fmt.Printf("%s %s\n", StatusNew.Marker(), dir.TargetPath)
				result.Applied++
			}
			continue
		}

		info, err := statDir(dir.TargetPath)
		if isPermissionDenied(err) && !a.force {
			result.Unreadable = append(result.Unreadable, dir.TargetPath)
			continue
		}
		// An existing directory needs no work unless an attribute it does not
		// already satisfy asks for it. This matters most for mapped roots like
		// etc#owner-r:root: /etc -- creating them is a no-op, and reapplying
		// attributes that already hold would prompt for sudo on every apply.
		if err == nil && info.IsDir() && dirAttrsMatch(info, dir.Attrs) {
			continue
		}
		if err := makeDir(dir); err != nil {
			return nil, fmt.Errorf("creating directory %s: %w", dir.TargetPath, err)
		}
		// Creating an empty directory is the whole point of its entry, so it counts
		// towards the summary -- as it already does under --dry-run.
		if os.IsNotExist(err) && emptyDirs[dir.TargetPath] {
			slog.Info("wrote", "target", dir.TargetPath, "status", StatusNew)
			if a.list {
				fmt.Printf("%s %s\n", StatusNew.Marker(), dir.TargetPath)
			}
			result.Applied++
		}
	}

	for _, entry := range tree.Files() {
		change, err := computeChange(entry, a.db, &ComputeOpts{TmplCtx: a.tmplCtx, Enc: a.enc})
		if err != nil {
			return nil, fmt.Errorf("checking %s: %w", entry.SourcePath, err)
		}

		switch change.Status {
		case StatusUnchanged:
			result.Skipped++
			continue

		case StatusStateOnly:
			// Content matches target, just need to update state DB
			if !a.dryRun {
				if err := saveRecord(entry, change.NewHash, change.applyHash, a.db); err != nil {
					return nil, fmt.Errorf("recording state for %s: %w", entry.SourcePath, err)
				}
			}
			result.Skipped++
			continue

		case StatusSkipped:
			// Writing it would replace content nobody has seen.
			if !a.force {
				result.Unreadable = append(result.Unreadable, entry.TargetPath)
				continue
			}

		case StatusImport:
			// An #import file whose target moved on its own: the target is
			// authoritative, so copy it back into the source without asking.
			if a.dryRun {
				fmt.Printf("Would import %s -> %s\n", util.ShortenPath(entry.TargetPath), entry.SourcePath)
			} else {
				if err := a.importFile(entry); err != nil {
					return nil, fmt.Errorf("importing %s: %w", entry.TargetPath, err)
				}
				fmt.Printf("%s %s (imported)\n", color.CyanString("←"), util.ShortenPath(entry.TargetPath))
			}
			result.Imported++
			continue

		case StatusConflict:
			if !a.force {
				action, err := a.promptConflict(change)
				if err != nil {
					return nil, err
				}
				slog.Debug("conflict", "target", entry.TargetPath, "action", action)
				switch action {
				case "skip":
					result.Skipped++
					continue
				case "abort":
					return nil, fmt.Errorf("aborted by user")
				case "import":
					if a.dryRun {
						fmt.Printf("Would import %s -> %s\n", entry.TargetPath, entry.SourcePath)
					} else {
						if err := a.importFile(entry); err != nil {
							return nil, fmt.Errorf("importing %s: %w", entry.TargetPath, err)
						}
						fmt.Printf("Imported %s -> %s\n", entry.TargetPath, entry.SourcePath)
					}
					result.Imported++
					continue
				}
			}
		}

		if a.dryRun {
			a.printChange(change)
			result.Applied++
			if !change.PermOnly {
				result.Written = append(result.Written, entry)
			}
			continue
		}

		if err := a.applyFile(entry, change.NewHash); err != nil {
			return nil, fmt.Errorf("applying %s: %w", entry.SourcePath, err)
		}
		slog.Info("wrote", "target", entry.TargetPath, "status", change.Status)
		if a.list {
			a.printChange(change)
		}
		result.Applied++
		if !change.PermOnly {
			result.Written = append(result.Written, entry)
		}
	}

	return result, nil
}

func (a *Applier) applyFile(entry *source.Entry, sourceHash string) error {
	if entry.Attrs.Symlink {
		if err := writeLink(entry, sourceHash, a.db); err != nil {
			return fmt.Errorf("creating symlink: %w", err)
		}
		return nil
	}

	content, err := render(entry, a.tmplCtx, a.enc)
	if err != nil {
		return err
	}
	return writeFile(entry, content, sourceHash, a.db)
}

// dirAttrsMatch reports whether an existing directory already has the mode and
// ownership its attributes ask for. When an owner or group cannot be resolved it
// reports false, so the chown that follows surfaces the lookup error.
func dirAttrsMatch(info os.FileInfo, attrs source.Attrs) bool {
	if attrs.Perm != 0 && info.Mode().Perm() != os.FileMode(attrs.Perm) {
		return false
	}
	if attrs.Owner == "" && attrs.Group == "" {
		return true
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	if attrs.Owner != "" {
		u, err := user.Lookup(attrs.Owner)
		if err != nil || u.Uid != strconv.FormatUint(uint64(stat.Uid), 10) {
			return false
		}
	}
	if attrs.Group != "" {
		g, err := user.LookupGroup(attrs.Group)
		if err != nil || g.Gid != strconv.FormatUint(uint64(stat.Gid), 10) {
			return false
		}
	}
	return true
}

func (a *Applier) promptConflict(change *Change) (string, error) {
	fmt.Printf("\n%s %s\n", color.RedString("Conflict:"), change.Entry.TargetPath)
	fmt.Printf("  Target has been modified since last apply\n")

	// Importing a #link would write the target's content through the source
	// link, into whatever it points at.
	canImport := !change.Entry.Attrs.Template && !change.Entry.Attrs.Symlink
	switch {
	case change.Entry.Attrs.Template:
		fmt.Printf("  Source is a template, so it cannot be imported; edit it with 'mate edit %s'\n", util.ShortenPath(change.Entry.TargetPath))
	case change.Entry.Attrs.Symlink:
		fmt.Printf("  Source is a #link, so it cannot be imported; re-point %s instead\n", change.Entry.SourcePath)
	}
	var prompt string
	if canImport {
		prompt = "  [o]verwrite, [i]mport, [s]kip, [d]iff, [a]bort: "
	} else {
		prompt = "  [o]verwrite, [s]kip, [d]iff, [a]bort: "
	}
	fmt.Print(prompt)

	for {
		char, err := util.ReadKey()
		if err != nil {
			fmt.Println()
			// No terminal to answer on. A bare "EOF" read like a damaged file;
			// say what is missing and how an unattended run gets past it.
			if errors.Is(err, io.EOF) {
				return "", fmt.Errorf("conflict on %s needs an answer, but there is no terminal to ask on (use --force to overwrite)", change.Entry.TargetPath)
			}
			return "", err
		}

		input := strings.ToLower(string(char))
		fmt.Println(strings.TrimSpace(input))

		switch input {
		case "o":
			return "overwrite", nil
		case "i":
			if canImport {
				return "import", nil
			}
			fmt.Print("\n" + prompt)
		case "s":
			return "skip", nil
		case "a":
			return "abort", nil
		case "d":
			diff, err := Diff(change, a.tmplCtx, a.enc, a.DiffTool)
			switch {
			case err != nil:
				fmt.Printf("Error showing diff: %v\n", err)
			case diff == "":
				fmt.Println("  (no differences)")
			default:
				fmt.Println(diff)
			}
			fmt.Print(prompt)
		default:
			fmt.Print("\n" + prompt)
		}
	}
}

func (a *Applier) importFile(entry *source.Entry) error {
	content, err := readTarget(entry.TargetPath)
	if err != nil {
		return fmt.Errorf("reading target: %w", err)
	}
	targetHash := state.HashBytes(content)

	if entry.Attrs.Encrypted {
		// Writing the target back unencrypted would put plaintext into the repo
		// under an #enc name.
		if a.enc == nil || !a.enc.CanEncrypt() {
			return fmt.Errorf("%s is #enc but no age recipients are configured to re-encrypt it", entry.SourcePath)
		}
		content, err = a.enc.Encrypt(content)
		if err != nil {
			return fmt.Errorf("encrypting: %w", err)
		}
	}

	if err := os.WriteFile(entry.SourcePath, content, entry.Mode.Perm()); err != nil {
		return fmt.Errorf("writing source: %w", err)
	}
	slog.Info("source", "action", "import", "path", entry.SourcePath, "from", entry.TargetPath)

	return saveRecord(entry, state.HashBytes(content), targetHash, a.db)
}

func (a *Applier) printChange(change *Change) {
	fmt.Printf("%s %s\n", change.Status.Marker(), change.Entry.TargetPath)
}
