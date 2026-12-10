package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

const (
	maxLocations = 200
	maxActions   = 20
	askTimeout   = 20 * time.Second
	// A search is asked as the user types, so it gives up sooner.
	searchTimeout = 10 * time.Second
	maxResult     = 800 << 10 // keeps an answer inside one control message
)

// Register adds the lsp methods to srv. All but lsp.status can start a
// program, so a device that can only watch may not call them.
func Register(srv *api.Server, m *Manager) {
	srv.Handle("lsp.status", api.Func(func(_ context.Context, _ *api.Conn, q proto.CheckoutParams) (proto.LSPStatusResult, error) {
		return m.Status(q)
	}))
	// In order with each other, so an older text never replaces a newer one.
	srv.HandleOrdered("lsp.sync", api.Func(func(_ context.Context, c *api.Conn, q proto.LSPSyncParams) (proto.LSPSyncResult, error) {
		return m.Sync(c, q)
	}))
	srv.HandleOrdered("lsp.close", api.Func(func(_ context.Context, c *api.Conn, q proto.PathParams) (proto.Empty, error) {
		return proto.Empty{}, m.CloseDoc(c, q)
	}))
	srv.Handle("lsp.hover", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPHover, error) {
		return m.Hover(ctx, q)
	}))
	srv.Handle("lsp.definition", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPLocations, error) {
		return m.locations(ctx, q, "textDocument/definition")
	}))
	srv.Handle("lsp.references", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPLocations, error) {
		return m.locations(ctx, q, "textDocument/references")
	}))
	srv.Handle("lsp.codeActions", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPRangeParams) (proto.LSPActions, error) {
		return m.CodeActions(ctx, q)
	}))
	srv.Handle("lsp.completion", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPCompletion, error) {
		return m.Completion(ctx, q)
	}))
	srv.Handle("lsp.rename", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPRenameParams) (proto.LSPAction, error) {
		return m.Rename(ctx, q)
	}))
	srv.Handle("lsp.format", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPFormatParams) (proto.LSPEdits, error) {
		return m.Format(ctx, q)
	}))
	srv.Handle("lsp.folds", api.Func(func(ctx context.Context, _ *api.Conn, q proto.PathParams) (proto.LSPFolds, error) {
		return m.Folds(ctx, q)
	}))
	srv.Handle("lsp.symbols", api.Func(func(ctx context.Context, _ *api.Conn, q proto.PathParams) (proto.LSPDocumentSymbols, error) {
		return m.Symbols(ctx, q)
	}))
	srv.Handle("lsp.workspaceSymbols", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPWorkspaceSymbolsParams) (proto.LSPWorkspaceSymbols, error) {
		return m.WorkspaceSymbols(ctx, q)
	}))
	srv.Handle("lsp.restart", api.Func(func(_ context.Context, _ *api.Conn, q proto.LSPRestartParams) (proto.Empty, error) {
		return proto.Empty{}, m.Restart(q)
	}))
}

