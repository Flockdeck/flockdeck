package lsp

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Every code intelligence method, sent params a broken or hostile client
// could send, answers without an internal error, and one it refuses starts
// no language server.
func TestLSPMethodsSurviveBoundaryParams(t *testing.T) {
	r := newRig(t, Options{})
	srv := api.New(api.Options{})
	Register(srv, r.m)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	good := map[string]any{"projectId": "p", "path": "main.go", "text": "one\ntwo\n", "language": "go", "query": "x", "newName": "y"}
	methods := []string{
		"lsp.status", "lsp.sync", "lsp.hover", "lsp.definition", "lsp.external", "lsp.references",
		"lsp.implementation", "lsp.typeDefinition", "lsp.hierarchy", "lsp.codeActions", "lsp.completion",
		"lsp.completionDoc", "lsp.rename", "lsp.willMove", "lsp.moved", "lsp.prepareRename",
		"lsp.signatureHelp", "lsp.inlayHints", "lsp.format", "lsp.folds", "lsp.selectionRanges",
		"lsp.symbols", "lsp.workspaceSymbols", "lsp.close", "lsp.restart",
	}
	for _, method := range methods {
		before := r.starts.Load()
		c.Survives(method, apitest.Boundaries(t, method, good), func(b apitest.Boundary, e *proto.Error) {
			if now := r.starts.Load(); e != nil && now > before {
				t.Errorf("%s, %s: refused with %v, and a language server was started", method, b.Name, e)
			}
			before = r.starts.Load()
		})
	}
}
