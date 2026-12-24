package cli

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/subbeh/statemate/internal/config"
	"github.com/subbeh/statemate/internal/plan"
)

// References are found in what apply would render under the profile, and nowhere
// else. Each file asks for a secret named after itself.
func TestReferences(t *testing.T) {
	isolateHome(t)
	repo := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(repo); err == nil {
		repo = resolved
	}

	files := []string{
		"mate.yaml",
		"common/plain.conf",
		"common/app.conf#tmpl",
		"common/work.conf#tmpl#profile:work",
		"common/home.conf#tmpl#profile:home",
		"common/.mate.yaml",
		"common/.matescripts/setup.sh#tmpl",
		"common/.matescripts/work.sh#tmpl#profile:work",
		"common/.matescripts/raw.sh",
		".matescripts/root.sh#tmpl",
		".matescripts/nested/deep.sh#tmpl",
		".matescripts/home.sh#tmpl#profile:home",
	}
	for _, f := range files {
		path := filepath.Join(repo, f)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		content := "# {{ bitwarden \"" + f + "\" \"field\" \"f\" }}\n"
		switch f {
		case "mate.yaml":
			content = `sources: [common]
profiles: {home: {}, work: {}}
hooks:
  every: {match: x, do: [{run: '{{ bitwarden "hook every" "field" "f" }}'}]}
  home: {match: x, profile: home, do: [{run: '{{ bitwarden "hook home" "field" "f" }}'}]}
  off: {match: x, enabled: false, do: [{run: '{{ bitwarden "hook off" "field" "f" }}'}]}
`
		case "common/.mate.yaml": // rendered once when it is read, and the hook again when it runs
			content += "hooks:\n  source: {match: x, do: [{run: '{{`{{ bitwarden \"hook common/source\" \"field\" \"f\" }}`}}'}]}\n"
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cfg, err := config.Load(filepath.Join(repo, "mate.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		profile string
		want    []string
	}{
		{
			// Under a profile, apply deploys only that profile's files and runs
			// only its scripts; discovery must not fetch secrets for the rest.
			profile: "home",
			want: []string{
				".matescripts/home.sh#tmpl#profile:home",
				".matescripts/nested/deep.sh#tmpl",
				".matescripts/root.sh#tmpl",
				"common/.mate.yaml",
				"common/.matescripts/setup.sh#tmpl",
				"common/app.conf#tmpl",
				"common/home.conf#tmpl#profile:home",
				"hook common/source",
				"hook every",
				"hook home",
			},
		},
		{
			// With no profile apply deploys every file but runs only scripts
			// without a #profile: attribute.
			profile: "",
			want: []string{
				".matescripts/nested/deep.sh#tmpl",
				".matescripts/root.sh#tmpl",
				"common/.mate.yaml",
				"common/.matescripts/setup.sh#tmpl",
				"common/app.conf#tmpl",
				"common/home.conf#tmpl#profile:home",
				"common/work.conf#tmpl#profile:work",
				"hook common/source",
				"hook every",
			},
		},
	}

	for _, tc := range tests {
		t.Run("profile="+tc.profile, func(t *testing.T) {
			env, err := plan.FromConfig(cfg, tc.profile)
			if err != nil {
				t.Fatal(err)
			}
			refs := env.References(plan.Scope{})
			var got []string
			for _, item := range refs.Items {
				got = append(got, item.Item)
			}
			sort.Strings(got)
			if !slices.Equal(got, tc.want) || len(refs.Skipped) > 0 {
				t.Errorf("got  %q\nwant %q\nskipped %v", got, tc.want, refs.Skipped)
			}
		})
	}
}

// newVaultRepo is newIdentityRepo with an unlocked bw that has the items one and
// two, each with the field f, and logs its calls to $MARKS/bw.
func newVaultRepo(t *testing.T, mateYAML string) *hookRepo {
	t.Helper()
	r, _, _ := newIdentityRepo(t, mateYAML, "echo {key}")
	writeFile(t, filepath.Join(fakeManagers(t, r), "bw"), `#!/bin/sh
echo "$1" >> "$MARKS/bw"
case "$1" in
  status) echo '{"status":"unlocked"}' ;;
  list) echo '[{"name":"one","fields":[{"name":"f","value":"v1"}]},{"name":"two","fields":[{"name":"f","value":"v2"}]}]' ;;
esac
`, 0755)
	return r
}

func secretRef(item string) string { return `{{ bitwarden "` + item + `" "field" "f" }}` }

// wantError checks that err names everything in want and nothing in not.
func wantError(t *testing.T, err error, want []string, not ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want one with %q", want)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error lacks %q: %v", w, err)
		}
	}
	for _, n := range not {
		if strings.Contains(err.Error(), n) {
			t.Errorf("error should not mention %q: %v", n, err)
		}
	}
}