// Status is the checkout's servers and the problems they last reported.
func (m *Manager) Status(q proto.CheckoutParams) (proto.LSPStatusResult, error) {
	res := proto.LSPStatusResult{Servers: []proto.LSPServer{}, Files: []proto.LSPFileDiagnostics{}}
	dir, err := m.opts.Resolve(q)
	if err != nil {
		return res, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	size := 0
	for k, s := range m.servers {
		if k.project != q.ProjectID || k.checkout != dir {
			continue
		}
		res.Servers = append(res.Servers, s.status())
		for p, d := range s.diags {
			f := s.fileDiagnostics(p, d)
			b, err := json.Marshal(f)
			if err != nil || size+len(b) > maxResult {
				continue
			}
			size += len(b)
			res.Files = append(res.Files, f)
		}
	}
	slices.SortFunc(res.Servers, func(a, b proto.LSPServer) int { return strings.Compare(a.Language, b.Language) })
	return res, nil
}

// document is the server for a path the client names, or nil for a file no
// server reads.
func (m *Manager) document(q proto.PathParams) (*server, string, error) {
	l := languageOf(q.Path)
	if l == nil {
		return nil, "", nil
	}
	s, err := m.server(q.CheckoutParams, l)
	if err != nil {
		return nil, "", err
	}
	p := path.Clean(q.Path)
	// Refuses a path that leaves the checkout, and one that is not a file.
	if _, err := files.Size(s.dir, p); err != nil {
		return nil, "", err
	}
	if files.InGit(s.dir, p) {
		return nil, "", api.Errorf(proto.CodeInvalid, "code intelligence does not work inside .git")
	}
	return s, onDisk(s.dir, p), nil
}

// Sync opens a file for c, or replaces its text.
func (m *Manager) Sync(c *api.Conn, q proto.LSPSyncParams) (proto.LSPSyncResult, error) {
	res := proto.LSPSyncResult{Server: proto.LSPServer{CheckoutParams: q.CheckoutParams}}
	if len(q.Text) > proto.MaxLSPText {
		return res, api.Errorf(proto.CodeTooLarge, "the file is too large for code intelligence")
	}
	if !utf8.ValidString(q.Text) {
		return res, api.Errorf(proto.CodeInvalid, "the file is not text")
	}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := s.docs[p]
	switch {
	case d == nil:
		if len(s.docs) >= maxDocs {
			return res, api.Errorf(proto.CodeUnavailable, "too many files are open for code intelligence")
		}
		d = &doc{text: q.Text, version: 1, owners: map[*api.Conn]bool{}}
		s.docs[p] = d
		if s.state == proto.LSPRunning {
			s.didOpen(p, d)
		}
	case d.text != q.Text:
		d.text = q.Text
		d.version++
		if s.state == proto.LSPRunning {
			s.run.rpc.notify("textDocument/didChange", map[string]any{
				"textDocument":   map[string]any{"uri": s.uri(p), "version": d.version},
				"contentChanges": []any{map[string]any{"text": d.text}},
			})
		}
	}
	d.owners[c] = true
	if !m.conns[c] {
		m.conns[c] = true
		context.AfterFunc(c.Context(), func() { m.gone(c) })
	}
	m.ensure(s)
	res.Server = s.status()
	return res, nil
}

// drop takes c off a document, and closes it when nobody has it. The caller
// holds Manager.mu.
func (s *server) drop(c *api.Conn, p string) {
	d := s.docs[p]
	if d == nil {
		return
	}
	delete(d.owners, c)
	if len(d.owners) > 0 {
		return
	}
	delete(s.docs, p)
	if s.state == proto.LSPRunning {
		s.run.rpc.notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": s.uri(p)}})
	}
}

// CloseDoc says c has closed a file. The file may be gone by now.
func (m *Manager) CloseDoc(c *api.Conn, q proto.PathParams) error {
	l := languageOf(q.Path)
	if l == nil {
		return nil
	}
	s, err := m.server(q.CheckoutParams, l)
	if err != nil {
		return err
	}
	p := onDisk(s.dir, path.Clean(q.Path))
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.docs[p] == nil && caseless {
		// Gone from the disk, or renamed in case only, since it was opened.
		for open := range s.docs {
			if strings.EqualFold(open, p) && s.docs[open].owners[c] {
				p = open
				break
			}
		}
	}
	s.drop(c, p)
	return nil
}

func (m *Manager) gone(c *api.Conn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.conns, c)
	for _, s := range m.servers {
		for p, d := range s.docs {
			if d.owners[c] {
				s.drop(c, p)
			}
		}
	}
}

// Restart starts a server again, also one that failed.
func (m *Manager) Restart(q proto.LSPRestartParams) error {
	l := languageNamed(q.Language)
	if l == nil {
		return api.Errorf(proto.CodeInvalid, "there is no server for that language")
	}
	s, err := m.server(q.CheckoutParams, l)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.giveUp(s, proto.LSPStopped, "")
	s.state, s.crashes = proto.LSPStopped, 0
	m.ensure(s)
	return nil
}

