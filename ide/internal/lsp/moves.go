package lsp

// Moving files: the import edits a server makes for a move, asked before it,
// and the news of the move, told after.

import (
	"context"
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// movers is the checkout's running servers that offer what has: a move asks
// none that is not running, so a move never waits for one to start.
func (m *Manager) movers(q proto.CheckoutParams, has func(capabilities) bool) ([]*server, error) {
	dir, err := m.opts.Resolve(q)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*server
	for k, s := range m.servers {
		if k.project == q.ProjectID && k.checkout == dir && s.state == proto.LSPRunning && has(s.offers) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b *server) int { return strings.Compare(a.lang.name, b.lang.name) })
	return out, nil
}

// moveFiles is the files a move names, as servers are told them.
func moveFiles(s *server, from, to string) map[string]any {
	return map[string]any{"files": []map[string]string{{"oldUri": s.uri(from), "newUri": s.uri(to)}}}
}

// movePaths checks a move's two paths: inside the checkout and outside git's
// own files.
func movePaths(dir string, q proto.MoveParams) (string, string, error) {
	from, to := path.Clean(q.Path), path.Clean(q.To)
	for _, p := range []string{from, to} {
		if _, err := files.Clean(p); err != nil || p == "." {
			return "", "", api.Errorf(proto.CodeInvalid, "a move is of a file or folder inside the open folder")
		}
		if files.InGit(dir, p) {
			return "", "", api.Errorf(proto.CodeInvalid, "git's own files cannot be moved here")
		}
	}
	return from, to, nil
}

// WillMove is the edits the running servers make for moving q.Path to q.To,
// such as imports of a moved file: edits to the files as they are before the
// move, made first, as LSP has it. A server that offers no such edits is not
// asked, so the action may have no files. An edit that would make, move or
// delete a file, or change one outside the checkout, refuses the whole move's
// edits, as a rename's are.
func (m *Manager) WillMove(ctx context.Context, q proto.MoveParams) (proto.LSPAction, error) {
	res := proto.LSPAction{Files: []proto.LSPFileEdit{}}
	list, err := m.movers(q.CheckoutParams, func(c capabilities) bool { return c.willRename })
	if err != nil || len(list) == 0 {
		return res, err
	}
	from, to, err := movePaths(list[0].dir, q)
	if err != nil {
		return res, err
	}
	res.Title = cut("Move "+from+" to "+to, 200)
	for _, s := range list {
		err := m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
			var edit *workspaceEdit
			if err := c.call(ctx, "workspace/willRenameFiles", moveFiles(s, from, to), &edit); err != nil {
				return err
			}
			if edit == nil || len(edit.Changes) == 0 && len(edit.DocumentChanges) == 0 {
				return nil
			}
			got, ok := fileEdits(s.dir, edit)
			if !ok {
				return api.Errorf(proto.CodeInvalid, "%s's edits for the move would change files outside the folder, or make, move or delete one", s.lang.command)
			}
			// Two servers' edits to one file could overlap; the first's are kept.
			for _, f := range got {
				if !slices.ContainsFunc(res.Files, func(x proto.LSPFileEdit) bool { return x.Path == f.Path }) {
					res.Files = append(res.Files, f)
				}
			}
			return nil
		})
		if err != nil {
			return proto.LSPAction{Files: []proto.LSPFileEdit{}}, err
		}
	}
	slices.SortFunc(res.Files, func(a, b proto.LSPFileEdit) int { return strings.Compare(a.Path, b.Path) })
	if b, err := json.Marshal(res); err != nil || len(b) > maxResult {
		return proto.LSPAction{Files: []proto.LSPFileEdit{}}, api.Errorf(proto.CodeTooLarge, "the move changes too much to make here")
	}
	return res, nil
}

// Moved tells the running servers that offer to hear it that q.Path moved to
// q.To.
func (m *Manager) Moved(ctx context.Context, q proto.MoveParams) error {
	list, err := m.movers(q.CheckoutParams, func(c capabilities) bool { return c.didRename })
	if err != nil || len(list) == 0 {
		return err
	}
	from, to, err := movePaths(list[0].dir, q)
	if err != nil {
		return err
	}
	for _, s := range list {
		_ = m.ask(ctx, s, func(_ context.Context, c *rpc) error {
			c.notify("workspace/didRenameFiles", moveFiles(s, from, to))
			return nil
		})
	}
	return nil
}
