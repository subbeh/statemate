package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The new name was used verbatim for source and target, so attributes were
// dropped from the source unless retyped -- and retyped ones leaked into the
// target filename.
func TestRenamedNames(t *testing.T) {
	tests := []struct {
		source, newName      string
		wantSource, wantTarget string
	}{
		// No attributes given: keep the source's own.
		{"init.lua#tmpl", "init.vim", "init.vim#tmpl", "init.vim"},
		{"secret#enc#perm:600", "token", "token#enc#perm:600", "token"},
		{"init.lua", "init.vim", "init.vim", "init.vim"},
		// Attributes given: they replace the source's, and never reach the target.
		{"init.lua#tmpl", "init.vim#perm:600", "init.vim#perm:600", "init.vim"},
		{"secret#enc#tmpl", "token#tmpl#enc", "token#tmpl#enc", "token"},
		// Only the attributes change.
		{"init.lua", "init.lua#tmpl", "init.lua#tmpl", "init.lua"},
		// A leading _ belongs to the source only.
		{"mise.toml", "_mise.toml", "_mise.toml", "mise.toml"},
	}
	for _, tc := range tests {
		gotSource, gotTarget, err := renamedNames(tc.source, tc.newName)
		if err != nil {
			t.Errorf("renamedNames(%q, %q): %v", tc.source, tc.newName, err)
			continue
		}
		if gotSource != tc.wantSource || gotTarget != tc.wantTarget {
			t.Errorf("renamedNames(%q, %q) = %q, %q; want %q, %q",
				tc.source, tc.newName, gotSource, gotTarget, tc.wantSource, tc.wantTarget)
		}
	}
}

// Adding or dropping #enc by renaming would not encrypt or decrypt the
// content, leaving plaintext marked encrypted or ciphertext deployed as-is.
func TestRenamedNamesRejectsEncryptedChange(t *testing.T) {
	for _, tc := range []struct{ source, newName string }{
		{"secret#enc", "token#tmpl"},
		{"config", "config#enc"},
	} {
		if _, _, err := renamedNames(tc.source, tc.newName); err == nil {
			t.Errorf("renamedNames(%q, %q): expected an error", tc.source, tc.newName)
		}
	}
}

func TestRenamedNamesRejectsBadAttribute(t *testing.T) {
	for _, attr := range []string{"#bogus", "#perm:9"} {
		if _, _, err := renamedNames("a.conf", "a.conf"+attr); err == nil || !strings.Contains(err.Error(), attr) {
			t.Errorf("renamedNames with %s: got %v, want an error naming it", attr, err)
		}
	}
}

// runOn runs mate delete --force or mate rename on a source file.
func runOn(t *testing.T, run func(*cobra.Command, []string) error, args ...string) error {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.Flags().String("config", "", "")
	cmd.Flags().String("profile", "", "")
	deleteForce = true
	defer func() { deleteForce = false }()
	return run(cmd, args)
}

func wantFiles(t *testing.T, dir string, want map[string]bool) {
	t.Helper()
	for name, exists := range want {
		if _, err := os.Lstat(filepath.Join(dir, name)); (err == nil) != exists {
			t.Errorf("%s exists = %v, want %v", name, err == nil, exists)
		}
	}
}

// The source goes last, so when sudo is refused for one target the command can
// be run again to finish the job.
func TestDeleteAndRename_EveryTargetThenSource(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: every directory is writable")
	}
	for _, tc := range []struct {
		name string
		run  func(*cobra.Command, []string) error
		args []string
		left string
	}{
		{"delete", runDelete, nil, ""},
		{"rename", runRename, []string{"g"}, "g"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\n")
			writeFile(t, filepath.Join(r.dir, "app", ".mate.yaml"), "targets:\n  shared: [.one, .two]\n", 0644)
			src := filepath.Join(r.dir, "app", "shared", "f")
			writeFile(t, src, "x\n", 0644)
			if err := r.apply(t, nil, ""); err != nil {
				t.Fatal(err)
			}
			bin := t.TempDir()
			writeFile(t, filepath.Join(bin, "sudo"), "#!/bin/sh\nexit 1\n", 0755)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			two := filepath.Join(r.home, ".two")
			if err := os.Chmod(two, 0555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(two, 0755) })

			args := append([]string{src}, tc.args...)
			if err := runOn(t, tc.run, args...); err == nil {
				t.Fatal("want an error for the target that cannot be changed")
			}
			wantFiles(t, r.home, map[string]bool{".one/f": false, ".two/f": true})
			wantFiles(t, filepath.Dir(src), map[string]bool{"f": true})

			if err := os.Chmod(two, 0755); err != nil {
				t.Fatal(err)
			}
			// The same repository under another path is not another source.
			link := filepath.Join(t.TempDir(), "repo")
			if err := os.Symlink(r.dir, link); err != nil {
				t.Fatal(err)
			}
			t.Setenv("STATEMATE_DIR", link)
			if err := runOn(t, tc.run, args...); err != nil {
				t.Fatalf("second run: %v", err)
			}
			wantFiles(t, r.home, map[string]bool{".one/f": false, ".two/f": false})
			wantFiles(t, filepath.Dir(src), map[string]bool{"f": false})
			if tc.left != "" {
				wantFiles(t, r.home, map[string]bool{".one/" + tc.left: true, ".two/" + tc.left: true})
			}
			if out := runStatusOutput(t); strings.Contains(out, ".one/") || strings.Contains(out, ".two/") {
				t.Errorf("nothing should be pending for the targets:\n%s", out)
			}
		})
	}
}