// ask starts s if need be, waits for it and runs f against it.
func (m *Manager) ask(ctx context.Context, s *server, f func(context.Context, *rpc) error) error {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	unavailable := func(why string) error { return api.Errorf(proto.CodeUnavailable, "%s", why) }
	var run *proc
	for run == nil {
		m.mu.Lock()
		m.ensure(s)
		state, ready, why := s.state, s.ready, s.message
		if state == proto.LSPRunning {
			run = s.run
			s.busy++
		}
		m.mu.Unlock()
		switch state {
		case proto.LSPRunning:
		case proto.LSPStarting:
			select {
			case <-ready:
			case <-ctx.Done():
				return unavailable(s.lang.command + " is still starting; try again shortly")
			}
		default:
			if why == "" {
				why = s.lang.command + " is not running"
			}
			return unavailable(why)
		}
	}
	defer func() {
		m.mu.Lock()
		s.busy--
		s.used = time.Now()
		m.mu.Unlock()
	}()
	m.scan(ctx, s, 2*time.Second)
	err := f(ctx, run.rpc)
	var refused *rpcError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errGone):
		return unavailable(s.lang.command + " stopped while answering")
	case errors.Is(err, context.DeadlineExceeded):
		return unavailable(s.lang.command + " did not answer in time")
	case errors.As(err, &refused):
		return unavailable(s.lang.command + ": " + cut(refused.Message, 300))
	}
	return err
}

func (s *server) at(p, name string, value any) map[string]any {
	args := s.file(p)
	args[name] = value
	return args
}

func (s *server) file(p string) map[string]any {
	return map[string]any{"textDocument": map[string]any{"uri": s.uri(p)}}
}

// offered is what s said it can do when it started. The caller is inside ask.
func (m *Manager) offered(s *server) capabilities {
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.offers
}

// Hover is what is known about a place.
func (m *Manager) Hover(ctx context.Context, q proto.LSPPositionParams) (proto.LSPHover, error) {
	var res proto.LSPHover
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		var out *struct {
			Contents json.RawMessage `json:"contents"`
			Range    *proto.LSPRange `json:"range"`
		}
		if err := c.call(ctx, "textDocument/hover", s.at(p, "position", q.LSPPosition), &out); err != nil || out == nil {
			return err
		}
		res = proto.LSPHover{Text: cut(hoverText(out.Contents), maxHover), Range: out.Range}
		return nil
	})
	return res, err
}

const (
	maxHover       = 8000     // bytes of hover text passed on
	maxPreviewRead = 16 << 20 // bytes of files read for one answer's previews
)

// previews reads the lines that locations point at, each file once.
type previews struct {
	s     *server
	docs  map[string]string // the synced texts
	lines map[string][]string
	read  int
}

func (m *Manager) previews(s *server) *previews {
	v := &previews{s: s, docs: map[string]string{}, lines: map[string][]string{}}
	m.mu.Lock()
	defer m.mu.Unlock()
	for p, d := range s.docs {
		v.docs[p] = d.text
	}
	return v
}

func (v *previews) location(uri string, r proto.LSPRange) proto.LSPLocation {
	p, ok := relative(v.s.dir, uri)
	out := proto.LSPLocation{Path: p, External: !ok, Range: r}
	if !ok {
		return out
	}
	lines, seen := v.lines[p]
	if !seen {
		text, open := v.docs[p]
		if !open && v.read < maxPreviewRead {
			if data, _, err := files.Read(v.s.dir, p); err == nil {
				text = string(data)
				v.read += len(data)
			}
		}
		lines = strings.Split(text, "\n")
		v.lines[p] = lines
	}
	if n := r.Start.Line; n >= 0 && n < len(lines) {
		out.Preview = cut(strings.TrimSpace(lines[n]), 200)
	}
	return out
}

