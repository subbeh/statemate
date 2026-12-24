package scripts

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/subbeh/statemate/internal/util"
	"golang.org/x/term"
)

// Gate decides whether the scripts, hooks and package installs of one command run.
// They all go through the same one, so an [a]ll answer covers whatever comes after
// it.
type Gate struct {
	// DryRun prints what would run instead of asking.
	DryRun bool
	// Force runs everything without asking.
	Force bool
	// Unasked lists what was skipped because there was no terminal to ask on.
	Unasked []string
}

// Step is a script, hook or package install that is due.
type Step struct {
	// Verb is what to do with it: "run" unless given.
	Verb  string
	Title string
	// Details are printed under the question, Preview in a dry run.
	Details, Preview []string
	// NoConfirm runs the step without asking.
	NoConfirm bool
	// Skippable offers [s]kip, for a step that is not due again once it is done.
	Skippable bool
}

// Answer is what to do with a step.
type Answer int

const (
	Run       Answer = iota
	Previewed        // a dry run, which printed it
	NotNow           // leave it due
	MarkDone         // settle it without running it
)

var errAborted = errors.New("aborted by user")

// IsInteractive reports whether there is a terminal to ask on. It is a variable
// so tests can stand in for one.
var IsInteractive = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// Ask decides about one step. It returns an error when the user quits.
func (g *Gate) Ask(step Step) (Answer, error) {
	verb := cmp.Or(step.Verb, "run")
	switch {
	case g.DryRun:
		fmt.Printf("  would %s: %s\n", verb, step.Title)
		for _, d := range step.Preview {
			fmt.Printf("      %s\n", d)
		}
		return Previewed, nil
	case g.Force, step.NoConfirm:
		return Run, nil
	case !IsInteractive():
		// Skip rather than run unreviewed code unattended.
		g.Unasked = append(g.Unasked, step.Title)
		return NotNow, nil
	}

	fmt.Printf("\n%s %s?\n", strings.ToUpper(verb[:1])+verb[1:], step.Title)
	for _, d := range step.Details {
		fmt.Printf("  %s\n", d)
	}
	prompt := "[Y]es / [n]o / [a]ll / [q]uit: "
	if step.Skippable {
		prompt = "[Y]es / [n]o / [s]kip (mark as done) / [a]ll / [q]uit: "
	}
	for {
		fmt.Print(prompt)
		key, err := util.ReadKey()
		if err != nil {
			// EOF or Ctrl-C with no answer -- treat as abort rather than assuming
			// consent.
			fmt.Println()
			return NotNow, errAborted
		}
		input := strings.ToLower(string(key))
		fmt.Println(strings.TrimSpace(input))

		switch input {
		case "y", "\n": // Enter picks the default, yes
			return Run, nil
		case "n":
			return NotNow, nil
		case "s":
			if step.Skippable {
				fmt.Printf("  marked as done without running: %s\n", step.Title)
				return MarkDone, nil
			}
		case "a":
			g.Force = true
			return Run, nil
		case "q":
			return NotNow, errAborted
		}
	}
}
