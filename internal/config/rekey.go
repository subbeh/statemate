package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// EncryptsWith returns the one of age and gpg that encrypts, which is age when
// neither is set up yet.
func (c *Config) EncryptsWith() (string, error) {
	hasAge, hasGPG := c.Age != nil && len(c.Age.Recipients) > 0, c.GPG != nil
	switch {
	case c.EncryptWith != "":
		return c.EncryptWith, nil
	case hasAge && hasGPG:
		return "", errors.New("both age and gpg recipients are configured: set encrypt_with to age or gpg")
	case hasGPG:
		return "gpg", nil
	}
	return "age", nil
}

// Recipients returns the recipients of tool, "age" or "gpg".
func (c *Config) Recipients(tool string) []string {
	if tool == "gpg" && c.GPG != nil {
		return c.GPG.Recipients
	}
	if tool == "age" && c.Age != nil {
		return c.Age.Recipients
	}
	return nil
}

// LocalKeys reports whether the local config sets age, gpg or encrypt_with, which
// then replaces what mate.yaml says.
func LocalKeys() bool {
	lc := loadLocalConfig()
	return lc != nil && (lc.Age != nil || lc.GPG != nil || lc.EncryptWith != "")
}

var (
	encryptWithLine = regexp.MustCompile(`(?m)^(encrypt_with\s*[:=]\s*["']?)(?:age|gpg)\b`)
	yamlAgeBlock    = regexp.MustCompile(`(?m)^age:[ \t]*(?:#.*)?\n([ \t]+)`)
	tomlAgeBlock    = regexp.MustCompile(`(?m)^\[age\][ \t]*(?:#.*)?\n`)
)

// SetRecipients returns data, the contents of the config file at path, changed to
// encrypt with tool to recipients. A new age block gets identity. The change is
// made in the text, to keep comments and layout, and then checked: it is an error
// when the file does not parse to exactly this change.
func SetRecipients(path string, data []byte, tool string, recipients []string, identity string) ([]byte, error) {
	want, err := parseData(path, data)
	if err != nil {
		return nil, err
	}
	old := want.Recipients(tool)
	text := string(data)
	isTOML := strings.EqualFold(filepath.Ext(path), ".toml")
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}

	added := slices.DeleteFunc(slices.Clone(recipients), func(r string) bool { return slices.Contains(old, r) })
	for _, r := range old {
		switch {
		case slices.Contains(recipients, r):
		case len(added) > 0:
			text, added = replaceKey(text, r, added[0]), added[1:]
		default:
			text = removeKey(text, r)
		}
	}
	hasBlock := tool == "age" && want.Age != nil || tool == "gpg" && want.GPG != nil
	if len(old) == 0 {
		text = addRecipients(text, tool, recipients, identity, hasBlock, isTOML)
	}

	switch other := map[string]bool{"age": want.GPG != nil, "gpg": want.Age != nil}[tool]; {
	case want.EncryptWith != "":
		text = encryptWithLine.ReplaceAllString(text, "${1}"+tool)
		want.EncryptWith = tool
	case other && len(old) == 0 && isTOML:
		// A key after a table would belong to that table.
		text = fmt.Sprintf("encrypt_with = %q\n", tool) + text
		want.EncryptWith = tool
	case other && len(old) == 0:
		text += "encrypt_with: " + tool + "\n"
		want.EncryptWith = tool
	}

	if tool == "gpg" {
		want.GPG = &GPGConfig{Recipients: recipients}
	} else {
		if want.Age == nil {
			want.Age = &AgeConfig{Identity: identity}
		}
		want.Age.Recipients = recipients
	}
	got, err := parseData(path, []byte(text))
	if err != nil || !reflect.DeepEqual(got, want) {
		return nil, fmt.Errorf("cannot change the recipients in %s without touching the rest of it: write age, gpg and their recipients in the plain form of the documentation, one key per line, and run this again", path)
	}
	return []byte(text), nil
}

// replaceKey replaces the first old that is not in a comment.
func replaceKey(text, old, key string) string {
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		if at := strings.Index(line, old); at >= 0 && !strings.Contains(line[:at], "#") {
			lines[i] = line[:at] + key + line[at+len(old):]
			break
		}
	}
	return strings.Join(lines, "")
}

// removeKey removes the line that holds only key, or key and the comma before it.
func removeKey(text, key string) string {
	key = `["']?` + regexp.QuoteMeta(key) + `["']?`
	if line := regexp.MustCompile(`(?m)^[ \t]*(?:-[ \t]*)?` + key + `,?[ \t]*(?:#.*)?\n`); line.MatchString(text) {
		return line.ReplaceAllString(text, "")
	}
	return regexp.MustCompile(`,\s*`+key).ReplaceAllString(text, "")
}

func addRecipients(text, tool string, recipients []string, identity string, hasBlock, isTOML bool) string {
	list := `["` + strings.Join(recipients, `", "`) + `"]`
	switch {
	case hasBlock && isTOML:
		return tomlAgeBlock.ReplaceAllString(text, "${0}recipients = "+list+"\n")
	case hasBlock:
		return yamlAgeBlock.ReplaceAllString(text, "${0}recipients: "+list+"\n${1}")
	case isTOML:
		text += "\n[" + tool + "]\n"
		if tool == "age" {
			text += fmt.Sprintf("identity = %q\n", identity)
		}
		return text + "recipients = " + list + "\n"
	}
	text += "\n" + tool + ":\n"
	if tool == "age" {
		text += fmt.Sprintf("  identity: %q\n", identity)
	}
	return text + "  recipients:\n    - " + strings.Join(recipients, "\n    - ") + "\n"
}
