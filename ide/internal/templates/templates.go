// Package templates keeps the person's live templates in templates.json on
// the host. A repository never adds one, so opening a project changes
// nothing the editor writes.
package templates

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Store keeps the templates.
type Store interface {
	// Load reads them. A damaged store is set aside and read as empty, and
	// aside says where it went.
	Load() (list []proto.LiveTemplate, aside string, err error)
	Save([]proto.LiveTemplate) error
}

// File is a Store in one JSON file.
type File string

func (f File) Load() ([]proto.LiveTemplate, string, error) {
	var list []proto.LiveTemplate
	_, aside, err := statefile.Recover(string(f), &list)
	return list, aside, err
}

func (f File) Save(list []proto.LiveTemplate) error { return statefile.Save(string(f), list) }

// Book holds the templates.
type Book struct {
	store Store

	mu         sync.Mutex
	list       []proto.LiveTemplate
	unreadable string
}

// Open reads the templates store keeps.
func Open(store Store) (*Book, error) {
	list, aside, err := store.Load()
	if err != nil {
		return nil, err
	}
	return &Book{store: store, list: sound(list), unreadable: aside}, nil
}

// sound is the templates of list that Set would keep, up to the limit: the
// file can be changed by hand or by another program.
func sound(list []proto.LiveTemplate) []proto.LiveTemplate {
	var out []proto.LiveTemplate
	seen := map[[2]string]bool{}
	for _, t := range list {
		k := [2]string{t.Language, t.Abbr}
		if len(out) == proto.MaxTemplates || seen[k] || check(t) != nil {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	return out
}

// List is the templates, and where a damaged file went if not yet told.
func (b *Book) List() proto.LiveTemplates {
	b.mu.Lock()
	defer b.mu.Unlock()
	return proto.LiveTemplates{Templates: append([]proto.LiveTemplate{}, b.list...), Unreadable: b.unreadable}
}

// Set replaces the templates with list, once each is checked.
func (b *Book) Set(list []proto.LiveTemplate) error {
	if len(list) > proto.MaxTemplates {
		return api.Errorf(proto.CodeTooLarge, "keep at most %d templates", proto.MaxTemplates)
	}
	seen := map[[2]string]bool{}
	for _, t := range list {
		if err := check(t); err != nil {
			return err
		}
		k := [2]string{t.Language, t.Abbr}
		if seen[k] {
			return api.Errorf(proto.CodeInvalid, "two templates are %s for the same language", t.Abbr)
		}
		seen[k] = true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.store.Save(list); err != nil {
		return err
	}
	b.list, b.unreadable = slices.Clone(list), ""
	return nil
}

var abbr = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func check(t proto.LiveTemplate) error {
	switch {
	case !abbr.MatchString(t.Abbr) || len(t.Abbr) > proto.MaxTemplateAbbr:
		return api.Errorf(proto.CodeInvalid, "an abbreviation is a letter or _, then letters, digits or _, at most %d", proto.MaxTemplateAbbr)
	case !slices.Contains([]string{"", proto.TemplateGo, proto.TemplateTypeScript, proto.TemplatePython}, t.Language):
		return api.Errorf(proto.CodeInvalid, "a template is for Go, TypeScript, Python or every language")
	case strings.TrimSpace(t.Body) == "":
		return api.Errorf(proto.CodeInvalid, "%s writes nothing", t.Abbr)
	case len(t.Body) > proto.MaxTemplateBody:
		return api.Errorf(proto.CodeTooLarge, "a template is at most %d bytes", proto.MaxTemplateBody)
	case len(t.Description) > proto.MaxTemplateDescription:
		return api.Errorf(proto.CodeTooLarge, "a description is at most %d bytes", proto.MaxTemplateDescription)
	case !text(t.Body, true) || !text(t.Description, false):
		return api.Errorf(proto.CodeInvalid, "a template is plain text, without control characters")
	}
	return nil
}

// text is valid UTF-8 without control or format characters, but tabs and,
// where lines allows, line ends. Format characters include the bidirectional
// ones, which would put text in code that reads otherwise than it runs.
func text(s string, lines bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == '\t' || (lines && r == '\n') {
			continue
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return false
		}
	}
	return true
}

// Register serves the templates methods. templates.changed says only that
// they changed, so a Watch connection learns nothing of them.
func Register(srv *api.Server, b *Book, broadcast func(event string, data any)) {
	srv.Handle("templates.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.LiveTemplates, error) {
		return b.List(), nil
	}))
	srv.Handle("templates.set", api.Func(func(_ context.Context, _ *api.Conn, p proto.LiveTemplates) (proto.LiveTemplates, error) {
		if err := b.Set(p.Templates); err != nil {
			return proto.LiveTemplates{}, err
		}
		broadcast("templates.changed", proto.Empty{})
		return b.List(), nil
	}))
}
