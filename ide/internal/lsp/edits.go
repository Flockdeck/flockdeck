package lsp

// Requests whose answers change the text: completion, code actions, rename
// and format.

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// fileEdits is an edit as edits to files of the checkout, or false for one that
// would make, move or delete a file or touch one outside.
func fileEdits(dir string, e *workspaceEdit) ([]proto.LSPFileEdit, bool) {
	byPath := map[string][]proto.LSPTextEdit{}
	add := func(uri string, edits []proto.LSPTextEdit) bool {
		p, ok := relative(dir, uri)
		if !ok || files.InGit(dir, p) {
			return false
		}
		byPath[p] = append(byPath[p], edits...)
		return true
	}
	for uri, edits := range e.Changes {
		if !add(uri, edits) {
			return nil, false
		}
	}
	for _, d := range e.DocumentChanges {
		if d.Kind != "" || !add(d.TextDocument.URI, d.Edits) {
			return nil, false
		}
	}
	out := []proto.LSPFileEdit{}
	for p, edits := range byPath {
		out = append(out, proto.LSPFileEdit{Path: p, Edits: edits})
	}
	slices.SortFunc(out, func(a, b proto.LSPFileEdit) int { return strings.Compare(a.Path, b.Path) })
	return out, len(out) > 0
}

type command struct {
	Command   string            `json:"command"`
	Arguments []json.RawMessage `json:"arguments"`
}

type codeAction struct {
	Title   string          `json:"title"`
	Kind    string          `json:"kind"`
	Edit    *workspaceEdit  `json:"edit"`
	Command json.RawMessage `json:"command"` // a name, or a command
	Data    json.RawMessage `json:"data"`
}

// carried is the edit inside typescript-language-server's own command for
// applying one. No command is ever run.
func carried(a codeAction, whole json.RawMessage) *workspaceEdit {
	var c command
	if json.Unmarshal(a.Command, &c) != nil {
		if json.Unmarshal(whole, &c) != nil {
			return nil
		}
	}
	if c.Command != "_typescript.applyWorkspaceEdit" || len(c.Arguments) == 0 {
		return nil
	}
	var e workspaceEdit
	if json.Unmarshal(c.Arguments[0], &e) != nil {
		return nil
	}
	return &e
}

func before(a, b proto.LSPPosition) bool {
	return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character
}

// actionKinds are the code actions asked for: fixes, refactorings and
// tidying, of which only those that are edits to files are passed on.
var actionKinds = []string{"quickfix", "refactor", "source.organizeImports"}

// CodeActions are the quick fixes and refactorings that only edit files.
func (m *Manager) CodeActions(ctx context.Context, q proto.LSPRangeParams) (proto.LSPActions, error) {
	res := proto.LSPActions{Actions: []proto.LSPAction{}}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		m.mu.Lock()
		diags := []rawDiagnostic{}
		for _, d := range s.diags[p] {
			if !before(d.Range.End, q.Range.Start) && !before(q.Range.End, d.Range.Start) {
				diags = append(diags, d)
			}
		}
		m.mu.Unlock()
		args := s.at(p, "range", q.Range)
		args["context"] = map[string]any{"diagnostics": diags, "only": actionKinds}
		var raw []json.RawMessage
		if err := c.call(ctx, "textDocument/codeAction", args, &raw); err != nil {
			return err
		}
		size := 0
		for _, whole := range raw {
			var a codeAction
			// A bare command has a string where an action has an object.
			_ = json.Unmarshal(whole, &a)
			edit := a.Edit
			if edit == nil {
				edit = carried(a, whole)
			}
			if edit == nil && len(a.Data) > 0 {
				var full codeAction
				if c.call(ctx, "codeAction/resolve", whole, &full) == nil {
					edit = full.Edit
				}
			}
			if edit == nil || a.Title == "" {
				continue
			}
			list, ok := fileEdits(s.dir, edit)
			if !ok {
				continue
			}
			action := proto.LSPAction{Title: cut(a.Title, 200), Kind: cut(a.Kind, 100), Files: list}
			b, err := json.Marshal(action)
			if err != nil || size+len(b) > maxResult {
				continue
			}
			size += len(b)
			if res.Actions = append(res.Actions, action); len(res.Actions) == maxActions {
				break
			}
		}
		return nil
	})
	return res, err
}

// The documentation passed on with completion items: so much of each, and
// so much in all.
const (
	maxCompletionDoc  = 1000
	maxCompletionDocs = 64 << 10
)

