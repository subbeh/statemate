package plan

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The scope decides which files a run writes or removes, so a path has to mean
// what it means to any other command, and a name is never searched for.
func TestNarrow(t *testing.T) {
	home := newRepo(t, map[string]string{
		"mate.yaml":                     "sources: [app, nvim]\n",
		"app/.config/app/app.conf#tmpl": "x\n",
		"app/.config/app/old.conf":      "x\n",
		"app/.config/app/sub/deep.conf": "x\n",
		"nvim/.config/nvim/init.lua":    "x\n",
		"nvim/app.conf":                 "x\n",
	})
	repo := os.Getenv("STATEMATE_DIR")
	apply(t, newPlan(t))
	if err := os.Remove(filepath.Join(repo, "app/.config/app/old.conf")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(home, ".config"), link); err != nil {
		t.Fatal(err)
	}

	app := []string{".config/app/app.conf", ".config/app/sub/deep.conf", "orphan .config/app/old.conf"}
	nvim := []string{".config/nvim/init.lua", "app.conf"}
	for _, tc := range []struct {
		arg, source, cwd string
		want             []string
		wantErr          []string
	}{
		{arg: "~/.config/app", cwd: repo, want: app},
		{arg: ".config/app/", cwd: home, want: app},
		{arg: filepath.Join(link, "app"), cwd: repo, want: app},
		{arg: link, cwd: repo, want: append(slices.Clone(app[:2]), ".config/nvim/init.lua", app[2])},
		{arg: "app.conf", cwd: filepath.Join(home, ".config/app"), want: app[:1]},
		{arg: "../app/app.conf", cwd: filepath.Join(home, ".config/app"), want: app[:1]},
		{arg: "~/.config/app/old.conf", cwd: repo, want: app[2:]},
		// A source file, with and without its attributes.
		{arg: "./app.conf", cwd: filepath.Join(repo, "app/.config/app"), want: app[:1]},
		{arg: "app/.config/app/app.conf#tmpl", cwd: repo, want: app[:1]},
		// Not in the current directory, so tried against the source directory.
		{arg: "nvim/.config", cwd: home, want: nvim[:1]},
		{arg: filepath.Join(repo, "nvim"), cwd: home, want: nvim},
		{arg: "./nvim", cwd: repo, want: nvim},
		{arg: ".", cwd: filepath.Join(repo, "nvim"), want: nvim},
		// A bare source name is what --source is for, unless it is something here.
		{arg: "nvim", cwd: repo, wantErr: []string{"--source nvim"}},
		{arg: "nvim", cwd: home, wantErr: []string{"--source nvim"}},
		{arg: "nvim", cwd: filepath.Join(home, ".config"), want: nvim[:1]},
		{arg: "app.conf", cwd: repo, wantErr: []string{"no files match", "~/.config/app/app.conf", "~/app.conf"}},
		{arg: "app/sub", cwd: repo, wantErr: []string{"no files match", "~/.config/app/sub"}},
		{arg: "~/.bashrc", cwd: repo, wantErr: []string{"no files match"}},
		{arg: "~/.config/ap", cwd: repo, wantErr: []string{"no files match"}},
		{source: "app", cwd: repo, want: app},
		{source: "nope", cwd: repo, wantErr: []string{"has no files"}},
	} {
		t.Chdir(tc.cwd)
		p := newPlan(t)
		err := p.Narrow(Scope{Path: tc.arg, Source: tc.source}, true)
		if len(tc.wantErr) > 0 {
			for _, want := range tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%q in %s: error = %v, want %q", tc.arg+tc.source, tc.cwd, err, want)
				}
			}
			continue
		}
		if err != nil {
			t.Errorf("%q in %s: %v", tc.arg+tc.source, tc.cwd, err)
			continue
		}
		var got []string
		for _, e := range p.Tree.Files() {
			got = append(got, strings.TrimPrefix(e.TargetPath, home+"/"))
		}
		slices.Sort(got)
		orphans, err := p.Orphans()
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range orphans {
			got = append(got, "orphan "+strings.TrimPrefix(o, home+"/"))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q in %s = %v, want %v", tc.arg+tc.source, tc.cwd, got, tc.want)
		}
	}

	// Without orphans in the run, a path that only holds one matches nothing.
	if err := newPlan(t).Narrow(Scope{Path: "~/.config/app/old.conf"}, false); err == nil {
		t.Error("an orphan should not match when the run leaves orphans alone")
	}
}

// Secret and script discovery walk the source paths directly rather than going
// through the tree, so those paths must be scoped too. Leaving them unfiltered
// made `mate apply -s env` try to fetch secrets for another source's templates.
func TestScope_FilterSourcePaths(t *testing.T) {
	paths := []string{"/repo/env", "/repo/restic", "/repo/nvim"}

	t.Run("no scope keeps everything", func(t *testing.T) {
		if got := (Scope{}).FilterSourcePaths(paths); len(got) != 3 {
			t.Errorf("expected all 3 paths, got %v", got)
		}
	})

	t.Run("source scope keeps only that source", func(t *testing.T) {
		got := (Scope{Source: "env"}).FilterSourcePaths(paths)
		if len(got) != 1 || got[0] != "/repo/env" {
			t.Errorf("expected only /repo/env, got %v", got)
		}
	})

	t.Run("file scope keeps none", func(t *testing.T) {
		if got := (Scope{Path: "some/file"}).FilterSourcePaths(paths); len(got) != 0 {
			t.Errorf("a file-scoped run performs no discovery, got %v", got)
		}
	})

	t.Run("unknown source keeps none", func(t *testing.T) {
		if got := (Scope{Source: "nope"}).FilterSourcePaths(paths); len(got) != 0 {
			t.Errorf("expected no paths for an unknown source, got %v", got)
		}
	})
}
