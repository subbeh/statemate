package cli

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"github.com/subbeh/statemate/internal/util"
)

var notifyCmd = &cobra.Command{
	Use:   "notify",
	Short: "Send a desktop notification when there is something to apply",
	Long: `Check once for what 'mate status --short' reports, and send one desktop
notification when there is something to do and the previous run found nothing.

It sends nothing on the first run, while there is still something to do, or when
everything is up to date again. Run it from a timer, such as a systemd user timer
or a launchd agent. An '#always' script is pending on every run, so with one there
is always something to do and no notification is ever sent.

The notification goes through notify-send on Linux and osascript on macOS. A run
that fails, also because that program is missing or fails, exits non-zero and
does not count as the previous run.`,
	Args: cobra.NoArgs,
	RunE: runNotify,
}

func init() {
	rootCmd.AddCommand(notifyCmd)
}

func runNotify(cmd *cobra.Command, args []string) error {
	// Checked on every run, so a missing notifier shows before there is drift.
	notifier := notifyCommand(runtime.GOOS, "", "")[0]
	if _, err := exec.LookPath(notifier); err != nil {
		return fmt.Errorf("cannot send notifications: %w", err)
	}

	env, err := newEnv(cmd)
	if err != nil {
		return err
	}
	p, err := env.Plan()
	if err != nil {
		return err
	}
	defer func() { _ = p.Close() }()

	db, err := p.DB()
	if err != nil {
		return err
	}
	result, err := p.Changes(false)
	if err != nil {
		return err
	}
	orphans, err := p.Orphans()
	if err != nil {
		return err
	}
	_, pendingScripts, err := findScripts(env, db, result.Changes)
	if err != nil {
		return err
	}
	pendingSecrets, err := countPendingSecrets(env)
	if err != nil {
		return err
	}
	status := shortStatus(result.Changes, orphans, pendingScripts, pendingSecrets)

	wasClean, err := db.WasClean()
	if err != nil {
		return fmt.Errorf("reading the previous status: %w", err)
	}
	if wasClean && status != "" {
		c := notifyCommand(runtime.GOOS, "statemate: "+status, "Run 'mate status' to see what apply would change")
		if out, err := util.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			return fmt.Errorf("sending notification: %s: %w: %s", c[0], err, strings.TrimSpace(string(out)))
		}
	}
	if err := db.SetNotifyDirty(status != ""); err != nil {
		return fmt.Errorf("recording the status: %w", err)
	}
	return nil
}

// notifyCommand is the command that shows a notification on goos.
func notifyCommand(goos, title, body string) []string {
	if goos == "darwin" {
		// As arguments, so the text needs no AppleScript quoting.
		return []string{
			"osascript",
			"-e", "on run argv",
			"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
			"-e", "end run",
			title, body,
		}
	}
	return []string{"notify-send", "--app-name=statemate", title, body}
}