type completionItem struct {
	Label         string          `json:"label"`
	Detail        string          `json:"detail"`
	Documentation json.RawMessage `json:"documentation"`
	InsertText    string          `json:"insertText"`
	// 2 is a snippet, which was not asked for.
	InsertTextFormat int `json:"insertTextFormat"`
	TextEdit         *struct {
		Range   *proto.LSPRange `json:"range"`
		Insert  *proto.LSPRange `json:"insert"` // an InsertReplaceEdit
		NewText string          `json:"newText"`
	} `json:"textEdit"`
}

// Completion is what the server says can be written at a place: labels and
// the text each writes, kept to the place's line.
func (m *Manager) Completion(ctx context.Context, q proto.LSPPositionParams) (proto.LSPCompletion, error) {
	res := proto.LSPCompletion{Items: []proto.LSPCompletionItem{}}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		var raw json.RawMessage
		if err := c.call(ctx, "textDocument/completion", s.at(p, "position", q.LSPPosition), &raw); err != nil {
			return err
		}
		var list struct {
			Incomplete bool              `json:"isIncomplete"`
			Items      []json.RawMessage `json:"items"`
		}
		if json.Unmarshal(raw, &list.Items) != nil {
			_ = json.Unmarshal(raw, &list)
		}
		res.Incomplete = list.Incomplete
		resolves := m.offered(s).resolveCompletion
		var kept []json.RawMessage
		size, docs := 0, 0
		for _, rawItem := range list.Items {
			var it completionItem
			if json.Unmarshal(rawItem, &it) != nil || it.Label == "" || it.InsertTextFormat == 2 {
				continue
			}
			item := proto.LSPCompletionItem{Label: cut(it.Label, 200), Detail: cut(it.Detail, 200), Text: it.Label}
			if it.InsertText != "" {
				item.Text = it.InsertText
			}
			if e := it.TextEdit; e != nil {
				r := e.Range
				if r == nil {
					r = e.Insert
				}
				// An edit off the place's line, or after it, is not one to make
				// as the user types.
				if r == nil || r.Start.Line != q.Line || r.End.Line != q.Line || r.Start.Character > q.Character {
					continue
				}
				item.Edit = &proto.LSPTextEdit{Range: *r, NewText: e.NewText}
				item.Text = e.NewText
			}
			if strings.ContainsAny(item.Text, "\r\n") || len(item.Text) > 1000 {
				continue
			}
			if size += len(item.Label) + len(item.Detail) + 2*len(item.Text) + 120; size > maxResult || len(res.Items) == proto.MaxCompletions {
				res.Incomplete = true
				break
			}
			// The documentation goes with the first items, up to its own budget,
			// so that it never leaves out an item.
			if doc := cut(hoverText(it.Documentation), maxCompletionDoc); doc != "" && docs+len(doc) <= maxCompletionDocs {
				item.Doc = doc
				docs += len(doc)
			}
			// The rest the server can document later, when one is chosen.
			if item.Doc == "" && resolves && len(rawItem) <= maxResolvable {
				kept = append(kept, rawItem)
				item.Resolve = len(kept)
			}
			res.Items = append(res.Items, item)
		}
		m.mu.Lock()
		s.completions.items = kept
		s.completions.list++
		res.List = s.completions.list
		m.mu.Unlock()
		return nil
	})
	return res, err
}

// maxResolvable is the largest completion item kept to be resolved later.
const maxResolvable = 16 << 10

// CompletionDoc is the documentation of an item of the last completion list,
// asked of the server when the item is chosen. An item of an older list has
// none: the client has moved on from it.
func (m *Manager) CompletionDoc(ctx context.Context, q proto.LSPCompletionDocParams) (proto.LSPCompletionDoc, error) {
	var res proto.LSPCompletionDoc
	s, _, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	m.mu.Lock()
	var item json.RawMessage
	if q.List == s.completions.list && q.Item >= 1 && q.Item <= len(s.completions.items) {
		item = s.completions.items[q.Item-1]
	}
	m.mu.Unlock()
	if item == nil {
		return res, nil
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		var full completionItem
		if err := c.call(ctx, "completionItem/resolve", item, &full); err != nil {
			return err
		}
		res = proto.LSPCompletionDoc{Doc: cut(hoverText(full.Documentation), maxCompletionDoc), Detail: cut(full.Detail, 200)}
		return nil
	})
	return res, err
}

