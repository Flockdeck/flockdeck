// Command fakels is a language server for the tests. It starts no processes.
// A document holding "crash" makes it exit; one holding "oops" has an error.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
}

func send(m message) {
	m.JSONRPC = "2.0"
	b, _ := json.Marshal(m)
	fmt.Printf("Content-Length: %d\r\n\r\n%s", len(b), b)
}

func notify(method string, params any) {
	b, _ := json.Marshal(params)
	send(message{Method: method, Params: b})
}

type rng struct {
	Start pos `json:"start"`
	End   pos `json:"end"`
}

type pos struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

func line(n int) rng { return rng{pos{n, 0}, pos{n, 4}} }

func main() {
	in := bufio.NewReader(os.Stdin)
	docs := map[string]string{}
	root := ""
	changed := []string{}
	for {
		length := 0
		for {
			l, err := in.ReadString('\n')
			if err != nil {
				return
			}
			if strings.TrimSpace(l) == "" {
				break
			}
			if v, ok := strings.CutPrefix(l, "Content-Length:"); ok {
				length, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(in, body); err != nil {
			return
		}
		var m message
		_ = json.Unmarshal(body, &m)
		var p struct {
			RootURI      string `json:"rootUri"`
			TextDocument struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"textDocument"`
			ContentChanges []struct {
				Text string `json:"text"`
			} `json:"contentChanges"`
			Changes []struct {
				URI  string `json:"uri"`
				Type int    `json:"type"`
			} `json:"changes"`
			NewName string `json:"newName"`
		}
		_ = json.Unmarshal(m.Params, &p)
		uri := p.TextDocument.URI
		published := func(text string) {
			if strings.Contains(text, "crash") {
				os.Exit(3)
			}
			docs[uri] = text
			diags := []any{}
			if strings.Contains(text, "oops") {
				diags = append(diags, map[string]any{"range": line(0), "severity": 1, "message": "oops", "source": "fake"})
			}
			notify("textDocument/publishDiagnostics", map[string]any{"uri": uri, "diagnostics": diags})
		}
		reply := func(result any) {
			if result == nil {
				result = json.RawMessage("null")
			}
			send(message{ID: m.ID, Result: result})
		}
		switch m.Method {
		case "initialize":
			root = p.RootURI
			reply(map[string]any{"capabilities": map[string]any{}})
		case "textDocument/didOpen":
			published(p.TextDocument.Text)
		case "textDocument/didChange":
			published(p.ContentChanges[0].Text)
		case "textDocument/didClose":
			delete(docs, uri)
		case "workspace/didChangeWatchedFiles":
			for _, c := range p.Changes {
				changed = append(changed, fmt.Sprintf("%d %s", c.Type, c.URI[strings.LastIndex(c.URI, "/")+1:]))
			}
		case "textDocument/hover":
			// What it holds, so a test can see what it was told.
			reply(map[string]any{"contents": map[string]any{"kind": "markdown",
				"value": fmt.Sprintf("open=%d text=%s changed=%s", len(docs), docs[uri], strings.Join(changed, ","))}})
		case "textDocument/definition":
			reply([]any{
				map[string]any{"uri": uri, "range": line(1)},
				map[string]any{"uri": "file:///elsewhere/lib.go", "range": line(0)},
			})
		case "textDocument/references":
			reply([]any{map[string]any{"uri": root + "/other.go", "range": line(0)}})
		case "textDocument/codeAction":
			edit := func(u string) any {
				return map[string]any{"changes": map[string]any{u: []any{map[string]any{"range": line(0), "newText": "fixed"}}}}
			}
			reply([]any{
				map[string]any{"title": "Fix it", "edit": edit(uri)},
				map[string]any{"title": "Fix outside", "edit": edit("file:///elsewhere/lib.go")},
				map[string]any{"title": "Run something", "command": "fake.run"},
				map[string]any{"title": "Carried", "command": "_typescript.applyWorkspaceEdit", "arguments": []any{edit(uri)}},
			})
		case "textDocument/rename":
			// "none" has nothing to rename; "far" reaches outside the checkout.
			switch p.NewName {
			case "none":
				reply(nil)
			case "far":
				reply(map[string]any{"changes": map[string]any{"file:///elsewhere/lib.go": []any{map[string]any{"range": line(0), "newText": p.NewName}}}})
			default:
				reply(map[string]any{"changes": map[string]any{
					uri:                []any{map[string]any{"range": line(0), "newText": p.NewName}},
					root + "/other.go": []any{map[string]any{"range": line(0), "newText": p.NewName}},
				}})
			}
		case "workspace/symbol":
			reply([]any{map[string]any{"name": "Thing", "kind": 12, "location": map[string]any{"uri": root + "/other.go", "range": line(0)}}})
		case "exit":
			return
		default:
			if len(m.ID) > 0 && m.Method != "" {
				reply(nil)
			}
		}
	}
}
