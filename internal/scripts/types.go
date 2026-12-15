package scripts

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/subbeh/statemate/internal/source"
)

type Frequency int

const (
	FreqOnce     Frequency = iota // run once ever
	FreqOnchange                  // run when content changes
	FreqAlways                    // run on every apply
	FreqDaily                     // run at most once per day
	FreqWeekly                    // run at most once per week
	FreqMonthly                   // run at most once per month
	FreqManual                    // manual only
	FreqInit                      // run by mate init, never by apply
)

func (f Frequency) String() string {
	switch f {
	case FreqOnce:
		return "once"
	case FreqOnchange:
		return "onchange"
	case FreqAlways:
		return "always"
	case FreqDaily:
		return "daily"
	case FreqWeekly:
		return "weekly"
	case FreqMonthly:
		return "monthly"
	case FreqManual:
		return "manual"
	case FreqInit:
		return "init"
	default:
		return "unknown"
	}
}

type Timing int

const (
	TimingBefore Timing = iota // run before apply
	TimingAfter                // run after apply
)

func (t Timing) String() string {
	switch t {
	case TimingBefore:
		return "before"
	case TimingAfter:
		return "after"
	default:
		return "unknown"
	}
}

type Script struct {
	Path        string
	Name        string
	Frequency   Frequency
	Timing      Timing
	Template    bool
	NoConfirm   bool
	Profile     string
	Order       int
	SourceDir   string
	ContentHash string
	Description string
	// Onchange holds the triggers from a "# Onchange:" comment, or nil to run on
	// any change in the script's source.
	Onchange []string
	// Tags holds the names from a "# Tags:" comment, for 'mate scripts --tags'.
	Tags []string
}

// OnchangeSelf is the "# Onchange:" trigger for a change to the script itself.
const OnchangeSelf = "self"

func (s *Script) IsExecutable() bool {
	info, err := os.Stat(s.Path)
	if err != nil {
		return false
	}
	return info.Mode()&0111 != 0
}

// Script naming format: <order>-<name>.<ext>#<freq>#<timing>[#tmpl][#noconfirm][#profile:<name>]
// Examples:
//   01-setup.sh#once#before
//   02-cleanup.sh#always#after
//   03-render.sh#onchange#before#tmpl
//   04-init.sh#once#before#profile:arch
//   manual-task.sh (no attributes = manual)
var orderPattern = regexp.MustCompile(`^(\d+)-(.+)$`)

// scriptAttrs are the attributes a script name may carry; profile: takes a value.
var scriptAttrs = []string{"once", "onchange", "always", "daily", "weekly", "monthly", "init", "before", "after", "tmpl", "noconfirm"}

// CheckScriptName reports the first attribute in a script name that is not
// recognised. Like a file's, an unknown attribute was dropped silently, so a typo
// in #onchange left the script manual.
func CheckScriptName(filename string) error {
	for _, attr := range strings.Split(filename, "#")[1:] {
		lower := strings.ToLower(attr)
		switch {
		case lower == "", slices.Contains(scriptAttrs, lower), strings.HasPrefix(lower, "profile:"):
		case lower == "template":
			return fmt.Errorf("#template was renamed to #tmpl")
		default:
			return fmt.Errorf("unknown attribute #%s", attr)
		}
	}
	return nil
}

// HasNoConfirm reports whether a script name carries #noconfirm, which runs the
// script during an apply without asking.
func HasNoConfirm(filename string) bool {
	for _, attr := range strings.Split(filename, "#")[1:] {
		if strings.EqualFold(attr, "noconfirm") {
			return true
		}
	}
	return false
}

func ParseScriptName(filename string) (name string, freq Frequency, timing Timing, template bool, profile string, order int) {
	parts := strings.Split(filename, "#")
	nameWithOrder := parts[0]

	// Parse order prefix if present
	if matches := orderPattern.FindStringSubmatch(nameWithOrder); matches != nil {
		order, _ = strconv.Atoi(matches[1])
		name = matches[2]
	} else {
		name = nameWithOrder
	}

	// Default to manual
	freq = FreqManual
	timing = TimingBefore

	// Parse attributes
	for _, attr := range parts[1:] {
		lower := strings.ToLower(attr)
		switch {
		case lower == "once":
			freq = FreqOnce
		case lower == "onchange":
			freq = FreqOnchange
		case lower == "always":
			freq = FreqAlways
		case lower == "daily":
			freq = FreqDaily
		case lower == "weekly":
			freq = FreqWeekly
		case lower == "monthly":
			freq = FreqMonthly
		case lower == "init":
			freq = FreqInit
		case lower == "before":
			timing = TimingBefore
		case lower == "after":
			timing = TimingAfter
		case lower == "tmpl":
			template = true
		case strings.HasPrefix(lower, "profile:"):
			profile = strings.TrimPrefix(attr, "profile:")
		}
	}

	return name, freq, timing, template, profile, order
}