// Rename is the edits that give the symbol at a place a new name, made by the
// client like a quick fix. One that would make, move or delete a file, or
// change one outside the checkout, is refused whole.
func (m *Manager) Rename(ctx context.Context, q proto.LSPRenameParams) (proto.LSPAction, error) {
	res := proto.LSPAction{Files: []proto.LSPFileEdit{}}
	name := strings.TrimSpace(q.NewName)
	if name == "" || len(name) > 200 || strings.ContainsAny(name, "\r\n") {
		return res, api.Errorf(proto.CodeInvalid, "a new name is 1 to 200 bytes on one line")
	}
	s, p, err := m.document(q.PathParams)
	if err != nil {
		return res, err
	}
	if s == nil {
		return res, api.Errorf(proto.CodeInvalid, "no language server reads this file")
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		args := s.at(p, "position", q.LSPPosition)
		args["newName"] = name
		var edit *workspaceEdit
		if err := c.call(ctx, "textDocument/rename", args, &edit); err != nil {
			return err
		}
		if edit == nil {
			return api.Errorf(proto.CodeNotFound, "there is nothing here to rename")
		}
		list, ok := fileEdits(s.dir, edit)
		if !ok {
			return api.Errorf(proto.CodeInvalid, "the rename would change files outside the checkout, or make, move or delete one")
		}
		res = proto.LSPAction{Title: cut("Rename to "+name, 200), Files: list}
		if b, err := json.Marshal(res); err != nil || len(b) > maxResult {
			return api.Errorf(proto.CodeTooLarge, "the rename changes too much to make here")
		}
		return nil
	})
	return res, err
}

// lend is how the text of a file of s, as the client has it or else as it is
// on disk, is opened in a formatter's server and closed again.
func (m *Manager) lend(s *server, p string) (func(*rpc) func(), error) {
	m.mu.Lock()
	d := s.docs[p]
	text := ""
	if d != nil {
		text = d.text
	}
	m.mu.Unlock()
	if d == nil {
		data, _, err := files.Read(s.dir, p)
		if err != nil {
			return nil, err
		}
		text = string(data)
	}
	return func(c *rpc) func() {
		uri := s.uri(p)
		c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
			"uri": uri, "languageId": s.lang.id(p), "version": 1, "text": text,
		}})
		return func() { c.notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": uri}}) }
	}, nil
}

// Format is the edits that format a file, or a range of it, for the client to
// make in its buffer like a rename. Python is formatted by ruff.
func (m *Manager) Format(ctx context.Context, q proto.LSPFormatParams) (proto.LSPEdits, error) {
	res := proto.LSPEdits{Edits: []proto.LSPTextEdit{}}
	if q.TabSize < 1 || q.TabSize > 16 {
		return res, api.Errorf(proto.CodeInvalid, "the tab size is 1 to 16")
	}
	if q.Range != nil && before(q.Range.End, q.Range.Start) {
		return res, api.Errorf(proto.CodeInvalid, "the range ends before it starts")
	}
	s, p, err := m.document(q.PathParams)
	if err != nil {
		return res, err
	}
	if s == nil {
		return res, api.Errorf(proto.CodeInvalid, "no language server reads this file")
	}
	var lend func(*rpc) (done func())
	if f := s.lang.formatter; f != nil {
		if lend, err = m.lend(s, p); err != nil {
			return res, err
		}
		if s, err = m.server(q.CheckoutParams, f); err != nil {
			return res, err
		}
		m.formatting.Lock()
		defer m.formatting.Unlock()
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		if lend != nil {
			defer lend(c)()
		}
		offers := m.offered(s)
		args := s.at(p, "options", map[string]any{"tabSize": q.TabSize, "insertSpaces": q.InsertSpaces})
		method := "textDocument/formatting"
		switch {
		case q.Range != nil && offers.rangeFormatting:
			method = "textDocument/rangeFormatting"
			args["range"] = *q.Range
		case q.Range != nil && offers.formatting:
			return api.Errorf(proto.CodeUnavailable, "%s formats whole files only. Clear the selection to format the file", s.lang.command)
		case !offers.formatting:
			return api.Errorf(proto.CodeUnavailable, "%s does not format code", s.lang.command)
		}
		var edits []proto.LSPTextEdit
		if err := c.call(ctx, method, args, &edits); err != nil {
			return err
		}
		if edits != nil {
			res.Edits = edits
		}
		if b, err := json.Marshal(res); err != nil || len(b) > maxResult {
			return api.Errorf(proto.CodeTooLarge, "the formatting changes too much to make here")
		}
		return nil
	})
	return res, err
}
