package plan

import (
	"os"
	"testing"

	"github.com/subbeh/statemate/internal/template"
)

func TestEnv(t *testing.T) {
	home := newRepo(t, map[string]string{"mate.yaml": `profile: devbox
env:
  T_TOP: top
  T_PARENT: top
  T_CHILD: top
profiles:
  linux:
    env:
      T_PARENT: linux
      T_CHILD: linux
  devbox:
    extends: linux
    env:
      T_CHILD: devbox
      T_OTHER: $T_CHILD/${T_CHILD}
      T_LITERAL: a~/b$$T_CHILD$${T_CHILD:-x}
      PATH: ~/bin:~:$PATH
`})
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("T_CHILD", "shell")
	for _, name := range []string{"T_TOP", "T_PARENT", "T_OTHER", "T_LITERAL"} {
		t.Setenv(name, "")
	}

	// A second load in the same run must expand from the original environment too.
	for range 2 {
		env, err := NewEnv("", "")
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{
			"T_TOP":     "top",
			"T_PARENT":  "linux",
			"T_CHILD":   "devbox",
			"T_OTHER":   "shell/shell",
			"T_LITERAL": "a~/b$T_CHILD${T_CHILD:-x}",
			"PATH":      home + "/bin:" + home + ":/usr/bin:/bin",
		} {
			if got := os.Getenv(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
			got, err := template.Render([]byte(`{{ env "`+name+`" }}`), env.TmplCtx)
			if err != nil || string(got) != want {
				t.Errorf("template: %s = %q, %v, want %q", name, got, err, want)
			}
		}
	}
}
