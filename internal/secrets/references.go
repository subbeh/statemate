package secrets

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"text/template"

	"github.com/subbeh/statemate/internal/encrypt"
	tmpl "github.com/subbeh/statemate/internal/template"
	"github.com/subbeh/statemate/internal/util"
)

// References collects the secrets that templates ask for. It renders them with a
// lookup that only records, which resolves arguments that are variables too.
type References struct {
	Items []FetchItem
	// Skipped names each template that cannot be read or parsed, so that Items
	// lacks its secrets.
	Skipped []error

	ctx tmpl.Context
	enc *encrypt.AgeEncryptor
}

func NewReferences(ctx *tmpl.Context, enc *encrypt.AgeEncryptor) *References {
	r := &References{ctx: *ctx, enc: enc}
	r.ctx.SecretLookup = r.record
	return r
}

func (r *References) record(provider, item, typ, field string) (string, error) {
	key := CacheKey{Provider: provider, Item: item, Type: typ, Field: field}
	if !slices.ContainsFunc(r.Items, func(i FetchItem) bool { return i.Key == key }) {
		filename := ""
		if typ == "attachment" {
			filename = field
		}
		r.Items = append(r.Items, FetchItem{
			Key:      key,
			Item:     item,
			Type:     typ,
			Field:    field,
			Filename: filename,
		})
	}
	return "PLACEHOLDER", nil
}

// Skip notes once that something could not be searched. A nil err is ignored.
func (r *References) Skip(name string, err error) {
	if err == nil {
		return
	}
	err = fmt.Errorf("%s: %w", name, err)
	if !slices.ContainsFunc(r.Skipped, func(e error) bool { return e.Error() == err.Error() }) {
		r.Skipped = append(r.Skipped, err)
	}
}

// AddFile adds the secrets of the template at path, which may be encrypted.
func (r *References) AddFile(path string) {
	content, err := os.ReadFile(path)
	if err == nil && encrypt.IsAgeFile(content) {
		content, err = r.enc.Decrypt(content)
	}
	if err != nil {
		r.Skip(util.ShortenPath(path), err)
		return
	}
	r.Add(util.ShortenPath(path), string(content), nil)
}

// Add adds the secrets of a template that is not a file of its own, and returns
// it rendered with placeholders. files is what .Files holds in it.
func (r *References) Add(name, text string, files []string) []byte {
	ctx := r.ctx
	ctx.Files = files
	t, err := template.New("").Funcs(discoveryFuncMap(&ctx)).Parse(text)
	if err != nil {
		r.Skip(name, err)
		return nil
	}
	// A placeholder can make a template fail that works with the real value.
	var buf bytes.Buffer
	_ = t.Execute(&buf, &ctx)
	return buf.Bytes()
}

// discoveryFuncMap is the normal rendering function set with the side effects
// removed. It must stay a superset of what Render accepts: a template that fails
// to parse here is skipped entirely, so its secrets are never fetched.
func discoveryFuncMap(ctx *tmpl.Context) template.FuncMap {
	fm := tmpl.FuncMap(ctx)

	// Shelling out during discovery is a side effect, and its output is not
	// needed to find which secrets a template asks for.
	fm["cmd"] = func(cmd string) string { return "" }

	// Discovery renders with placeholder secrets, so anything that validates a
	// value would abort on them. Nothing here should stop the walk.
	fm["required"] = func(val any) (any, error) { return val, nil }
	fm["base64Decode"] = func(val string) (string, error) { return val, nil }

	return fm
}
