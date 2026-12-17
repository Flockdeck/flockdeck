package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
	srv.Handle("lsp.status", api.Func(func(_ context.Context, c *api.Conn, q proto.CheckoutParams) (proto.LSPStatusResult, error) {
		if err := files.MayOpen(c, q); err != nil {
			return proto.LSPStatusResult{}, err
		}
		return m.Status(q, c.Role())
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
	srv.Handle("lsp.external", api.Func(func(_ context.Context, _ *api.Conn, q proto.LSPExternalParams) (proto.LSPExternalFile, error) {
		return m.External(q)
	}))
	srv.Handle("lsp.references", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPLocations, error) {
		return m.locations(ctx, q, "textDocument/references")
	}))
	srv.Handle("lsp.implementation", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPLocations, error) {
		return m.locations(ctx, q, "textDocument/implementation")
	}))
	srv.Handle("lsp.typeDefinition", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPLocations, error) {
		return m.locations(ctx, q, "textDocument/typeDefinition")
	}))
	srv.Handle("lsp.hierarchy", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPHierarchyParams) (proto.LSPHierarchy, error) {
		return m.Hierarchy(ctx, q)
	}))
	srv.Handle("lsp.codeActions", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPRangeParams) (proto.LSPActions, error) {
		return m.CodeActions(ctx, q)
	}))
	srv.Handle("lsp.completion", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPCompletion, error) {
		return m.Completion(ctx, q)
	}))
	srv.Handle("lsp.completionDoc", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPCompletionDocParams) (proto.LSPCompletionDoc, error) {
		return m.CompletionDoc(ctx, q)
	}))
	srv.Handle("lsp.rename", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPRenameParams) (proto.LSPAction, error) {
		return m.Rename(ctx, q)
	}))
	srv.Handle("lsp.willMove", api.Func(func(ctx context.Context, _ *api.Conn, q proto.MoveParams) (proto.LSPAction, error) {
		return m.WillMove(ctx, q)
	}))
	srv.Handle("lsp.moved", api.Func(func(ctx context.Context, _ *api.Conn, q proto.MoveParams) (proto.Empty, error) {
		return proto.Empty{}, m.Moved(ctx, q)
	}))
	srv.Handle("lsp.prepareRename", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPPrepareRename, error) {
		return m.PrepareRename(ctx, q)
	}))
	srv.Handle("lsp.signatureHelp", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPSignatureHelp, error) {
		return m.SignatureHelp(ctx, q)
	}))
	srv.Handle("lsp.inlayHints", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPRangeParams) (proto.LSPInlayHints, error) {
		return m.InlayHints(ctx, q)
	}))
	srv.Handle("lsp.format", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPFormatParams) (proto.LSPEdits, error) {
		return m.Format(ctx, q)
	}))
	srv.Handle("lsp.folds", api.Func(func(ctx context.Context, _ *api.Conn, q proto.PathParams) (proto.LSPFolds, error) {
		return m.Folds(ctx, q)
	}))
	srv.Handle("lsp.selectionRanges", api.Func(func(ctx context.Context, _ *api.Conn, q proto.LSPPositionParams) (proto.LSPSelectionRanges, error) {
		return m.SelectionRanges(ctx, q)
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

// Status is the checkout's servers, as role reads them, and the problems they
// last reported.
func (m *Manager) Status(q proto.CheckoutParams, role proto.Role) (proto.LSPStatusResult, error) {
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
		res.Servers = append(res.Servers, s.status().as(role))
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
	m.scan(ctx, s, m.opts.LookFirst)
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
	m     *Manager
	s     *server
	docs  map[string]string // the synced texts
	lines map[string][]string
	read  int
}

func (m *Manager) previews(s *server) *previews {
	v := &previews{m: m, s: s, docs: map[string]string{}, lines: map[string][]string{}}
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
		// A file outside the project, which External may then read.
		if filepath.IsAbs(p) {
			v.m.pointed.add(p)
		}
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
		offers := m.offered(s)
		if method == "textDocument/implementation" && !offers.implementation {
			return api.Errorf(proto.CodeUnavailable, "%s does not find implementations", s.lang.command)
		}
		if method == "textDocument/typeDefinition" && !offers.typeDefinition {
			return api.Errorf(proto.CodeUnavailable, "%s does not find type definitions", s.lang.command)
		}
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

type selectionRange struct {
	Range  proto.LSPRange  `json:"range"`
	Parent *selectionRange `json:"parent"`
}

func holds(outer, inner proto.LSPRange) bool {
	return !before(inner.Start, outer.Start) && !before(outer.End, inner.End)
}

// SelectionRanges are the pieces of code around a place, smallest first. A
// piece that does not hold the one before, or is the same, is passed over.
func (m *Manager) SelectionRanges(ctx context.Context, q proto.LSPPositionParams) (proto.LSPSelectionRanges, error) {
	res := proto.LSPSelectionRanges{Ranges: []proto.LSPRange{}}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		if !m.offered(s).selectionRange {
			return nil
		}
		args := s.file(p)
		args["positions"] = []proto.LSPPosition{q.LSPPosition}
		var out []selectionRange
		if err := c.call(ctx, "textDocument/selectionRange", args, &out); err != nil || len(out) == 0 {
			return err
		}
		for r := &out[0]; r != nil && len(res.Ranges) < proto.MaxSelectionRanges; r = r.Parent {
			if n := len(res.Ranges); n > 0 && (r.Range == res.Ranges[n-1] || !holds(r.Range, res.Ranges[n-1])) {
				continue
			}
			res.Ranges = append(res.Ranges, r.Range)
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
		if !open && !l.usedIn(dir) {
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