// ChangedSources names the source directories that have pending changes, and the
// target paths of those changes, and is what decides whether an #onchange script
// runs.
//
// Callers build this from the change set they already compute (mate status and
// mate apply both call ComputeChanges), so ShouldRun does not have to rescan the
// tree once per script.
type ChangedSources struct {
	// targets maps the base name of each source directory with pending changes
	// to their target paths.
	targets map[string][]string
}

// NewChangedSources builds a set from source directory paths or names.
func NewChangedSources(sources ...string) ChangedSources {
	var c ChangedSources
	for _, s := range sources {
		c.Add(s, "")
	}
	return c
}

// Add records a pending change in sourceDir; target may be empty when only the
// source is known.
func (c *ChangedSources) Add(sourceDir, target string) {
	if sourceDir == "" {
		return
	}
	if c.targets == nil {
		c.targets = make(map[string][]string)
	}
	name := filepath.Base(sourceDir)
	c.targets[name] = append(c.targets[name], target)
}

// Has reports whether the given source directory has pending changes.
func (c ChangedSources) Has(sourceDir string) bool {
	if sourceDir == "" {
		return false
	}
	_, ok := c.targets[filepath.Base(sourceDir)]
	return ok
}

// Any reports whether any source has pending changes. Repo-root scripts, which
// have no owning source, use this.
func (c ChangedSources) Any() bool {
	return len(c.targets) > 0
}

// Matches reports whether a pending change in sourceDir has a target path that
// matches pattern. A repo-root script passes an empty sourceDir to match the
// changes in every source.
func (c ChangedSources) Matches(sourceDir, pattern string) bool {
	for name, targets := range c.targets {
		if sourceDir != "" && name != filepath.Base(sourceDir) {
			continue
		}
		for _, t := range targets {
			if t != "" && source.MatchTarget(pattern, t) {
				return true
			}
		}
	}
	return false
}

type Scripts []*Script

func (s Scripts) Len() int      { return len(s) }
func (s Scripts) Swap(i, j int) { s[i], s[j] = s[j], s[i] }
func (s Scripts) Less(i, j int) bool {
	if s[i].Order != s[j].Order {
		return s[i].Order < s[j].Order
	}
	return s[i].Name < s[j].Name
}

func (s Scripts) Sort() {
	sort.Sort(s)
}

func (s Scripts) ByTiming(t Timing) Scripts {
	var result Scripts
	for _, script := range s {
		if script.Timing == t {
			result = append(result, script)
		}
	}
	return result
}

func (s Scripts) ByFrequency(f Frequency) Scripts {
	var result Scripts
	for _, script := range s {
		if script.Frequency == f {
			result = append(result, script)
		}
	}
	return result
}

// Automatic keeps the scripts mate apply runs.
func (s Scripts) Automatic() Scripts {
	var result Scripts
	for _, script := range s {
		if script.Frequency != FreqManual && script.Frequency != FreqInit {
			result = append(result, script)
		}
	}
	return result
}

// ByTags keeps the scripts that carry any of tags.
func (s Scripts) ByTags(tags []string) Scripts {
	var result Scripts
	for _, script := range s {
		if slices.ContainsFunc(tags, func(t string) bool { return slices.Contains(script.Tags, t) }) {
			result = append(result, script)
		}
	}
	return result
}

func (s Scripts) ByProfile(profileChain []string) Scripts {
	var result Scripts
	for _, script := range s {
		if script.Profile == "" || matchesProfile(script.Profile, profileChain) {
			result = append(result, script)
		}
	}
	return result
}

func matchesProfile(scriptProfile string, chain []string) bool {
	for _, p := range chain {
		if p == scriptProfile {
			return true
		}
	}
	return false
}
