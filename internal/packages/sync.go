package packages

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/profile"
)

type SyncResult struct {
	Manager  string
	Statuses []PackageStatus
	// Err says why the manager could not tell what is installed. There are no
	// statuses then, so nothing is installed or removed on a guess.
	Err error

	// extrasComputed records whether extras were looked for at all, so Extra()
	// can distinguish "none installed" from "never asked".
	extrasComputed bool
}

type syncOptions struct {
	verbose  bool
	extras   bool
	renderer config.TemplateRenderer
}

type SyncOption func(*syncOptions)

func WithVerbose(v bool) SyncOption {
	return func(o *syncOptions) { o.verbose = v }
}

// WithExtras enables detection of installed packages that no source declares.
//
// It is off by default because it costs a full list of explicitly-installed
// packages from every manager, and `brew leaves` alone takes about a second --
// which used to dominate the runtime of `mate status` and `mate apply`, neither
// of which reports extras.
func WithExtras(v bool) SyncOption {
	return func(o *syncOptions) { o.extras = v }
}

// WithDirConfigRenderer renders each source's .mate.yaml as a template before
// reading its packages, as the scanner does for the rest of that file. Without
// it the file is read raw, so a templated package list is taken literally.
func WithDirConfigRenderer(r config.TemplateRenderer) SyncOption {
	return func(o *syncOptions) { o.renderer = r }
}

func (r *SyncResult) Missing() []string {
	var result []string
	for _, s := range r.Statuses {
		if s.Status == StatusMissing {
			result = append(result, s.Name)
		}
	}
	return result
}

// Extra lists installed packages that no source declares. It is always empty
// unless ComputeSync was called with WithExtras.
func (r *SyncResult) Extra() []string {
	var result []string
	for _, s := range r.Statuses {
		if s.Status == StatusExtra {
			result = append(result, s.Name)
		}
	}
	return result
}

// ExtrasComputed reports whether extras were looked for, so a caller can tell an
// empty Extra() apart from one that was never populated.
func (r *SyncResult) ExtrasComputed() bool {
	return r.extrasComputed
}

// Indirection so tests can supply fake managers instead of shelling out to a
// real brew or pacman.
var (
	getManager       = GetManager
	availableManager = GetAvailableManagersWithHelper
)

