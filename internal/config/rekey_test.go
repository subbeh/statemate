package config

import (
	"strings"
	"testing"
)

func TestSetRecipients(t *testing.T) {
	const fpr = "0123456789ABCDEF0123456789ABCDEF01234567"
	const block = `# my dotfiles
sources:   [a, b]   # odd spacing

age:
    identity: "~/key.txt"
    recipients:
        # laptop, was age1old
        - age1old  # mine
        - 'age1two'

variables: {x: 1}
`
	for _, tc := range []struct {
		name, path, in, tool string
		recipients           []string
		want                 string
	}{
		{"one of several", "mate.yaml", block, "age", []string{"age1new", "age1two"},
			strings.Replace(block, "- age1old", "- age1new", 1)},
		{"all of them", "mate.yaml", block, "age", []string{"age1new"},
			strings.Replace(strings.Replace(block, "- age1old", "- age1new", 1), "        - 'age1two'\n", "", 1)},
		{"flow list", "mate.yaml", "age: {recipients: [age1a, \"age1b\", age1c]} # x\n", "age", []string{"age1new"},
			"age: {recipients: [age1new]} # x\n"},
		{"no recipients yet", "mate.yaml", "age: # x\n  identity: k\n", "age", []string{"age1new"},
			"age: # x\n  recipients: [\"age1new\"]\n  identity: k\n"},
		{"age to gpg", "mate.yaml", block, "gpg", []string{fpr},
			block + "\ngpg:\n  recipients:\n    - " + fpr + "\nencrypt_with: gpg\n"},
		{"back to age", "mate.yaml", "encrypt_with: gpg # x\ngpg: {recipients: [" + fpr + "]}\nage: {recipients: [age1a]}\n", "age", []string{"age1new"},
			"encrypt_with: age # x\ngpg: {recipients: [" + fpr + "]}\nage: {recipients: [age1new]}\n"},
		{"toml", "mate.toml", "sources = [\"a\"]\n\n[age]\nrecipients = [\n  \"age1a\", # x\n  \"age1b\"\n]\n", "age", []string{"age1new"},
			"sources = [\"a\"]\n\n[age]\nrecipients = [\n  \"age1new\", # x\n]\n"},
		{"toml, age to gpg", "mate.toml", "# x\n[age]\nrecipients = [\"age1a\"]\n", "gpg", []string{fpr},
			"encrypt_with = \"gpg\"\n# x\n[age]\nrecipients = [\"age1a\"]\n\n[gpg]\nrecipients = [\"" + fpr + "\"]\n"},
		{"toml, first age key", "mate.toml", "[gpg]\nrecipients = [\"" + fpr + "\"]\n", "age", []string{"age1new"},
			"encrypt_with = \"age\"\n[gpg]\nrecipients = [\"" + fpr + "\"]\n\n[age]\nidentity = \"~/id\"\nrecipients = [\"age1new\"]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SetRecipients(tc.path, []byte(tc.in), tc.tool, tc.recipients, "~/id")
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}

	// The old key is also somewhere it must not be changed.
	if out, err := SetRecipients("mate.yaml", []byte("variables: {k: age1old}\nage: {recipients: [age1old]}\n"), "age", []string{"age1new"}, ""); err == nil {
		t.Errorf("want an error for a change it cannot make cleanly, got:\n%s", out)
	}
}
