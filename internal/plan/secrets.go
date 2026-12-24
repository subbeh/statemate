package plan

import (
	"errors"
	"path/filepath"
	"slices"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/hooks"
	"github.com/subbeh/statemate/internal/scripts"
	"github.com/subbeh/statemate/internal/secrets"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/util"
)

// References are the secrets that a run of everything, or of one source, may ask
// for, leaving out what is for another profile. They are those of the files and
// scripts in scope, and of every source's .mate.yaml, since each run reads them
// all. Hooks count only without a scope: which ones a source triggers is known
// once the run is planned.
func (e *Env) References(scope Scope) *secrets.References {
	refs := secrets.NewReferences(e.TmplCtx, e.Enc)
	sources := scope.FilterSourcePaths(e.SourcePaths)

	// Unrendered, since rendering a .mate.yaml can itself need a secret.
	scanner := source.NewScannerWithIgnore(e.Config.TargetBase, e.Config.SourceDir(), nil, e.Config.Ignore)
	for _, dir := range sources {
		tree, err := scanner.Scan([]string{dir})
		if err != nil {
			refs.Skip(util.ShortenPath(dir), err)
			continue
		}
		if e.Profile != "" {
			tree = tree.FilterByProfile(e.Chain)
		}
		addTemplates(refs, tree)
	}

	// Manual scripts are kept: 'mate scripts run' renders them with the cache.
	all, err := scripts.NewDiscoverer(e.Config.SourceDir(), sources).Discover()
	refs.Skip("scripts", err)
	for _, s := range all.ByProfile(e.Chain) {
		if s.Template {
			refs.AddFile(s.Path)
		}
	}

	dirConfigs := make(map[string]*config.DirConfig)
	for _, dir := range e.SourcePaths {
		// One that does not parse fails the scan of every run, which says why.
		dirConfigs[dir], _ = config.LoadDirConfigRaw(dir, func(data []byte) ([]byte, error) {
			return refs.Add("the config of source "+filepath.Base(dir), string(data), nil), nil
		})
	}

	if scope.IsZero() {
		set, err := hooks.Collect(e.Config, e.SourcePaths, func(dir string) *config.DirConfig { return dirConfigs[dir] }, all)
		refs.Skip("hooks", err)
		for _, h := range set {
			if h.IsEnabled() && h.ActiveFor(e.Chain) {
				h.AddReferences(refs, nil, e.Chain)
			}
		}
	}
	return refs
}

func addTemplates(refs *secrets.References, tree *source.Tree) {
	for _, entry := range tree.Files() {
		if entry.Attrs.Template {
			refs.AddFile(entry.SourcePath)
		}
	}
}

// NameMissing completes an error about a secret that is not cached with the others
// in refs that are not. It returns any other error as it is.
func (e *Env) NameMissing(err error, refs func() *secrets.References) error {
	var notCached *secrets.NotCachedError
	if !errors.As(err, &notCached) {
		return err
	}
	keys := slices.Clone(notCached.Keys)
	missing, _ := e.Secrets.Missing(refs().Items)
	for _, item := range missing {
		if !slices.Contains(keys, item.Key) {
			keys = append(keys, item.Key)
		}
	}
	return &secrets.NotCachedError{Keys: keys}
}

// references are the secrets of the files that the plan was narrowed to, or
// everything when it was not.
func (p *Plan) references() *secrets.References {
	if p.covers == nil {
		return p.env.References(Scope{})
	}
	refs := secrets.NewReferences(p.env.TmplCtx, p.env.Enc)
	addTemplates(refs, p.Tree)
	return refs
}