func ComputeSync(cfg *config.Config, profileName string, sources []string, opts ...SyncOption) ([]SyncResult, error) {
	var o syncOptions
	for _, opt := range opts {
		opt(&o)
	}

	// Collect packages with source tracking
	// key: "manager:pkgspec", value: list of sources
	type pkgEntry struct {
		manager string
		spec    string
		sources []string
	}
	entries := make(map[string]*pkgEntry) // key: "manager\x00name"

	addPkgs := func(pkgs config.PackageList, source string) {
		add := func(manager, spec string) {
			key := manager + "\x00" + spec
			if e, ok := entries[key]; ok {
				e.sources = appendUnique(e.sources, source)
			} else {
				entries[key] = &pkgEntry{manager: manager, spec: spec, sources: []string{source}}
			}
		}
		for _, p := range pkgs {
			// No managers means the system manager, resolved below as "common".
			if len(p.Managers) == 0 {
				add("common", p.Name)
			}
			for manager, name := range p.Managers {
				add(manager, name)
			}
		}
	}

	// Global packages
	if cfg.Packages != nil {
		addPkgs(cfg.Packages, "config")
	}

	// Profile-specific packages, from every profile in the extends chain -- a
	// profile inherits its parents' packages just as it inherits their sources
	// and variables. Each is labelled with the profile that declared it.
	if profileName != "" {
		for _, name := range profile.InheritanceChain(cfg, profileName) {
			if p := cfg.Profiles[name]; p != nil && p.Packages != nil {
				addPkgs(p.Packages, "profile:"+name)
			}
		}
	}

	// Source directory packages
	for _, source := range sources {
		// A .mate.yaml that fails to render or parse is reported rather than
		// skipped, which would silently drop every package the source declares.
		dirCfg, err := config.LoadDirConfigRaw(source, o.renderer)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", filepath.Base(source), err)
		}
		if dirCfg != nil && dirCfg.Packages != nil {
			addPkgs(dirCfg.Packages, filepath.Base(source))
		}
	}

	// Resolve common packages to the primary available manager
	primaryManager := getPrimaryManager(cfg.AURHelper)
	for key, e := range entries {
		if e.manager != "common" {
			continue
		}
		if primaryManager == "" {
			continue
		}
		name := e.spec
		targetKey := primaryManager + "\x00" + name
		if existing, ok := entries[targetKey]; ok {
			for _, s := range e.sources {
				existing.sources = appendUnique(existing.sources, s)
			}
		} else {
			entries[targetKey] = &pkgEntry{manager: primaryManager, spec: e.spec, sources: e.sources}
		}
		delete(entries, key)
	}

	// Group by manager
	managerPkgs := make(map[string][]*pkgEntry)
	for _, e := range entries {
		managerPkgs[e.manager] = append(managerPkgs[e.manager], e)
	}

	// Ensure all available managers are included
	for _, m := range availableManager(cfg.AURHelper) {
		if _, ok := managerPkgs[m.Name()]; !ok {
			managerPkgs[m.Name()] = nil
		}
	}

	// declared holds the names that are not extras, per package database: what is
	// declared for it, and what those packages are installed as.
	declared := make(map[string]map[string]bool)
	declare := func(manager, name string) {
		db := database(manager)
		if declared[db] == nil {
			declared[db] = make(map[string]bool)
		}
		declared[db][unqualifiedName(name)] = true
	}
	failed := make(map[string]error) // by package database

	var results []SyncResult
	var managers []Manager // of the results
	for _, managerName := range config.PackageManagers {
		pkgs, ok := managerPkgs[managerName]
		if !ok {
			continue
		}
		for _, e := range pkgs {
			declare(managerName, e.spec)
		}
		manager, err := getManager(managerName, cfg.AURHelper)
		if err != nil {
			continue
		}
		if !manager.IsAvailable() {
			continue
		}

		// Query wanted packages (includes deps, accurate check)
		wantedNames := make([]string, 0, len(pkgs))
		for _, e := range pkgs {
			wantedNames = append(wantedNames, e.spec)
		}
		queried, err := manager.QueryInstalled(wantedNames)
		if err != nil {
			failed[database(managerName)] = err
		}
		queriedMap := make(map[string]Package)
		for _, p := range queried {
			queriedMap[p.Name] = p
			if p.InstalledAs != "" {
				declare(managerName, p.InstalledAs)
			}
		}

		result := SyncResult{Manager: managerName, extrasComputed: o.extras}
		for _, e := range pkgs {
			status := PackageStatus{Name: e.spec, Status: StatusMissing, Sources: e.sources}
			if inst, ok := queriedMap[e.spec]; ok {
				status.Status, status.Installed = StatusInstalled, inst.Version
			}
			result.Statuses = append(result.Statuses, status)
		}
		results = append(results, result)
		managers = append(managers, manager)
	}

	// Extras come after every query, since a package is only one when nothing in
	// its database is declared as it.
	for i, manager := range managers {
		result := &results[i]
		db := database(result.Manager)

		// Listing every explicitly-installed package is the expensive part of a
		// sync (about a second for brew), so only do it when the caller wants
		// extras reported.
		var installed []Package
		if o.extras && failed[db] == nil {
			var err error
			if installed, err = manager.ListInstalled(); err != nil {
				failed[db] = err
			}
		}
		if err := failed[db]; err != nil {
			result.Statuses, result.Err = nil, err
			continue
		}

		// Compare on the unqualified name. brew reports a tap formula as
		// hashicorp/tap/terraform here but terraform elsewhere, so matching only
		// the exact string would list a declared package as an extra.
		for _, inst := range installed {
			if !declared[db][unqualifiedName(inst.Name)] {
				result.Statuses = append(result.Statuses, PackageStatus{
					Name:      inst.Name,
					Status:    StatusExtra,
					Installed: inst.Version,
				})
			}
		}

		if o.verbose {
			var names []string
			for i := range result.Statuses {
				names = append(names, result.Statuses[i].Name)
			}
			if descs, err := manager.Describe(names); err == nil {
				for i := range result.Statuses {
					desc, resolved := descs.Lookup(result.Statuses[i].Name)
					result.Statuses[i].Description = desc
					result.Statuses[i].DescriptionUnknown = !resolved
				}
			}
		}

		sort.Slice(result.Statuses, func(i, j int) bool {
			iExtra := result.Statuses[i].Status == StatusExtra
			jExtra := result.Statuses[j].Status == StatusExtra
			if iExtra != jExtra {
				return !iExtra
			}
			return result.Statuses[i].Name < result.Statuses[j].Name
		})
	}

	return results, nil
}

// database names where a manager's packages are recorded. pacman and the AUR share
// one, so a package declared for either is installed whichever supplied it.
func database(manager string) string {
	if manager == "aur" {
		return "pacman"
	}
	return manager
}

// getPrimaryManager returns the first available package manager for common packages
func getPrimaryManager(aurHelper string) string {
	managers := []Manager{
		NewBrewManager(),
		NewPacmanManager(),
		NewAptManager(),
		NewDnfManager(),
	}

	for _, m := range managers {
		if m.IsAvailable() {
			return m.Name()
		}
	}
	return ""
}

func appendUnique(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}
