package target

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/subbeh/statemate/internal/util"
)

func chownFile(path, owner, group string) error {
	uid := -1
	gid := -1

	if owner != "" {
		u, err := user.Lookup(owner)
		if err != nil {
			return fmt.Errorf("looking up user %q: %w", owner, err)
		}
		uid, _ = strconv.Atoi(u.Uid)
	}

	if group != "" {
		g, err := user.LookupGroup(group)
		if err != nil {
			return fmt.Errorf("looking up group %q: %w", group, err)
		}
		gid, _ = strconv.Atoi(g.Gid)
	}

	if uid == -1 && gid == -1 {
		return nil
	}

	return os.Chown(path, uid, gid)
}

// orSudo repeats a step through sudo when err says the user was denied it.
func orSudo(err error, args ...string) error {
	if !isPermissionDenied(err) {
		return err
	}
	if sudoErr := sudoRun(args...); sudoErr != nil {
		return fmt.Errorf("%w, and sudo %s failed: %v", err, args[0], sudoErr)
	}
	return nil
}

// sudoRun runs a command through sudo, which may ask for the password.
func sudoRun(args ...string) error {
	cmd := util.Command("sudo", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// sudoOutput runs a command that reads path through sudo, without asking for the
// password. When sudo is refused, the error is os.ErrPermission.
func sudoOutput(path string, args ...string) ([]byte, error) {
	out, err := util.Command("sudo", append([]string{"-n"}, args...)...).Output()
	if err == nil {
		return out, nil
	}
	// Both sudo and the command exit 1, so ask sudo alone which of them failed.
	if util.Command("sudo", "-n", "true").Run() != nil {
		return nil, &os.PathError{Op: "read", Path: path, Err: os.ErrPermission}
	}
	return nil, fmt.Errorf("sudo %s %s: %w", args[0], path, err)
}

func sudoLstat(path string) (os.FileInfo, error) {
	out, err := sudoOutput(path, statCommand(path)...)
	if isPermissionDenied(err) {
		return nil, err
	}
	if err != nil {
		// Root is denied nothing, so stat fails only on a missing path.
		return nil, &os.PathError{Op: "stat", Path: path, Err: os.ErrNotExist}
	}
	return parseStat(path, out)
}

// statCommand prints a file's raw mode in hex, its size and its mtime. GNU stat
// and BSD stat (macOS) spell that format differently.
func statCommand(path string) []string {
	if runtime.GOOS == "linux" {
		return []string{"stat", "-c", "%f %s %Y", path}
	}
	return []string{"stat", "-f", "%Xp %z %m", path}
}

func parseStat(path string, out []byte) (os.FileInfo, error) {
	var modeHex string
	var size int64
	var mtime int64
	if _, err := fmt.Sscanf(string(out), "%s %d %d", &modeHex, &size, &mtime); err != nil {
		return nil, fmt.Errorf("parsing stat output: %w", err)
	}

	raw, err := strconv.ParseUint(modeHex, 16, 32)
	if err != nil {
		return nil, fmt.Errorf("parsing stat mode %q: %w", modeHex, err)
	}
	// The raw Unix mode keeps the file type in bits os.FileMode does not use.
	mode := os.FileMode(raw & 0777)
	switch raw & syscall.S_IFMT {
	case syscall.S_IFDIR:
		mode |= os.ModeDir
	case syscall.S_IFLNK:
		mode |= os.ModeSymlink
	}
	return &sudoFileInfo{
		name: filepath.Base(path),
		size: size,
		mode: mode,
	}, nil
}

type sudoFileInfo struct {
	name string
	size int64
	mode os.FileMode
}

func (s *sudoFileInfo) Name() string      { return s.name }
func (s *sudoFileInfo) Size() int64        { return s.size }
func (s *sudoFileInfo) Mode() os.FileMode  { return s.mode }
func (s *sudoFileInfo) IsDir() bool        { return s.mode.IsDir() }
func (s *sudoFileInfo) Sys() any           { return nil }
func (s *sudoFileInfo) ModTime() (t time.Time) { return }
