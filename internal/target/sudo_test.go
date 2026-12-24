package target

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/util"
)

// sudoLstat runs statCommand through sudo. Running it without sudo checks the
// format against this platform's real stat, which differs between GNU and BSD.
func TestStatCommandMatchesLstat(t *testing.T) {
	dir := t.TempDir()
	file, sub, link := filepath.Join(dir, "f"), filepath.Join(dir, "d"), filepath.Join(dir, "l")
	if err := os.WriteFile(file, []byte("hi\n"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sub, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{file, sub, link} {
		args := statCommand(p)
		out, err := util.Command(args[0], args[1:]...).Output()
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		got, err := parseStat(p, out)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got.Mode().Perm() != want.Mode().Perm() || got.Mode().Type() != want.Mode().Type() || got.Size() != want.Size() {
			t.Errorf("%s: got mode %v size %d, want mode %v size %d", filepath.Base(p), got.Mode(), got.Size(), want.Mode(), want.Size())
		}
	}
}

// fakeSudo puts a sudo on PATH that runs script, with the command in "$@".
func fakeSudo(t *testing.T, script string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("running as root: nothing needs sudo")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "sudo"), []byte("#!/bin/sh\n"+script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A target in a directory only root can enter is compared through sudo. Without
// sudo nothing is known about it, so apply must not write it.
func TestTargetInUnreadableDirectory(t *testing.T) {
	const refused = "exit 1\n"
	const granted = `[ "$1" = -n ] && shift
chmod 700 "$LOCKED"; "$@"; rc=$?; chmod 000 "$LOCKED"; exit $rc
`
	for _, tc := range []struct {
		name, sudo, content string
		want                ChangeStatus
	}{
		{"sudo refused", refused, "by hand\n", StatusSkipped},
		{"edited", granted, "by hand\n", StatusConflict},
		{"missing", granted, "", StatusNew},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeSudo(t, tc.sudo)
			dir := t.TempDir()
			src, locked := filepath.Join(dir, "src"), filepath.Join(dir, "locked")
			dst := filepath.Join(locked, "f")
			t.Setenv("LOCKED", locked)
			if err := os.Mkdir(locked, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(src, []byte("source\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if tc.content != "" {
				if err := os.WriteFile(dst, []byte(tc.content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(locked, 0000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(locked, 0700) })
			db, err := state.Open(filepath.Join(dir, "state.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()

			entry := &source.Entry{SourcePath: src, TargetPath: dst, Mode: 0644}
			change, err := computeChange(entry, db, &ComputeOpts{})
			if err != nil {
				t.Fatal(err)
			}
			if change.Status != tc.want {
				t.Errorf("status = %v, want %v", change.Status, tc.want)
			}
			if tc.want != StatusSkipped {
				return
			}

			res, err := NewApplier(db, nil, nil, false, false, false).Apply(&source.Tree{Entries: []*source.Entry{entry}})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(res.Unreadable, []string{dst}) || res.Applied != 0 {
				t.Errorf("unreadable %v, applied %d; want [%s] and 0", res.Unreadable, res.Applied, dst)
			}
		})
	}
}

// Writing into /root must not open it up to everyone.
func TestSudoWriteKeepsDirectoryMode(t *testing.T) {
	// The real sudo can write to the directory whatever its mode.
	fakeSudo(t, `case "$1" in
chown) exit 0 ;;
cp) d=$(dirname "$3"); chmod u+w "$d"; cp "$2" "$3"; rc=$?; chmod u-w "$d"; exit $rc ;;
esac
exec "$@"
`)
	dir := t.TempDir()
	src, private := filepath.Join(dir, "src"), filepath.Join(dir, "private")
	if err := os.WriteFile(src, []byte("source\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(private, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(private, 0700) })
	db, err := state.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	file := &source.Entry{SourcePath: src, TargetPath: filepath.Join(private, "f"), Mode: 0644}
	// An owner that does not match is set, which must not touch the mode either.
	owned := &source.Entry{SourcePath: dir, TargetPath: private, IsDir: true, Attrs: source.Attrs{Owner: "root"}}
	for name, entries := range map[string][]*source.Entry{"file": {file}, "directory": {owned}} {
		if _, err := NewApplier(db, nil, nil, false, false, false).Apply(&source.Tree{Entries: entries}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		info, err := os.Stat(private)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0500 {
			t.Errorf("%s: directory mode = %o, want 500", name, got)
		}
		_ = os.Chmod(private, 0500)
	}
}

// One file only root can read must not stop the whole run, and --force writes it
// even when sudo asks for the password every time.
func TestUnreadableFileIsSkippedUnlessForced(t *testing.T) {
	fakeSudo(t, `[ "$1" = -n ] && exit 1
chmod 600 "$LOCKED"; "$@"; rc=$?; chmod 000 "$LOCKED"; exit $rc
`)
	dir := t.TempDir()
	db, err := state.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	t.Setenv("LOCKED", dst)
	if err := os.WriteFile(src, []byte("source\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("by hand\n"), 0000); err != nil {
		t.Fatal(err)
	}

	tree := &source.Tree{Entries: []*source.Entry{{SourcePath: src, TargetPath: dst, Mode: 0644}}}
	res, err := ComputeChanges(tree, db)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Skipped, []string{dst}) || len(res.Changes) != 0 {
		t.Errorf("skipped %v, changes %v; want only %s skipped", res.Skipped, res.Changes, dst)
	}

	if _, err := NewApplier(db, nil, nil, false, true, false).Apply(tree); err != nil {
		t.Fatalf("forced apply: %v", err)
	}
	_ = os.Chmod(dst, 0644)
	if got, _ := os.ReadFile(dst); string(got) != "source\n" {
		t.Errorf("forced apply left %q", got)
	}
	if res, err := ComputeChanges(tree, db); err != nil || len(res.Changes)+len(res.Skipped) != 0 {
		t.Errorf("after forced apply: %+v, %v; want nothing pending", res, err)
	}
}

// sudo is used for exactly the steps the user is denied: a chown to root in a
// directory they can write to, and a link in one they cannot.
func TestSudoOnlyWhenDenied(t *testing.T) {
	fakeSudo(t, `echo "$1" >> "$CALLS"
[ "$1" = chown ] && exit 0
chmod 700 "$LOCKED"; "$@"; rc=$?; chmod 500 "$LOCKED"; exit $rc
`)
	dir := t.TempDir()
	calls, locked := filepath.Join(dir, "calls"), filepath.Join(dir, "locked")
	t.Setenv("CALLS", calls)
	t.Setenv("LOCKED", locked)
	if err := os.Mkdir(locked, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0700) })
	file, link := filepath.Join(dir, "file"), filepath.Join(dir, "link")
	if err := os.WriteFile(file, []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nowhere", link); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		entry *source.Entry
		want  string
	}{
		{"plain file", &source.Entry{SourcePath: file, TargetPath: filepath.Join(dir, "plain"), Mode: 0644}, ""},
		{"owner", &source.Entry{SourcePath: file, TargetPath: filepath.Join(dir, "owned"), Mode: 0644, Attrs: source.Attrs{Owner: "root"}}, "chown\n"},
		{"link", &source.Entry{SourcePath: link, TargetPath: filepath.Join(locked, "link"), Attrs: source.Attrs{Symlink: true}}, "ln\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(calls)
			db, err := state.Open(filepath.Join(t.TempDir(), "state.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			tree := &source.Tree{Entries: []*source.Entry{tc.entry}}
			if _, err := NewApplier(db, nil, nil, false, false, false).Apply(tree); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(calls); string(got) != tc.want {
				t.Errorf("sudo ran %q, want %q", got, tc.want)
			}
			change, err := computeChange(tc.entry, db, &ComputeOpts{})
			if err != nil || change.Status != StatusUnchanged {
				t.Errorf("after apply: %v, %v; want unchanged", change, err)
			}
		})
	}
}

// Moving a target in a directory only root can enter asks for sudo before it
// looks at what is there, so it never replaces another file.
func TestMoveInUnreadableDirectory(t *testing.T) {
	fakeSudo(t, `if [ "$1" = -n ]; then [ -e "$PASSWORD" ] || exit 1; shift; else touch "$PASSWORD"; fi
chmod 700 "$LOCKED"; "$@"; rc=$?; chmod 000 "$LOCKED"; exit $rc
`)
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	from, to := filepath.Join(locked, "from"), filepath.Join(locked, "to")
	t.Setenv("LOCKED", locked)
	t.Setenv("PASSWORD", filepath.Join(dir, "password"))
	if err := os.Mkdir(locked, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{from, to} {
		if err := os.WriteFile(f, []byte(f), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(locked, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0700) })
	db, err := state.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	if err := Move(from, to, "src", db); !errors.Is(err, os.ErrExist) {
		t.Errorf("moving onto a file: got %v, want os.ErrExist", err)
	}
	if err := Remove(to, db); err != nil {
		t.Fatal(err)
	}
	if err := Move(from, to, "src", db); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(locked, 0700)
	if got, _ := os.ReadFile(to); string(got) != from {
		t.Errorf("to holds %q, want what from held", got)
	}
}
