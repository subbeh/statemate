package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/spf13/pflag"
	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/encrypt"
)

func TestParseRepo(t *testing.T) {
	const https, ssh = "https://github.com/alice/dotfiles.git", "git@github.com:alice/dotfiles.git"
	for _, tt := range []struct {
		arg               string
		ssh               bool
		remote, bootstrap string
	}{
		{"alice", false, https, https},
		{"alice/cfg", false, "https://github.com/alice/cfg.git", "https://github.com/alice/cfg.git"},
		{"alice", true, ssh, https},
		{"git@host:owner/repo", false, "git@host:owner/repo", "https://host/owner/repo.git"},
		{"git@host:owner/repo.git", false, "git@host:owner/repo.git", "https://host/owner/repo.git"},
		{"ssh://git@host:2222/owner/repo.git", false, "ssh://git@host:2222/owner/repo.git", "https://host/owner/repo.git"},
		{"https://host/r", false, "https://host/r", "https://host/r"},
		{"file:///srv/r.git", false, "file:///srv/r.git", ""},
		{"/srv/r.git", false, "/srv/r.git", ""},
		{"../r", false, "../r", ""},
	} {
		got, err := parseRepo(tt.arg, tt.ssh)
		if err != nil || got != (repoURL{tt.remote, tt.bootstrap}) {
			t.Errorf("parseRepo(%q, ssh=%v) = %+v, %v", tt.arg, tt.ssh, got, err)
		}
	}
	for arg, ssh := range map[string]bool{"https://host/r": true, "/srv/r": true, "a/b/c": false, "-x": false, "": false} {
		if got, err := parseRepo(arg, ssh); err == nil {
			t.Errorf("parseRepo(%q, ssh=%v) = %+v, want an error", arg, ssh, got)
		}
	}
}

func TestRepoKey(t *testing.T) {
	want := repoKey("https://github.com/alice/dotfiles.git")
	for _, u := range []string{"git@github.com:alice/dotfiles", "ssh://git@GitHub.com:22/alice/dotfiles.git", "http://me@github.com/alice/dotfiles/"} {
		if got := repoKey(u); got != want {
			t.Errorf("repoKey(%q) = %q, want %q", u, got, want)
		}
	}
	if repoKey("file:///srv/r.git") != repoKey("/srv/r") || repoKey("git@github.com:bob/dotfiles") == want {
		t.Error("repoKey does not tell repositories apart by path alone")
	}
}

// machine is a new machine with alice's dotfiles published at GitHub's HTTPS
// and SSH URLs, which git maps to directories.
type machine struct {
	root, home, dotfiles string
}

func newMachine(t *testing.T, files map[string]string) *machine {
	t.Helper()
	root := filepath.Dir(initSandbox(t))
	m := &machine{root: root, home: filepath.Join(root, "home"), dotfiles: filepath.Join(root, "home", "dotfiles")}

	// The SSH URL only works once ~/.ssh-works exists, as with a missing key.
	writeFile(t, filepath.Join(root, "gitconfig"), `[user]
	name = t
	email = t@example.com
[init]
	defaultBranch = main
[url "file://`+root+`/https/"]
	insteadOf = https://github.com/
[url "file://`+root+`/no-key/"]
	insteadOf = git@github.com:
[include]
	path = `+m.home+`/.ssh-works
`, 0644)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("BW_SESSION", "")
	t.Setenv("LOG", filepath.Join(root, "log"))
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))

	src := filepath.Join(root, "src")
	for name, content := range files {
		writeFile(t, filepath.Join(src, name), content, 0644)
	}
	git(t, "init", "-q", src)
	git(t, "-C", src, "add", "-A")
	git(t, "-C", src, "commit", "-qm", "x")
	git(t, "clone", "-q", "--bare", src, filepath.Join(root, "https", "alice", "dotfiles.git"))
	return m
}

// sshWorks is the git config that makes the SSH URL reach the repository.
func (m *machine) sshWorks() string {
	return `[url "file://` + m.root + `/https/alice/"]
  insteadOf = git@github.com:alice/
`
}

