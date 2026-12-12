package lsp

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// maxPointed is how many files outside the project are remembered as ones a
// server pointed to. The set starts again once it is full.
const maxPointed = 500

// pointed is the files outside every project that a language server named
// as a definition or a reference, the only ones External reads: a standard
// library's source, or a dependency's in the module cache.
type pointed struct {
	mu    sync.Mutex
	paths map[string]bool
}

func (p *pointed) add(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paths == nil || len(p.paths) >= maxPointed {
		p.paths = map[string]bool{}
	}
	p.paths[filepath.Clean(path)] = true
}

func (p *pointed) has(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paths[filepath.Clean(path)]
}

// External reads a file outside the project that a language server pointed
// to, so that it can be shown read only.
func (m *Manager) External(q proto.LSPExternalParams) (proto.LSPExternalFile, error) {
	var res proto.LSPExternalFile
	if !filepath.IsAbs(q.Path) || !m.pointed.has(q.Path) {
		return res, api.Errorf(proto.CodeForbidden, "only a file a language server pointed to can be shown")
	}
	info, err := os.Stat(q.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return res, api.Errorf(proto.CodeNotFound, "the file is no longer there")
	case err != nil:
		return res, err
	case !info.Mode().IsRegular():
		return res, api.Errorf(proto.CodeInvalid, "it is not a file")
	case info.Size() > proto.MaxFileSize:
		return res, api.Errorf(proto.CodeTooLarge, "the file is too large to show")
	}
	data, err := os.ReadFile(q.Path)
	if err != nil {
		return res, err
	}
	if !utf8.Valid(data) {
		return res, api.Errorf(proto.CodeInvalid, "the file is not text")
	}
	res.Text = string(data)
	return res, nil
}
