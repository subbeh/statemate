package target

import (
	"crypto/sha256"
	"encoding/hex"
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

func needsSudo(path string) bool {
	dir := path
	for dir != "/" {
		// Use Lstat to not follow symlinks - we care about the path itself
		info, err := os.Lstat(dir)
		if err == nil {
			// If it's a symlink, check the parent directory
			if info.Mode()&os.ModeSymlink != 0 {
				dir = filepath.Dir(dir)
				continue
			}
			return !isWritableByCurrentUser(info)
		}
		dir = filepath.Dir(dir)
		if dir == "" {
			dir = "/"
		}
	}
	return true
}

func isWritableByCurrentUser(info os.FileInfo) bool {
	mode := info.Mode().Perm()

	// Check world-writable
	if mode&0002 != 0 {
		return true
	}

	// Get current user
	currentUser, err := user.Current()
	if err != nil {
		return false
	}

	// Check if we're root
	if currentUser.Uid == "0" {
		return true
	}

	// Get file's uid/gid (Unix-specific)
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}

	// Check owner
	if fmt.Sprintf("%d", stat.Uid) == currentUser.Uid {
		return mode&0200 != 0
	}

	// Check group
	if fmt.Sprintf("%d", stat.Gid) == currentUser.Gid {
		return mode&0020 != 0
	}

	// Check supplementary groups
	gids, err := currentUser.GroupIds()
	if err == nil {
		fileGid := fmt.Sprintf("%d", stat.Gid)
		for _, gid := range gids {
			if gid == fileGid {
				return mode&0020 != 0
			}
		}
	}

	return false
}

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

func sudoChown(path, owner, group string) error {
	args := []string{"chown"}
	if group != "" {
		args = append(args, owner+":"+group)
	} else {
		args = append(args, owner)
	}
	args = append(args, path)

	cmd := util.Command("sudo", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func sudoWriteFile(path string, content []byte, mode os.FileMode) error {
	tmpFile, err := os.CreateTemp("", "statemate-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if _, err := tmpFile.Write(content); err != nil {
		_ = tmpFile.Close()
		return err
	}
	_ = tmpFile.Close()

	cmd := util.Command("sudo", "cp", tmpPath, path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}

	cmd = util.Command("sudo", "chmod", fmt.Sprintf("%o", mode), path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// sudoMkdir creates path unless it exists. A perm applies to an existing
// directory too; 0 leaves its mode alone.
func sudoMkdir(path string, perm os.FileMode) error {
	cmd := util.Command("sudo", "mkdir", "-p", path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil || perm == 0 {
		return err
	}

	cmd = util.Command("sudo", "chmod", fmt.Sprintf("%o", perm), path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func SudoRemove(path string) error {
	cmd := util.Command("sudo", "rm", path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func SudoPrompt() bool {
	cmd := util.Command("sudo", "true")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run() == nil
}

func sudoLstat(path string) (os.FileInfo, error) {
	out, err := util.Command("sudo", append([]string{"-n"}, statCommand(path)...)...).Output()
	if err != nil {
		// Both sudo and stat exit 1, so ask sudo alone which of them failed.
		if util.Command("sudo", "-n", "true").Run() == nil {
			return nil, &os.PathError{Op: "stat", Path: path, Err: os.ErrNotExist}
		}
		return nil, err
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

func sudoHashFile(path string) (string, error) {
	out, err := sudoReadFile(path)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(out)
	return hex.EncodeToString(h[:]), nil
}

func sudoReadFile(path string) ([]byte, error) {
	return util.Command("sudo", "-n", "cat", path).Output()
}