func (m *machine) log(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(m.root, "log"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// tool puts a fake program on PATH.
func (m *machine) tool(t *testing.T, name, body string) {
	t.Helper()
	writeFile(t, filepath.Join(m.root, "bin", name), "#!/bin/sh\n"+body, 0755)
}

func git(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func mateInit(t *testing.T, args ...string) (string, error) {
	t.Helper()
	defer func() {
		// Flag values outlive the run.
		initCmd.Flags().VisitAll(func(f *pflag.Flag) {
			_ = f.Value.Set(f.DefValue)
			f.Changed = false
		})
	}()
	return execute(t, append([]string{"init"}, args...)...)
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const unlockedBW = `echo "bw $1" >>"$LOG"
case "$1" in
  status) echo '{"status":"unlocked"}' ;;
  list) cat "$VAULT" ;;
esac
`

// One command takes a machine without credentials to an applied repository,
// in the order each step needs the one before.
func TestInitRepoBootstrapsMachine(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	recipient := id.Recipient().String()
	enc, err := encrypt.NewAgeEncryptor(id.String(), "", []string{recipient})
	if err != nil {
		t.Fatal(err)
	}
	secretVars, err := enc.Encrypt([]byte("token: from-var-file\n"))
	if err != nil {
		t.Fatal(err)
	}

	m := newMachine(t, map[string]string{
		"mate.yaml": `sources: [app]
age:
  identity: ~/.config/statemate/key.txt
  recipients: [` + recipient + `]
var_files: [vars.yaml#enc]
init:
  packages:
    - vault-cli: uv
  files:
    - target: .config/statemate/key.txt
      content: '{{ bitwarden "statemate" "field" "age-key" }}'
    - target: '{{ .HomeDir }}/.ssh-works'
      content: '{{ bitwarden "statemate" "field" "ssh" }}'
      perm: 640
    - target: ~/token
      content: '{{ secret "echo live" }}'
    - target: ~/work-only
      content: x
      profile: work
profiles:
  work: {}
`,
		"vars.yaml#enc":                    string(secretVars),
		"app/.apprc#tmpl":                  "token={{ .Vars.token }}\n",
		".matescripts/01-a.sh#init#before": `echo "before key=$(cat ~/.config/statemate/key.txt 2>/dev/null)" >>"$LOG"`,
		".matescripts/01-b.sh#init#after":  `echo "after origin=$(git config remote.origin.url)" >>"$LOG"`,
		".matescripts/02-c.sh#once#after":  `echo apply >>"$LOG"`,
	})
	m.tool(t, "bw", unlockedBW)
	m.tool(t, "uv", `[ "$2" = install ] && echo "packages $3" >>"$LOG"; true`)
	writeFile(t, filepath.Join(m.root, "vault.json"), `[{"id":"1","name":"statemate","fields":[
		{"name":"age-key","value":"`+id.String()+`"},
		{"name":"ssh","value":`+jsonString(m.sshWorks())+`}]}]`, 0600)
	t.Setenv("VAULT", filepath.Join(m.root, "vault.json"))

	out, err := mateInit(t, "--yes", "--ssh", "alice")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}

	want := `packages vault-cli
before key=
bw status
bw status
bw sync
bw list
after origin=git@github.com:alice/dotfiles.git
apply
`
	if got := m.log(t); got != want {
		t.Errorf("steps ran as:\n%swant:\n%s\noutput:\n%s", got, want, out)
	}
	if got := read(t, filepath.Join(m.home, ".apprc")); got != "token=from-var-file\n" {
		t.Errorf("applied file = %q", got)
	}
	if got := read(t, filepath.Join(m.home, "token")); got != "live\n" {
		t.Errorf("file from a secret command = %q", got)
	}
	if got := config.LocalSourceDir(); got != m.dotfiles {
		t.Errorf("registered source_dir = %q, want %q", got, m.dotfiles)
	}

	key := filepath.Join(m.home, ".config", "statemate", "key.txt")
	if got := read(t, key); got != id.String()+"\n" {
		t.Errorf("age key = %q", got)
	}
	for path, want := range map[string]os.FileMode{
		key:                                 0600,
		filepath.Dir(key):                   0700,
		filepath.Join(m.home, ".ssh-works"): 0640,
	} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: mode %v, %v; want %o", path, info.Mode().Perm(), err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(m.home, "work-only")); err == nil {
		t.Error("wrote a file of another profile")
	}
}

func jsonString(s string) string {
	return `"` + strings.NewReplacer("\n", `\n`, `"`, `\"`).Replace(s) + `"`
}

// Without credentials for the SSH URL, origin stays on HTTPS; a later init on
// the same clone switches it.
func TestInitSwitchesRemoteOnceReachable(t *testing.T) {
	m := newMachine(t, map[string]string{"mate.yaml": "sources: []\n"})

	for _, want := range []string{"https://github.com/alice/dotfiles.git", "git@github.com:alice/dotfiles.git"} {
		if out, err := mateInit(t, "--yes", "--ssh", "alice"); err != nil {
			t.Fatalf("init: %v\n%s", err, out)
		}
		if got := gitOrigin(m.dotfiles); got != want {
			t.Errorf("origin = %q, want %q", got, want)
		}
		writeFile(t, filepath.Join(m.home, ".ssh-works"), m.sshWorks(), 0644)
	}

	// Asking for the HTTPS remote again must not undo it.
	if out, err := mateInit(t, "--yes", "alice"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if got := gitOrigin(m.dotfiles); got != "git@github.com:alice/dotfiles.git" {
		t.Errorf("origin = %q after init without --ssh", got)
	}
}

func TestCloneRepoDestination(t *testing.T) {
	m := newMachine(t, map[string]string{"mate.yaml": "sources: []\n"})
	repo := repoURL{remote: "https://github.com/alice/dotfiles.git", bootstrap: "https://github.com/alice/dotfiles.git"}
	dir := func(name string) string { return filepath.Join(m.root, name) }

	if err := os.Mkdir(dir("empty"), 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir("files"), "x"), "", 0644)
	git(t, "clone", "-q", "https://github.com/alice/dotfiles.git", dir("same"))
	writeFile(t, filepath.Join(dir("same"), "mate.yaml"), "edited\n", 0644)
	git(t, "clone", "-q", "https://github.com/alice/dotfiles.git", dir("other"))
	git(t, "-C", dir("other"), "remote", "set-url", "origin", "git@github.com:bob/dotfiles.git")

	for name, ok := range map[string]bool{"missing": true, "empty": true, "same": true, "files": false, "other": false} {
		err := cloneRepo(repo, "", dir(name))
		if (err == nil) != ok {
			t.Errorf("%s: %v", name, err)
		}
		if ok && gitOrigin(dir(name)) != repo.remote {
			t.Errorf("%s: origin = %q", name, gitOrigin(dir(name)))
		}
	}
	if got := read(t, filepath.Join(dir("same"), "mate.yaml")); got != "edited\n" {
		t.Errorf("existing clone was touched: %q", got)
	}
}

// When HTTPS cannot be read, the remote URL is cloned instead, with git free to
// ask for credentials. A failed clone leaves nothing behind that was not there.
func TestCloneRepoFallsBackToRemote(t *testing.T) {
	m := newMachine(t, map[string]string{"mate.yaml": "sources: []\n"})
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	m.tool(t, "git", `[ "$1" = clone ] && echo "prompt=$GIT_TERMINAL_PROMPT" >>"$LOG"
exec `+realGit+` "$@"
`)
	dir := filepath.Join(m.root, "clone")
	private := repoURL{remote: "git@github.com:alice/dotfiles.git", bootstrap: "https://github.com/alice/private.git"}

	if err := cloneRepo(private, "", dir); err == nil || !strings.Contains(err.Error(), "ssh-agent") {
		t.Errorf("clone without credentials: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("failed clone left %s behind", dir)
	}

	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = cloneRepo(private, "", dir)
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("failed clone removed a directory that was there: %v", err)
	}

	writeFile(t, filepath.Join(m.home, ".ssh-works"), m.sshWorks(), 0644)
	if err := cloneRepo(private, "", dir); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimPrefix(m.log(t), strings.Repeat("prompt=0\nprompt=\n", 2)); got != "prompt=0\nprompt=\n" {
		t.Errorf("GIT_TERMINAL_PROMPT per clone:\n%s", m.log(t))
	}
}

// An existing credential file is only replaced on request, and only with
// content that rendered.
func TestInitFilesExisting(t *testing.T) {
	const static, broken = "new", `{{ bitwarden "gone" "field" "x" }}`
	for _, tt := range []struct {
		name, content, stdin string
		args                 []string
		want                 string
		fails                bool
	}{
		{name: "declined", content: static, stdin: "y\nn\nn\n", want: "old\n"},
		{name: "confirmed", content: static, stdin: "y\ny\nn\n", want: "new\n"},
		{name: "yes keeps", content: broken, args: []string{"--yes"}, want: "old\n"},
		{name: "yes force", content: static, args: []string{"--yes", "--force"}, want: "new\n"},
		{name: "render failure", content: broken, args: []string{"--yes", "--force"}, want: "old\n", fails: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := initSandbox(t)
			root := filepath.Dir(repo)
			m := &machine{root: root, home: filepath.Join(root, "home")}
			t.Setenv("LOG", filepath.Join(root, "log"))
			t.Setenv("VAULT", os.DevNull)
			t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
			m.tool(t, "bw", unlockedBW)
			key := filepath.Join(m.home, "keys", "key")
			writeFile(t, key, "old\n", 0600)
			writeFile(t, filepath.Join(repo, "mate.yaml"), "sources: []\ninit:\n  files:\n    - target: ~/keys/key\n      content: '"+tt.content+"'\n", 0644)
			withStdin(t, tt.stdin)

			out, err := mateInit(t, tt.args...)
			if (err != nil) != tt.fails {
				t.Fatalf("init: %v\n%s", err, out)
			}
			if got := read(t, key); got != tt.want {
				t.Errorf("key = %q, want %q\n%s", got, tt.want, out)
			}
			if entries, _ := os.ReadDir(filepath.Dir(key)); len(entries) != 1 {
				t.Errorf("left extra files next to the key: %v", entries)
			}
			if got := m.log(t); (got != "") != tt.fails {
				t.Errorf("bw ran for a file that needs no secret:\n%s", got)
			}
		})
	}
}

// --yes answers everything in the apply but a conflict, which would overwrite a
// file mate did not write.
func TestInitYesKeepsConflictingTarget(t *testing.T) {
	m := newMachine(t, map[string]string{"mate.yaml": "sources: [app]\n", "app/.apprc": "new\n"})
	target := filepath.Join(m.home, ".apprc")
	writeFile(t, target, "mine\n", 0644)
	withStdin(t, "")

	if out, err := mateInit(t, "--yes", "--force", "alice"); err == nil || !strings.Contains(err.Error(), "conflicts left alone") {
		t.Errorf("init: %v\n%s", err, out)
	}
	if got := read(t, target); got != "mine\n" {
		t.Errorf("target = %q", got)
	}
}

// With nobody logged in and no terminal to log in on, init says how to.
func TestInitBitwardenLoginNeedsTerminal(t *testing.T) {
	m := newMachine(t, map[string]string{"mate.yaml": "sources: []\ninit:\n  files:\n    - target: ~/key\n      content: '{{ bitwarden \"a\" \"field\" \"b\" }}'\n"})
	m.tool(t, "bw", `echo '{"status":"unauthenticated"}'`)
	withStdin(t, "")

	if out, err := mateInit(t, "--yes", "alice"); err == nil || !strings.Contains(err.Error(), "Run: bw login") {
		t.Errorf("init: %v\n%s", err, out)
	}
}

// Without a terminal, init stops before the first step that has to ask, and a
// machine with nothing left to ask about is fine.
func TestInitWithoutTerminal(t *testing.T) {
	repo := initSandbox(t)
	writeFile(t, filepath.Join(repo, "mate.yaml"), "sources: []\n", 0644)
	withStdin(t, "")

	if _, err := mateInit(t); err != errNoTerminal {
		t.Errorf("unregistered: %v", err)
	}
	if got := config.LocalSourceDir(); got != "" {
		t.Errorf("registered %q without asking", got)
	}

	if err := config.SaveLocalSourceDir(repo); err != nil {
		t.Fatal(err)
	}
	if out, err := mateInit(t); err != nil {
		t.Errorf("registered: %v\n%s", err, out)
	}

	writeFile(t, filepath.Join(repo, ".matescripts", "a.sh#init"), "touch "+repo+"/ran", 0644)
	if _, err := mateInit(t); err != errNoTerminal {
		t.Errorf("with an #init script: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "ran")); err == nil {
		t.Error("ran a script without asking")
	}
}

// Registering a second clone used to replace the first without asking.
func TestInitAsksBeforeReplacingRegistration(t *testing.T) {
	repo := initSandbox(t)
	writeFile(t, filepath.Join(repo, "mate.yaml"), "sources: []\nprofiles:\n  work: {}\n", 0644)
	if err := config.SaveLocalSourceDir("/elsewhere"); err != nil {
		t.Fatal(err)
	}

	withStdin(t, "n\n")
	if out, err := mateInit(t); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if got := config.LocalSourceDir(); got != "/elsewhere" {
		t.Errorf("source_dir = %q after declining", got)
	}

	// Accepting goes on to offer the profiles, none of which is detected.
	withStdin(t, "y\n7\n1\nn\n")
	if out, err := mateInit(t); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if got := read(t, config.LocalConfigPath()); got != "profile: \"work\"\nsource_dir: \""+repo+"\"\n" {
		t.Errorf("local config = %q", got)
	}
}
