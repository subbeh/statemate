// Package plan resolves what one run of mate works from (the Env) and what the
// sources say should be on disk for it (the Plan).
package plan

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/encrypt"
	"github.com/subbeh/statemate/internal/hooks"
	"github.com/subbeh/statemate/internal/profile"
	"github.com/subbeh/statemate/internal/secrets"
	"github.com/subbeh/statemate/internal/source"
	"github.com/subbeh/statemate/internal/state"
	"github.com/subbeh/statemate/internal/target"
	"github.com/subbeh/statemate/internal/template"
)

// Env is everything a run resolves before it reads any source.
type Env struct {
	Config  *config.Config
	Profile string
	// Chain is the profile's inheritance chain, empty without a profile.
	Chain []string
	// SourcePaths are the absolute directories of the profile's sources.
	SourcePaths []string
	// Enc is nil without an age or gpg block. It loads the identity when something first
	// has to be decrypted, so a run without #enc files works without the key.
	Enc *encrypt.Encryptor
	// Secrets is nil when the cache location cannot be resolved.
	Secrets *secrets.Manager
	TmplCtx *template.Context
	Scanner *source.Scanner

	// cfgPath is what NewEnv loaded, for Reload.
	cfgPath string
}

// LoadConfig loads and validates the config at cfgPath, detects the profile when
// profileName is empty, and sets the env of both on this process.
func LoadConfig(cfgPath, profileName string, opts ...config.LoadOption) (*config.Config, string, error) {
	cfg, err := config.Load(cfgPath, opts...)
	if err != nil {
		return nil, "", fmt.Errorf("loading config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, "", fmt.Errorf("invalid config: %w", err)
	}
	if profileName == "" {
		profileName = profile.Detect(cfg)
	}
	if err := setEnv(cfg, profileName); err != nil {
		return nil, "", err
	}
	return cfg, profileName, nil
}

// NewEnv builds the Env for what LoadConfig returns.
func NewEnv(cfgPath, profileName string, opts ...config.LoadOption) (*Env, error) {
	cfg, profileName, err := LoadConfig(cfgPath, profileName, opts...)
	if err != nil {
		return nil, err
	}
	e, err := FromConfig(cfg, profileName)
	if err != nil {
		return nil, err
	}
	e.cfgPath = cfgPath
	return e, nil
}

// FromConfig builds the Env for a config the caller has already loaded.
func FromConfig(cfg *config.Config, profileName string) (*Env, error) {
	e := &Env{
		Config:      cfg,
		Profile:     profileName,
		Chain:       profile.InheritanceChain(cfg, profileName),
		SourcePaths: cfg.ResolveSourcePaths(profile.ResolveSources(cfg, profileName)),
		TmplCtx:     &template.Context{},
	}
	var err error
	if e.Enc, err = cfg.Encryptor(); err != nil {
		return nil, fmt.Errorf("invalid encryption config: %w", err)
	}
	if mgr, err := secrets.NewManager(e.Enc, cfg.SecretsCache, cfg.KeePassXC); err == nil {
		e.Secrets = mgr
	}

	if err := e.newTemplateContext(); err != nil {
		return nil, err
	}
	e.Scanner = source.NewScannerWithIgnore(cfg.TargetBase, cfg.SourceDir(), DirConfigRenderer(e.TmplCtx), cfg.Ignore)
	return e, nil
}

// Reload re-reads the config of an Env from NewEnv and rebuilds its template
// context, since #before scripts may write var_files. The identity is kept:
// loading it again could prompt a second time.
func (e *Env) Reload() error {
	cfg, err := config.Load(e.cfgPath, config.KeepIdentity(e.Config))
	if err != nil {
		return fmt.Errorf("reloading config: %w", err)
	}
	e.Config = cfg
	return e.newTemplateContext()
}

func (e *Env) newTemplateContext() error {
	var ctxOpts []template.ContextOption
	if e.Enc.CanDecrypt() {
		ctxOpts = append(ctxOpts, template.WithDecrypt(e.Enc.Decrypt))
	}
	tmplCtx, err := template.NewContext(e.Config, e.Profile, ctxOpts...)
	if err != nil {
		return fmt.Errorf("creating template context: %w", err)
	}
	if e.Secrets != nil {
		tmplCtx.SecretLookup = e.lookupSecret
	}
	// In place, so whatever already holds the context sees a Reload too.
	*e.TmplCtx = *tmplCtx
	return nil
}

func (e *Env) lookupSecret(provider, item, typ, field string) (string, error) {
	v, err := e.Secrets.Get(secrets.CacheKey{Provider: provider, Item: item, Type: typ, Field: field})
	if (errors.Is(err, secrets.ErrNoIdentity) || errors.Is(err, encrypt.ErrNoGPGKey)) && e.Config.Skips("the secrets cache", config.ErrNoIdentity) {
		return "", nil
	}
	return v, err
}

// DirConfigRenderer renders a source's .mate.yaml with tmplCtx. Everything that
// reads that file must use it, or a templated value is taken literally.
func DirConfigRenderer(tmplCtx *template.Context) config.TemplateRenderer {
	return func(data []byte) ([]byte, error) {
		return template.Render(data, tmplCtx)
	}
}

// OpenState opens the state database for cfg's repository, first resolving any
// paths an older version recorded relative to it. Commands that look up script
// runs or source paths must open the database this way, or rows written before
// the source dir became absolute would no longer be found.
func OpenState(cfg *config.Config) (*state.DB, error) {
	db, err := state.Open("")
	if err != nil {
		return nil, err
	}
	if err := db.ResolveRelativePaths(cfg.SourceDir()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("updating state database: %w", err)
	}
	return db, nil
}

// Plan is what the sources say should be on disk for an Env: the profile's
// entries and their conflicts, and on request the changes and orphans.
type Plan struct {
	// Tree holds the entries in the scope.
	Tree *source.Tree
	// WholeSource names the source when the scope is a path to its directory.
	WholeSource string

	// full is Tree before Narrow, and covers tells what Narrow left in, nil for
	// everything.
	full   *source.Tree
	covers func(*source.Entry) bool
	env    *Env
	db     *state.DB
}

// Plan scans the profile's sources. Close releases the state database once
// DB, Changes or Orphans has opened it.
func (e *Env) Plan() (*Plan, error) {
	tree, err := e.Scanner.Scan(e.SourcePaths)
	if err != nil {
		return nil, e.NameMissing(fmt.Errorf("scanning sources: %w", err), func() *secrets.References { return e.References(Scope{}) })
	}
	if e.Profile != "" {
		tree = tree.FilterByProfile(e.Chain)
	}
	return &Plan{Tree: tree, full: tree, env: e}, nil
}

// Rescan reads the sources again, dropping what the plan was narrowed to.
func (p *Plan) Rescan() error {
	fresh, err := p.env.Plan()
	if err != nil {
		return err
	}
	p.Tree, p.full, p.covers = fresh.Tree, fresh.Tree, nil
	return nil
}

// DB opens the state database on first use.
func (p *Plan) DB() (*state.DB, error) {
	if p.db == nil {
		db, err := OpenState(p.env.Config)
		if err != nil {
			return nil, fmt.Errorf("opening state database: %w", err)
		}
		p.db = db
	}
	return p.db, nil
}

func (p *Plan) Close() error {
	if p.db == nil {
		return nil
	}
	return p.db.Close()
}

// Changes compares the entries with their targets and the state database.
// With sudo it asks for sudo first, so targets that need it are compared too.
func (p *Plan) Changes(sudo bool) (*target.ComputeResult, error) {
	return p.compute(target.ComputeOpts{Sudo: sudo})
}

// Pending is Changes for shell completion: an entry that cannot be rendered, such
// as an #enc one without its identity, counts as changed instead of failing.
func (p *Plan) Pending() (*target.ComputeResult, error) {
	return p.compute(target.ComputeOpts{Unrendered: true})
}

func (p *Plan) compute(opts target.ComputeOpts) (*target.ComputeResult, error) {
	db, err := p.DB()
	if err != nil {
		return nil, err
	}
	opts.TmplCtx, opts.Enc = p.env.TmplCtx, p.env.Enc
	res, err := target.ComputeChanges(p.Tree, db, opts)
	if err != nil {
		return nil, p.env.NameMissing(fmt.Errorf("computing changes: %w", err), p.references)
	}
	return res, nil
}

// Orphans are targets in the scope that an earlier apply recorded and no entry
// deploys any more, and that still exist on disk.
func (p *Plan) Orphans() ([]string, error) {
	entries, err := p.orphanEntries()
	if err != nil {
		return nil, err
	}
	var orphans []string
	for _, e := range entries {
		if p.Covers(e) {
			orphans = append(orphans, e.TargetPath)
		}
	}
	return orphans, nil
}

// OrphansAt are the orphans at or under a path argument.
func (p *Plan) OrphansAt(arg string) ([]string, error) {
	entries, err := p.orphanEntries()
	if err != nil {
		return nil, err
	}
	root, err := p.root(arg, entries)
	if err != nil {
		return nil, fmt.Errorf("not an orphan: %s", arg)
	}
	var orphans []string
	for _, e := range entries {
		if isAt(e, root) {
			orphans = append(orphans, e.TargetPath)
		}
	}
	return orphans, nil
}

// orphanEntries are all orphans, as the entries they were recorded for.
func (p *Plan) orphanEntries() ([]*source.Entry, error) {
	db, err := p.DB()
	if err != nil {
		return nil, err
	}
	managed, err := db.ListFiles()
	if err != nil {
		return nil, fmt.Errorf("finding orphans: %w", err)
	}

	current := make(map[string]bool)
	for _, e := range p.full.Files() {
		current[e.TargetPath] = true
	}

	var orphans []*source.Entry
	for _, m := range managed {
		if !current[m.TargetPath] && target.Exists(m.TargetPath) {
			orphans = append(orphans, &source.Entry{
				TargetPath: m.TargetPath,
				SourcePath: m.SourcePath,
				SourceDir:  hooks.OwningSource(m.SourcePath, p.env.SourcePaths),
				Name:       filepath.Base(m.TargetPath),
			})
		}
	}
	return orphans, nil
}