// Another profile's variant of a file shares its target with the one deployed here.
func TestDeleteAndRename_LeaveAnotherSourcesTarget(t *testing.T) {
	for name, run := range map[string]func(*cobra.Command, []string) error{"delete": runDelete, "rename": runRename} {
		t.Run(name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\nprofiles: {here: {}, there: {}}\n")
			t.Setenv("STATEMATE_PROFILE", "here")
			writeFile(t, filepath.Join(r.dir, "app", "set.json#profile:here"), "here\n", 0644)
			there := filepath.Join(r.dir, "app", "set.json#profile:there")
			writeFile(t, there, "there\n", 0644)
			// mate has no record of this one: it is not deployed here.
			mine := filepath.Join(r.dir, "app", "mine.json#profile:there")
			writeFile(t, mine, "there\n", 0644)
			writeFile(t, filepath.Join(r.home, "mine.json"), "by hand\n", 0644)
			if err := r.apply(t, nil, ""); err != nil {
				t.Fatal(err)
			}
			for _, src := range []string{there, mine} {
				args := []string{src}
				if name == "rename" {
					args = append(args, "new-"+strings.SplitN(filepath.Base(src), "#", 2)[0])
				}
				if err := runOn(t, run, args...); err != nil {
					t.Fatal(err)
				}
				wantFiles(t, filepath.Dir(src), map[string]bool{filepath.Base(src): false})
			}
			wantFiles(t, r.home, map[string]bool{"set.json": true, "new-set.json": false, "mine.json": true, "new-mine.json": false})
			if out := runStatusOutput(t); strings.Contains(out, "set.json") {
				t.Errorf("set.json should still be up to date:\n%s", out)
			}
		})
	}
}

func TestRename_Target(t *testing.T) {
	for _, tc := range []struct {
		name, newName string
		prepare       func(t *testing.T, target string)
		want          map[string]bool
		status        string
	}{
		{"edited by hand stays a conflict", "new.conf", func(t *testing.T, target string) {
			writeFile(t, target, "by hand\n", 0644)
		}, map[string]bool{".main.conf": false, "new.conf": true}, "! ~/new.conf"},
		{"missing is deployed again", "new.conf", func(t *testing.T, target string) {
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{".main.conf": false, "new.conf": false}, "~ ~/new.conf"},
		{"named by a targets key keeps that name", "main.conf#perm:600", nil,
			map[string]bool{".main.conf": true, "main.conf": false}, "~ ~/.main.conf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRepo(t, "sources: [app]\n")
			src, target := filepath.Join(r.dir, "app", ".main.conf"), filepath.Join(r.home, ".main.conf")
			if tc.prepare == nil {
				src = filepath.Join(r.dir, "app", "main.conf")
				writeFile(t, filepath.Join(r.dir, "app", ".mate.yaml"), "targets:\n  main.conf: .main.conf\n", 0644)
			}
			writeFile(t, src, "x\n", 0644)
			if err := r.apply(t, nil, ""); err != nil {
				t.Fatal(err)
			}
			if tc.prepare != nil {
				tc.prepare(t, target)
			}
			if err := runOn(t, runRename, src, tc.newName); err != nil {
				t.Fatal(err)
			}
			wantFiles(t, r.home, tc.want)
			if out := runStatusOutput(t); !strings.Contains(out, tc.status) {
				t.Errorf("status should show %q:\n%s", tc.status, out)
			}
		})
	}
}
