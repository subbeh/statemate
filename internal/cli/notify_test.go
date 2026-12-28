package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNotify(t *testing.T) {
	r := newHookRepo(t, "sources: [app]\n")
	// An #always script is pending on every run, so nothing would ever be clean.
	if err := os.Remove(filepath.Join(r.dir, ".matescripts", "lifecycle.sh#always#after")); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(r.dir, "app", ".config", "app", "app.conf")
	notifier := filepath.Join(fakeManagers(t, r), notifyCommand(runtime.GOOS, "", "")[0])
	fake := "#!/bin/sh\necho \"$*\" >> \"$MARKS/sent\"\n[ ! -e \"$MARKS/notifier-fails\" ]\n"

	// run checks how many notifications one mate notify sends.
	run := func(step string, want int, wantErr string) {
		t.Helper()
		_ = os.Remove(filepath.Join(r.marks, "sent"))
		_, err := execute(t, "notify")
		if (err == nil) != (wantErr == "") || err != nil && !strings.Contains(err.Error(), wantErr) {
			t.Errorf("%s: error %v, want %q", step, err, wantErr)
		}
		sent, _ := os.ReadFile(filepath.Join(r.marks, "sent"))
		if got := strings.Count(string(sent), "\n"); got != want {
			t.Errorf("%s: sent %d notifications, want %d: %q", step, got, want, sent)
		}
		if want > 0 && !strings.Contains(string(sent), "statemate: ~1") {
			t.Errorf("%s: notification lacks the status: %q", step, sent)
		}
	}
	apply := func() {
		t.Helper()
		if err := r.apply(t, nil, ""); err != nil {
			t.Fatal(err)
		}
	}

	run("without a notifier", 0, filepath.Base(notifier))
	writeFile(t, notifier, fake, 0755)
	run("first run, dirty", 0, "")
	run("still dirty", 0, "")
	apply()
	run("clean", 0, "")

	writeFile(t, conf, "changed\n", 0644)
	mateYAML := filepath.Join(r.dir, "mate.yaml")
	writeFile(t, mateYAML, "sources: [\n", 0644)
	run("broken config", 0, "loading config")
	writeFile(t, mateYAML, "sources: [app]\n", 0644)

	fails := filepath.Join(r.marks, "notifier-fails")
	writeFile(t, fails, "", 0644)
	run("failing notifier", 1, "sending notification")
	if err := os.Remove(fails); err != nil {
		t.Fatal(err)
	}
	run("dirty after failed runs", 1, "")
	run("dirty again", 0, "")

	apply()
	run("clean again", 0, "")
	writeFile(t, conf, "changed again\n", 0644)
	run("dirty a second time", 1, "")
}