// A secret that only a hook in mate.yaml asks for used to be found by nothing.
func TestApply_FetchesSecretsOfHooks(t *testing.T) {
	const hook = "sources: [app, other]\nhooks:\n  h: {match: '*.conf', do: [{run: 'touch \"$MARKS/{{ bitwarden \"one\" \"field\" \"f\" }}\"'}]}\n"
	for _, source := range []string{"", "app"} {
		r := newVaultRepo(t, hook)
		if out, err := execute(t, "secrets", "status"); err != nil || !strings.Contains(out, "one/field/f") {
			t.Errorf("secrets status: %q, %v", out, err)
		}
		if err := r.apply(t, nil, source); err != nil || !r.ran("v1") {
			t.Errorf("apply --source %q: %v, or the hook did not run with the secret", source, err)
		}
	}
}

// Every source's .mate.yaml is read, so --source needs the secrets of them all,
// but not those of the other sources' files.
func TestApplySource_FetchesSecretsOfEveryDirConfig(t *testing.T) {
	r := newVaultRepo(t, "sources: [app, other]\n")
	writeFile(t, filepath.Join(r.dir, "other", ".mate.yaml"), "generate:\n  - {target: .k, content: '"+secretRef("one")+"'}\n", 0644)
	writeFile(t, filepath.Join(r.dir, "other", "t#tmpl"), secretRef("gone"), 0644)
	if err := r.apply(t, nil, "app"); err != nil {
		t.Errorf("apply --source app: %v", err)
	}
}

// A run for a path stops before it writes anything, naming what the file and its
// hook need, and never asks the vault.
func TestApplyPath_NamesMissingSecrets(t *testing.T) {
	r := newVaultRepo(t, "sources: [app, other]\nhooks:\n  h: {match: '*.conf', do: [{run: 'echo "+secretRef("two")+"'}]}\n")
	conf := filepath.Join(r.dir, "app", ".config", "app")
	writeFile(t, filepath.Join(r.dir, "other", "t#tmpl"), secretRef("elsewhere"), 0644)

	wantError(t, r.apply(t, []string{conf}, ""), []string{"bitwarden:two:"}, "elsewhere")
	writeFile(t, filepath.Join(conf, "more.conf#tmpl"), secretRef("one")+secretRef("three"), 0644)
	wantError(t, r.apply(t, []string{conf}, ""),
		[]string{"3 secrets not cached", "bitwarden:one:", "bitwarden:two:", "bitwarden:three:"}, "elsewhere")
	if _, err := os.Stat(filepath.Join(r.home, ".config/app/app.conf")); err == nil || r.ran("bw") {
		t.Error("the apply wrote a file or asked the vault")
	}
}

func TestStatusAndDiff_NameEveryMissingSecret(t *testing.T) {
	r := newVaultRepo(t, "sources: [app, other]\n")
	manual := filepath.Join(r.dir, ".matescripts", "m.sh#tmpl")
	writeFile(t, manual, "# "+secretRef("manual"), 0755)
	if out, err := execute(t, "status"); err != nil || !strings.Contains(out, "1 secrets need refresh") {
		t.Errorf("a manual script's secret should not stop status: %q, %v", out, err)
	}
	writeFile(t, filepath.Join(r.dir, "app", "t#tmpl"), secretRef("one"), 0644)
	writeFile(t, filepath.Join(r.dir, "other", "t2#tmpl"), secretRef("two"), 0644)
	for _, cmd := range []string{"status", "diff"} {
		_, err := execute(t, cmd)
		wantError(t, err, []string{"bitwarden:one:", "bitwarden:two:"})
	}
	// Even when a source cannot be read without one.
	writeFile(t, filepath.Join(r.dir, "other", ".mate.yaml"), "# "+secretRef("three"), 0644)
	_, err := execute(t, "status")
	wantError(t, err, []string{"bitwarden:one:", "bitwarden:two:", "bitwarden:three:"})
}

