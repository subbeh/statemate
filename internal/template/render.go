package template

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"sort"
	"text/template"

	"github.com/Masterminds/sprig/v3"
	"github.com/subbeh/statemate/internal/util"
)

func Render(content []byte, ctx *Context) ([]byte, error) {
	tmpl, err := template.New("").Funcs(funcMap(ctx)).Parse(string(content))
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, ctx); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func RenderFile(path string, ctx *Context) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Render(content, ctx)
}

// funcMap builds the function set available to templates: sprig's library as a
// base, with statemate's own functions layered on top.
//
// Statemate wins on a name clash, keeping existing templates working. Three
// names collide: env, default and indent. env matters most -- statemate's reads
// the rendering context, while sprig's reads the live process environment.
// Statemate's default also leaves 0 and false alone, where sprig's replaces them.
func funcMap(ctx *Context) template.FuncMap {
	fm := sprig.TxtFuncMap()
	maps.Copy(fm, mateFuncs(ctx))
	return fm
}

// FuncMap exposes the rendering function set so other packages render with the
// same functions Render does. Secret discovery in particular must parse every
// template Render can, or it silently skips the file and never fetches its
// secrets.
func FuncMap(ctx *Context) template.FuncMap {
	return funcMap(ctx)
}

// MateFuncNames lists statemate's own template functions, as opposed to the sprig
// ones underneath. The documentation test uses it to check each is documented.
func MateFuncNames() []string {
	names := make([]string, 0, len(mateFuncs(nil)))
	for name := range mateFuncs(nil) {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func mateFuncs(ctx *Context) template.FuncMap {
	secret := func(provider, item, typ, field string) (string, error) {
		if ctx.SecretLookup == nil {
			return "", fmt.Errorf("secrets not configured (run 'mate secrets update')")
		}
		return ctx.SecretLookup(provider, item, typ, field)
	}
	return template.FuncMap{
		"env": func(name string) string {
			return ctx.Env[name]
		},
		"var": func(name string) any {
			return ctx.Vars[name]
		},
		"cmd": func(cmd string) (string, error) {
			return ctx.Cmd(cmd)
		},
		"default": func(def, val any) any {
			if val == nil || val == "" {
				return def
			}
			return val
		},
		"required": func(val any) (any, error) {
			if val == nil || val == "" {
				return nil, fmt.Errorf("required value is missing or empty")
			}
			return val, nil
		},
		"base64Decode": func(val string) (string, error) {
			decoded, err := base64.StdEncoding.DecodeString(val)
			if err != nil {
				return "", fmt.Errorf("base64 decode: %w", err)
			}
			return string(decoded), nil
		},
		"bitwarden": func(item, typ, field string) (string, error) {
			return secret("bitwarden", item, typ, field)
		},
		"bitwardenAttachment": func(item, filename string) (string, error) {
			return secret("bitwarden", item, "attachment", filename)
		},
		"secret": func(command string) (string, error) {
			return secret("command", command, "", "")
		},
		"onepassword": func(ref string) (string, error) {
			return secret("onepassword", ref, "", "")
		},
		"keepassxc": func(entry, attribute string) (string, error) {
			return secret("keepassxc", entry, "attribute", attribute)
		},
		"indent": util.IndentLines,
	}
}