func (m *Manager) locations(ctx context.Context, q proto.LSPPositionParams, method string) (proto.LSPLocations, error) {
	res := proto.LSPLocations{Locations: []proto.LSPLocation{}}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		args := s.at(p, "position", q.LSPPosition)
		if method == "textDocument/references" {
			args["context"] = map[string]any{"includeDeclaration": false}
		}
		var raw json.RawMessage
		if err := c.call(ctx, method, args, &raw); err != nil {
			return err
		}
		var list []location
		if json.Unmarshal(raw, &list) != nil {
			var one location
			if json.Unmarshal(raw, &one) == nil && one.URI != "" {
				list = []location{one}
			}
		}
		v := m.previews(s)
		size := 0
		for _, l := range list {
			if l.URI == "" {
				l.URI, l.Range = l.TargetURI, l.TargetRange
			}
			at := v.location(l.URI, l.Range)
			size += len(at.Path) + len(at.Preview) + 150
			if len(res.Locations) == maxLocations || size > maxResult {
				res.Truncated = true
				break
			}
			res.Locations = append(res.Locations, at)
		}
		return nil
	})
	return res, err
}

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

// CodeActions are the quick fixes that only edit files.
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
		args["context"] = map[string]any{"diagnostics": diags, "only": []string{"quickfix"}}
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
			action := proto.LSPAction{Title: cut(a.Title, 200), Files: list}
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

type completionItem struct {
	Label      string `json:"label"`
	Detail     string `json:"detail"`
	InsertText string `json:"insertText"`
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
			Incomplete bool             `json:"isIncomplete"`
			Items      []completionItem `json:"items"`
		}
		if json.Unmarshal(raw, &list.Items) != nil {
			_ = json.Unmarshal(raw, &list)
		}
		res.Incomplete = list.Incomplete
		size := 0
		for _, it := range list.Items {
			if it.Label == "" || it.InsertTextFormat == 2 {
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
			res.Items = append(res.Items, item)
		}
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

// Format is the edits that format a file, or a range of it, for the client to
// make in its buffer like a rename.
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
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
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

// Folds are the stretches of lines a file's server says can be folded. A
// server that does not say has none, and the editor folds by the syntax.
func (m *Manager) Folds(ctx context.Context, q proto.PathParams) (proto.LSPFolds, error) {
	res := proto.LSPFolds{Folds: []proto.LSPFold{}}
	s, p, err := m.document(q)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		if !m.offered(s).folding {
			return nil
		}
		var out []proto.LSPFold
		if err := c.call(ctx, "textDocument/foldingRange", s.file(p), &out); err != nil {
			return err
		}
		for _, f := range out {
			if f.StartLine >= 0 && f.EndLine > f.StartLine && len(res.Folds) < proto.MaxFolds {
				res.Folds = append(res.Folds, f)
			}
		}
		return nil
	})
	return res, err
}

// docSymbol is a DocumentSymbol, or a SymbolInformation from a server that
// gives a list: one with a location and no ranges or children.
type docSymbol struct {
	Name      string          `json:"name"`
	Kind      int             `json:"kind"`
	Detail    string          `json:"detail"`
	Range     *proto.LSPRange `json:"range"`
	Selection *proto.LSPRange `json:"selectionRange"`
	Children  []docSymbol     `json:"children"`
	Location  *location       `json:"location"`
}

func kindName(k int) string {
	if k > 0 && k < len(symbolKinds) {
		return symbolKinds[k]
	}
	return ""
}

// outline turns a server's symbols into the file's structure, leaving out
// nameless ones and stopping at proto.MaxDocumentSymbols or the size cap.
type outline struct {
	count, size int
	truncated   bool
}

func (o *outline) add(list []docSymbol) []proto.LSPDocumentSymbol {
	out := []proto.LSPDocumentSymbol{}
	for _, d := range list {
		if d.Name == "" || d.Range == nil {
			continue
		}
		if o.count == proto.MaxDocumentSymbols || o.size > maxResult {
			o.truncated = true
			break
		}
		sel := *d.Range
		if d.Selection != nil {
			sel = *d.Selection
		}
		x := proto.LSPDocumentSymbol{Name: cut(d.Name, 200), Kind: kindName(d.Kind), Detail: cut(d.Detail, 200), Range: *d.Range, Selection: sel}
		o.count++
		// As sent: JSON writes <, > and & and control characters as six
		// bytes each, so the raw lengths could be a sixth of the answer.
		b, _ := json.Marshal(x)
		o.size += len(b)
		if len(d.Children) > 0 {
			x.Children = o.add(d.Children)
			if len(x.Children) == 0 {
				x.Children = nil
			}
		}
		out = append(out, x)
	}
	return out
}