func TestSecretsUpdate_BadReferences(t *testing.T) {
	r := newVaultRepo(t, "sources: [app]\n")
	writeFile(t, filepath.Join(r.dir, "app", "t#tmpl"), secretRef("one")+secretRef("gone")+`{{ bitwarden "two" "field" "typo" }}`, 0644)
	writeFile(t, filepath.Join(r.dir, "app", "broken#tmpl"), secretRef("two")+"{{ nope }}", 0644)

	var err error
	out := output(t, func() { _, err = execute(t, "secrets", "update") })
	wantError(t, err, []string{"bitwarden:gone:field:f", "bitwarden:two:field:typo"}, "bitwarden:one:")
	if !strings.Contains(out, "app/broken#tmpl") || !strings.Contains(out, `"nope" not defined`) {
		t.Errorf("no warning about the template that does not parse: %q", out)
	}
	if out, _ := execute(t, "secrets", "status"); strings.Contains(out, " one/field/f") || !strings.Contains(out, " gone/field/f") {
		t.Errorf("secrets status after the update: %q, want only the bad ones", out)
	}

	cache := filepath.Join(os.Getenv("XDG_STATE_HOME"), "statemate", "secrets.age")
	writeFile(t, cache, "-----BEGIN AGE ENCRYPTED FILE-----\nno\n", 0600)
	for _, cmd := range []string{"status", "list"} {
		_, err := execute(t, "secrets", cmd)
		wantError(t, err, []string{"the secrets cache cannot be read"})
	}
}

// Commands are fetched next to bitwarden and only by an update: whatever renders
// reads the cache. One that fails is named without its output.
func TestSecretCommands(t *testing.T) {
	r := newVaultRepo(t, "sources: [app]\nprofiles: {work: {}}\n")
	writeFile(t, filepath.Join(os.Getenv("PATH"), "pm"), `#!/bin/sh
echo "$*" >> "$MARKS/pm"
echo "value of $2"
[ "$1" = read ]
`, 0755)
	tmpl := filepath.Join(r.dir, "app", "t#tmpl")
	writeFile(t, tmpl, secretRef("one")+`
{{ secret "pm read op://a:b/c" }}
{{ if eq .Profile "work" }}{{ secret "pm read work" }}{{ else }}{{ secret "pm read home" }}{{ end }}
`, 0644)
	calls := func() string {
		data, _ := os.ReadFile(filepath.Join(r.marks, "pm"))
		return string(data)
	}

	_, err := execute(t, "status")
	wantError(t, err, []string{"bitwarden:one:", "command:pm read op://a:b/c", "command:pm read home"}, "work")
	if got := calls(); got != "" {
		t.Errorf("status ran %q", got)
	}
	if out, err := execute(t, "secrets", "update"); err != nil {
		t.Fatalf("secrets update: %q, %v", out, err)
	}
	want := "read op://a:b/c\nread home\n"
	if got := calls(); got != want {
		t.Errorf("update ran %q, want %q", got, want)
	}
	if out, err := execute(t, "status"); err != nil {
		t.Errorf("status: %q, %v", out, err)
	}
	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(r.home, "t")); got != "v1\nvalue of op://a:b/c\nvalue of home\n" {
		t.Errorf("applied file = %q", got)
	}
	if got := calls(); got != want {
		t.Errorf("status or apply ran a cached command: %q", got)
	}

	// A command that worked before and now prints nothing keeps its cached value.
	writeFile(t, tmpl, `{{ secret "pm fail x" }}{{ secret "pm read new" }}{{ secret "pm read home" }}`, 0644)
	writeFile(t, filepath.Join(os.Getenv("PATH"), "pm"), "#!/bin/sh\n[ \"$2\" = home ] || echo \"value of $2\"\n[ \"$1\" = read ]\n", 0755)
	_, err = execute(t, "secrets", "update")
	wantError(t, err, []string{"command:pm fail x: exit status 1", "command:pm read home: printed nothing"}, "value of", "pm read new")
	if out, _ := execute(t, "secrets", "status"); !strings.Contains(out, "  pm fail x\n") || strings.Contains(out, "pm read") {
		t.Errorf("secrets status = %q, want only the command that never worked", out)
	}
	writeFile(t, tmpl, `{{ secret "pm read home" }}`, 0644)
	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(r.home, "t")); got != "value of home" {
		t.Errorf("applied file = %q, want the value cached before", got)
	}
}

