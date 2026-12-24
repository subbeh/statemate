package target

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/state"
)

// Only this file reads or changes a target: as the user, then through sudo if denied.
// Reads never ask for a password; os.ErrPermission means sudo was refused too.

// Exists reports whether there is anything at a target, a dangling link included.
func Exists(path string) bool {
	_, err := lstatTarget(path)
	return err == nil
}

// Remove deletes a target, if it is there, and its record.
func Remove(path string, db *state.DB) error {
	if err := removeTarget(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return db.DeleteFile(path)
}

// Move renames a target, if it is there, and points its record at newSource. The
// rest of the record stays, so a target changed by hand still differs from it.
func Move(from, to, newSource string, db *state.DB) error {
	if from != to {
		if err := moveTarget(from, to); err != nil {
			return err
		}
	}
	rec, err := db.GetFile(from)
	if err != nil || rec == nil {
		return err
	}
	rec.SourcePath, rec.TargetPath = newSource, to
	if err := db.SaveFile(rec); err != nil || from == to {
		return err
	}
	return db.DeleteFile(from)
}

func lstatTarget(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if isPermissionDenied(err) {
		return sudoLstat(path)
	}
	return info, err
}

// lstatAsking is lstatTarget for a step that may ask for the password anyway.
func lstatAsking(path string) (os.FileInfo, error) {
	info, err := lstatTarget(path)
	if isPermissionDenied(err) && sudoRun("true") == nil {
		return lstatTarget(path)
	}
	return info, err
}

// statDir follows a link, since one may stand in for the directory.
func statDir(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if isPermissionDenied(err) {
		return sudoLstat(path)
	}
	return info, err
}

func readTarget(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if isPermissionDenied(err) {
		return sudoOutput(path, "cat", path)
	}
	return content, err
}

func hashTarget(path string) (string, error) {
	hash, err := state.HashFile(path)
	if !isPermissionDenied(err) {
		return hash, err
	}
	content, err := sudoOutput(path, "cat", path)
	if err != nil {
		return "", err
	}
	return state.HashBytes(content), nil
}

func readlinkTarget(path string) (string, error) {
	dest, err := os.Readlink(path)
	if isPermissionDenied(err) {
		out, err := sudoOutput(path, "readlink", path)
		return strings.TrimSuffix(string(out), "\n"), err
	}
	return dest, err
}

// writeFile puts content at the entry's target, with its mode and ownership.
func writeFile(entry *source.Entry, content []byte, sourceHash string, db *state.DB) error {
	path := entry.TargetPath
	if err := makeParent(path); err != nil {
		return err
	}
	// Writing to a link would change the file it points at.
	if info, err := lstatTarget(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if err := removeTarget(path); err != nil {
			return fmt.Errorf("removing symlink: %w", err)
		}
	}

	mode := desiredMode(entry)
	err := os.WriteFile(path, content, mode)
	if isPermissionDenied(err) {
		tmp, tmpErr := writeTemp(content, filepath.Base(path))
		if tmpErr != nil {
			return tmpErr
		}
		defer func() { _ = os.Remove(tmp) }()
		err = orSudo(err, "cp", tmp, path)
	}
	if err != nil {
		return err
	}
	if err := setAttrs(path, mode, entry.Attrs); err != nil {
		return err
	}
	return saveRecord(entry, sourceHash, state.HashBytes(content), db)
}

// writeLink puts a copy of the entry's link at its target.
func writeLink(entry *source.Entry, sourceHash string, db *state.DB) error {
	path := entry.TargetPath
	dest, err := os.Readlink(entry.SourcePath)
	if err != nil {
		return err
	}
	if err := makeParent(path); err != nil {
		return err
	}
	if _, err := lstatTarget(path); err == nil {
		if err := removeTarget(path); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		// ln would put the link inside a directory it finds here.
		return err
	}
	if err := orSudo(os.Symlink(dest, path), "ln", "-s", "--", dest, path); err != nil {
		return err
	}
	return saveRecord(entry, sourceHash, sourceHash, db)
}

// makeDir creates a directory unless it exists, and sets the attributes it has.
func makeDir(dir *source.Entry) error {
	perm := os.FileMode(dir.Attrs.Perm)
	mode := perm
	if mode == 0 {
		mode = 0755
	}
	if err := orSudo(os.MkdirAll(dir.TargetPath, mode), "mkdir", "-p", dir.TargetPath); err != nil {
		return err
	}
	return setAttrs(dir.TargetPath, perm, dir.Attrs)
}

func makeParent(path string) error {
	dir := filepath.Dir(path)
	return orSudo(os.MkdirAll(dir, 0755), "mkdir", "-p", dir)
}

func removeTarget(path string) error {
	return orSudo(os.Remove(path), "rm", "-f", path)
}

func moveTarget(from, to string) error {
	if _, err := lstatAsking(from); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	// Renaming replaces what is there without asking.
	if _, err := lstatAsking(to); err == nil {
		return &os.PathError{Op: "rename", Path: to, Err: os.ErrExist}
	} else if !os.IsNotExist(err) {
		return err
	}
	return orSudo(os.Rename(from, to), "mv", from, to)
}

// setAttrs sets the mode, unless it is 0, and the owner and group attributes.
func setAttrs(path string, mode os.FileMode, attrs source.Attrs) error {
	if mode != 0 {
		if err := orSudo(os.Chmod(path, mode), "chmod", fmt.Sprintf("%o", mode), path); err != nil {
			return fmt.Errorf("setting permissions: %w", err)
		}
	}
	if attrs.Owner == "" && attrs.Group == "" {
		return nil
	}
	owner := attrs.Owner
	if attrs.Group != "" {
		owner += ":" + attrs.Group
	}
	if err := orSudo(chownFile(path, attrs.Owner, attrs.Group), "chown", owner, path); err != nil {
		return fmt.Errorf("setting ownership: %w", err)
	}
	return nil
}

// saveRecord remembers what is at the entry's target now.
func saveRecord(entry *source.Entry, sourceHash, targetHash string, db *state.DB) error {
	mode := desiredMode(entry)
	if entry.Attrs.Symlink {
		mode = 0777
	}
	return db.SaveFile(&state.FileEntry{
		SourcePath:  entry.SourcePath,
		TargetPath:  entry.TargetPath,
		SourceHash:  sourceHash,
		AppliedHash: targetHash,
		Mode:        mode,
	})
}
