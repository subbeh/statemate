package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

const jsonAnnotation = "supports-json"

// supportJSON opts a command in to --json; every other command rejects it.
func supportJSON(cmd *cobra.Command) {
	if cmd.Annotations == nil {
		cmd.Annotations = make(map[string]string)
	}
	cmd.Annotations[jsonAnnotation] = "true"
}

func wantsJSON(cmd *cobra.Command) bool {
	on, _ := cmd.Flags().GetBool("json")
	return on
}

func checkJSON(cmd *cobra.Command) error {
	if wantsJSON(cmd) && cmd.Annotations[jsonAnnotation] == "" {
		return fmt.Errorf("--json is not supported by '%s'", strings.TrimPrefix(cmd.CommandPath(), "mate "))
	}
	return nil
}

func printJSON(payload any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(payload)
}

// orEmpty makes a nil slice marshal to [] instead of null.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

type statusJSON struct {
	Changes   []changeJSON          `json:"changes"`
	Orphans   []string              `json:"orphans"`
	Conflicts []conflictJSON        `json:"conflicts"`
	Scripts   []pendingScriptJSON   `json:"scripts"`
	Hooks     []pendingHookJSON     `json:"hooks"`
	Packages  []missingPackagesJSON `json:"packages"`
	Secrets   pendingSecretsJSON    `json:"secrets"`
	Skipped   []string              `json:"skipped"`
	Warnings  []string              `json:"warnings"`
}

type changeJSON struct {
	Target     string `json:"target"`
	Source     string `json:"source"`
	SourceName string `json:"source_name"`
	Status     string `json:"status"`
}

type conflictJSON struct {
	Target  string   `json:"target"`
	Sources []string `json:"sources"`
}

type pendingScriptJSON struct {
	Name        string `json:"name"`
	Frequency   string `json:"frequency"`
	Timing      string `json:"timing"`
	NoConfirm   bool   `json:"noconfirm"`
	Description string `json:"description"`
}

type pendingHookJSON struct {
	Name        string   `json:"name"`
	Files       []string `json:"files"`
	NoConfirm   bool     `json:"noconfirm"`
	Description string   `json:"description"`
}

type missingPackagesJSON struct {
	Manager string   `json:"manager"`
	Missing []string `json:"missing"`
}

type pendingSecretsJSON struct {
	Pending int `json:"pending"`
}

type managedJSON struct {
	Target     string    `json:"target"`
	Source     string    `json:"source"`
	SourceName string    `json:"source_name"`
	Active     bool      `json:"active"`
	Attrs      attrsJSON `json:"attrs"`
}

type attrsJSON struct {
	Profile string `json:"profile"`
	Perm    string `json:"perm"`
	Owner   string `json:"owner"`
	Group   string `json:"group"`
	Enc     bool   `json:"enc"`
	Tmpl    bool   `json:"tmpl"`
	Link    bool   `json:"link"`
	Import  bool   `json:"import"`
}

type managerJSON struct {
	Manager  string        `json:"manager"`
	Error    string        `json:"error"`
	Packages []packageJSON `json:"packages"`
}

type packageJSON struct {
	Name               string   `json:"name"`
	Status             string   `json:"status"`
	Sources            []string `json:"sources"`
	Description        string   `json:"description"`
	DescriptionUnknown bool     `json:"description_unknown"`
}

type scriptJSON struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	SourceName  string   `json:"source_name"`
	Order       int      `json:"order"`
	Frequency   string   `json:"frequency"`
	Timing      string   `json:"timing"`
	Status      string   `json:"status"`
	LastRun     string   `json:"last_run"`
	Profile     string   `json:"profile"`
	Tmpl        bool     `json:"tmpl"`
	NoConfirm   bool     `json:"noconfirm"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

type profileJSON struct {
	Profile    string   `json:"profile"`
	Chain      []string `json:"chain"`
	DetectedBy string   `json:"detected_by"`
	Sources    []string `json:"sources"`
}
