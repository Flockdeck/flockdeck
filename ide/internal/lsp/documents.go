package lsp

// The documents a client has open with a language server.

import (
	"context"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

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
	res.Server = s.status().as(c.Role())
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
