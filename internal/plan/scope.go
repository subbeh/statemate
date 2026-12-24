package plan

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/subbeh/statemate/internal/profile"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/util"
)

// Scope narrows a command to a single file/path or a single source.
//
// The positional argument is always a path and --source is the only
// way to select a source, because the two mean different amounts of work: a file
// scope touches files only, while a source scope also runs that source's scripts
// and packages. Inferring which was meant from a bare word would silently do the
// wrong thing.
type Scope struct {
	// Path is the positional file/path filter, empty when not given.
	Path string
	// Source is the --source value, empty when not given.
	Source string
}

// IsZero reports whether no narrowing was requested.
func (s Scope) IsZero() bool { return s.Path == "" && s.Source == "" }

// FilterSourcePaths narrows a list of absolute source directories to the scope.
//
// Secret discovery and script discovery walk these paths directly rather than
// going through the tree, so they must be filtered too -- otherwise a scoped run
// discovers templates from other sources and tries to fetch their secrets.
//
// A file scope returns nothing: such a run deploys files and performs no
// discovery at all.
func (s Scope) FilterSourcePaths(paths []string) []string {
	switch {
	case s.Path != "":
		return nil
	case s.Source != "":
		for _, p := range paths {
			if filepath.Base(p) == s.Source {
				return []string{p}
			}
		}
		return nil
	default:
		return paths
	}
}

// Narrow limits the plan to the scope, and fails when nothing is in it. An orphan
// counts only with orphans set, for a run that does something about them.
func (p *Plan) Narrow(s Scope, orphans bool) error {
	p.Tree, p.covers, p.WholeSource = p.full, nil, ""
	if s.IsZero() {
		return nil
	}
	entries := p.full.Entries
	if orphans {
		found, err := p.orphanEntries()
		if err != nil {
			return err
		}
		entries = slices.Concat(entries, found)
	}

	if s.Source != "" {
		p.covers = func(e *source.Entry) bool { return filepath.Base(e.SourceDir) == s.Source }
		if !slices.ContainsFunc(entries, p.covers) {
			return fmt.Errorf("source %q has no files (configured sources: %s)",
				s.Source, strings.Join(profile.ResolveSources(p.env.Config, p.env.Profile), ", "))
		}
	} else {
		root, err := p.root(s.Path, entries)
		if err != nil {
			return err
		}
		p.WholeSource = p.sourceAt(root)
		p.covers = func(e *source.Entry) bool { return isAt(e, root) }
	}

	p.Tree = &source.Tree{Conflicts: p.full.Conflicts}
	for _, e := range p.full.Entries {
		if p.covers(e) {
			p.Tree.Entries = append(p.Tree.Entries, e)
		}
	}
	return nil
}

// Covers reports whether an entry is in the scope the plan was narrowed to.
func (p *Plan) Covers(e *source.Entry) bool { return p.covers == nil || p.covers(e) }

// sourceAt is the name of the source whose own directory root is, or "".
func (p *Plan) sourceAt(root string) string {
	for _, dir := range p.env.SourcePaths {
		if canonical(dir) == root {
			return filepath.Base(dir)
		}
	}
	return ""
}

// root is the path arg names: the first it can mean that has entries at or under
// it. Like for Resolve, arg is a path and never a name to search for.
func (p *Plan) root(arg string, entries []*source.Entry) (string, error) {
	if arg == "" { // as from an unset variable; it would mean the current directory
		return "", errors.New("the path is empty")
	}
	candidates, err := candidatePaths(arg, p.env.Config.SourceDir())
	if err != nil {
		return "", err
	}
	for _, c := range candidates {
		roots := []string{canonical(c)}
		// A directory can itself be a link, but a deployed #link is the link.
		if real, err := filepath.EvalSymlinks(c); err == nil {
			roots = append(roots, real)
		}
		for _, root := range roots {
			if !slices.ContainsFunc(entries, func(e *source.Entry) bool { return isAt(e, root) }) {
				continue
			}
			// Selecting a source is what --source is for, and it does more work
			// (scripts, packages). "mate apply nvim" would quietly skip that.
			if name := p.sourceAt(root); name != "" && name == strings.TrimRight(arg, "/") {
				return "", fmt.Errorf("no files match %q; did you mean --source %s?", arg, name)
			}
			return root, nil
		}
	}
	return "", p.noMatch(arg)
}

// isAt reports whether an entry deploys to or comes from root or a path under it.
func isAt(e *source.Entry, root string) bool {
	paths := []string{e.TargetPath, e.SourcePath}
	if !e.Generated {
		paths = append(paths, filepath.Join(filepath.Dir(e.SourcePath), e.Name))
	}
	return slices.ContainsFunc(paths, func(path string) bool {
		path = canonical(path)
		return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, "/")+"/")
	})
}

// noMatch names the targets that arg would have found as a name, to copy from.
func (p *Plan) noMatch(arg string) error {
	name := "/" + strings.Trim(arg, "/") + "/"
	var found []string
	for _, e := range p.full.Files() {
		if i := strings.Index(e.TargetPath+"/", name); i >= 0 {
			if path := util.ShortenPath(e.TargetPath[:i+len(name)-1]); !slices.Contains(found, path) {
				found = append(found, path)
			}
		}
	}
	if len(found) == 0 {
		return fmt.Errorf("no files match %q", arg)
	}
	more := ""
	if n := len(found) - maxNamesakes; n > 0 {
		found, more = found[:maxNamesakes], fmt.Sprintf("\n  and %d more", n)
	}
	return fmt.Errorf("no files match %q here; did you mean one of these?\n  %s%s", arg, strings.Join(found, "\n  "), more)
}

const maxNamesakes = 10