// 1Password and KeePassXC are read next to the others. However many references
// there are, op signs in and mate asks for the database password only once.
func TestNativeProviders(t *testing.T) {
	r := newVaultRepo(t, "sources: [app]\nkeepassxc: {database: ~/my.kdbx, key_file: ~/my.key}\n")
	bin := os.Getenv("PATH")
	t.Setenv("OP_SESSION_ME", "")
	writeFile(t, filepath.Join(bin, "op"), `#!/bin/sh
echo "$*" >> "$MARKS/op"
if [ "$1" = signin ]; then echo 'export OP_SESSION_ME="tok-1"'; exit; fi
[ "$OP_SESSION_ME" = tok-1 ] || { echo "[ERROR] You are not currently signed in. Please run 'op signin --help'" >&2; exit 1; }
[ "$3" != op://v/gone/f ] || { echo "[ERROR] gone isn't an item" >&2; exit 1; }
echo "op value of $3"
`, 0755)
	writeFile(t, filepath.Join(bin, "keepassxc-cli"), `#!/bin/sh
echo "$*" >> "$MARKS/kp"
echo "Enter password to unlock my.kdbx: " >&2
read -r pw
[ "$pw" = "p w" ] || { echo "Invalid credentials were provided" >&2; exit 1; }
case "$*" in
  ls*) echo Work/ ;;
  *Notes*) echo ;;
  *) echo "kp value of $*" ;;
esac
`, 0755)
	calls := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(r.marks, name))
		return string(data)
	}
	update := func(password string) (string, error) {
		withStdin(t, password+"\n")
		return execute(t, "secrets", "update")
	}
	tmpl := filepath.Join(r.dir, "app", "t#tmpl")
	writeFile(t, tmpl, secretRef("one")+`
{{ secret "echo cmd" }}
{{ onepassword "op://v/a/f" }}
{{ onepassword "op://v/b/f" }}
{{ keepassxc "Work/a" "Password" }}
{{ keepassxc "Work/b" "api key" }}
`, 0644)

	_, err := execute(t, "status")
	wantError(t, err, []string{"onepassword:op://v/a/f", "keepassxc:Work/a:attribute:Password"})
	if calls("op")+calls("kp") != "" {
		t.Error("status ran a password manager")
	}

	_, err = update("wrong")
	wantError(t, err, []string{"opening ~/my.kdbx: Invalid credentials"}, "Enter password", "Work/a")
	// The other managers' secrets are kept, also of one that comes later.
	if out, _ := execute(t, "secrets", "status"); strings.Count(out, "\n  ") != 2 || strings.Count(out, "  Work/") != 2 {
		t.Errorf("secrets status after a wrong password = %q, want only the KeePassXC ones", out)
	}

	// When every manager fails, a cache that cannot be read is left alone.
	cache := filepath.Join(os.Getenv("XDG_STATE_HOME"), "statemate", "secrets.age")
	good := read(t, cache)
	content := read(t, tmpl)
	const unreadable = "-----BEGIN AGE ENCRYPTED FILE-----\nno\n"
	writeFile(t, cache, unreadable, 0600)
	writeFile(t, tmpl, `{{ keepassxc "Work/a" "Password" }}`, 0644)
	_, err = update("wrong")
	wantError(t, err, []string{"Invalid credentials"})
	if read(t, cache) != unreadable {
		t.Error("a fetch that found nothing replaced the cache")
	}
	writeFile(t, cache, good, 0600)
	writeFile(t, tmpl, content, 0644)


	for _, name := range []string{"op", "kp"} {
		if err := os.Remove(filepath.Join(r.marks, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("OP_SESSION_ME", "")
	if out, err := update("p w"); err != nil {
		t.Fatalf("secrets update: %q, %v", out, err)
	}
	if got := strings.Count(calls("op"), "signin"); got != 1 {
		t.Errorf("op signed in %d times:\n%s", got, calls("op"))
	}
	flags := "--key-file " + r.home + "/my.key -- " + r.home + "/my.kdbx"
	wantKP := "ls " + flags + "\n" +
		"show --show-protected --attributes=Password " + flags + " Work/a\n" +
		"show --show-protected --attributes=api key " + flags + " Work/b\n"
	if got := calls("kp"); got != wantKP {
		t.Errorf("keepassxc-cli ran\n%swant\n%s", got, wantKP)
	}
	if err := r.apply(t, nil, ""); err != nil {
		t.Fatal(err)
	}
	want := "v1\ncmd\nop value of op://v/a/f\nop value of op://v/b/f\n" +
		"kp value of show --show-protected --attributes=Password " + flags + " Work/a\n" +
		"kp value of show --show-protected --attributes=api key " + flags + " Work/b\n"
	if got := read(t, filepath.Join(r.home, "t")); got != want {
		t.Errorf("applied file = %q, want %q", got, want)
	}

	// A bad reference or an empty value is named, and does not sign in again.
	writeFile(t, tmpl, `{{ onepassword "op://v/gone/f" }}{{ onepassword "op://v/c/f" }}{{ keepassxc "Work/a" "Notes" }}`, 0644)
	_, err = update("p w")
	wantError(t, err, []string{"onepassword:op://v/gone/f: [ERROR] gone isn't an item", "keepassxc:Work/a:attribute:Notes: printed nothing"}, "op://v/c/f")
	if got := strings.Count(calls("op"), "signin"); got != 1 {
		t.Errorf("a bad reference signed in again:\n%s", calls("op"))
	}
}