// Symbols is a file's structure as its server sees it: what it defines, each
// with what is inside it. A server that does not say gives none.
func (m *Manager) Symbols(ctx context.Context, q proto.PathParams) (proto.LSPDocumentSymbols, error) {
	res := proto.LSPDocumentSymbols{Symbols: []proto.LSPDocumentSymbol{}}
	s, p, err := m.document(q)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		if !m.offered(s).symbols {
			return nil
		}
		var raw []docSymbol
		if err := c.call(ctx, "textDocument/documentSymbol", s.file(p), &raw); err != nil {
			return err
		}
		// A list names its file in each location; a symbol of another file
		// is not this file's structure.
		for i, d := range raw {
			if d.Location == nil {
				continue
			}
			if at, ok := relative(s.dir, d.Location.URI); !ok || at != p {
				raw[i].Range = nil
				continue
			}
			raw[i].Range = &d.Location.Range
		}
		var o outline
		res.Symbols = o.add(raw)
		res.Truncated = o.truncated
		return nil
	})
	return res, err
}

// searched is the servers a symbol search asks: those of the languages the
// checkout's root shows it holds, and any that already has a file open.
func (m *Manager) searched(q proto.CheckoutParams) ([]*server, error) {
	dir, err := m.opts.Resolve(q)
	if err != nil {
		return nil, err
	}
	out := []*server{}
	for _, l := range languages {
		m.mu.Lock()
		s := m.servers[key{q.ProjectID, dir, l.name}]
		open := s != nil && (len(s.docs) > 0 || s.run != nil)
		m.mu.Unlock()
		marked := slices.ContainsFunc(l.markers, func(f string) bool { _, err := files.Size(dir, f); return err == nil })
		if !open && !marked {
			continue
		}
		if s, err = m.server(q, l); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// WorkspaceSymbols searches the checkout's symbols by name, giving at most
// q.Limit and taking at most searchTimeout over all the servers. A server that
// cannot answer is left out; its error is returned only when none can.
func (m *Manager) WorkspaceSymbols(ctx context.Context, q proto.LSPWorkspaceSymbolsParams) (proto.LSPWorkspaceSymbols, error) {
	res := proto.LSPWorkspaceSymbols{Symbols: []proto.LSPSymbol{}}
	query := strings.TrimSpace(q.Query)
	if query == "" || len(query) > 200 {
		return res, nil
	}
	limit := q.Limit
	if limit < 0 || limit > proto.MaxWorkspaceSymbols {
		return res, api.Errorf(proto.CodeInvalid, "the limit is 1 to %d", proto.MaxWorkspaceSymbols)
	}
	if limit == 0 {
		limit = proto.MaxWorkspaceSymbols
	}
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	list, err := m.searched(q.CheckoutParams)
	if err != nil {
		return res, err
	}
	var failed error
	answered := 0
	size := 0
	for _, s := range list {
		err := m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
			var out []struct {
				Name      string   `json:"name"`
				Kind      int      `json:"kind"`
				Container string   `json:"containerName"`
				Location  location `json:"location"`
			}
			if err := c.call(ctx, "workspace/symbol", map[string]any{"query": query}, &out); err != nil {
				return err
			}
			v := m.previews(s)
			for _, o := range out {
				// What is outside the checkout cannot be opened.
				if _, ok := relative(s.dir, o.Location.URI); !ok {
					continue
				}
				x := proto.LSPSymbol{Name: cut(o.Name, 200), Kind: kindName(o.Kind), Container: cut(o.Container, 200), Location: v.location(o.Location.URI, o.Location.Range)}
				size += len(x.Name) + len(x.Container) + len(x.Location.Path) + len(x.Location.Preview) + 200
				if len(res.Symbols) >= limit || size > maxResult {
					res.Truncated = true
					break
				}
				res.Symbols = append(res.Symbols, x)
			}
			return nil
		})
		if err != nil {
			failed = err
		} else {
			answered++
		}
	}
	if answered > 0 {
		failed = nil
	}
	return res, failed
}
