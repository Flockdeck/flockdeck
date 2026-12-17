// Command fakels is a language server for the tests. It starts no processes.
// A document holding "crash" makes it exit; one holding "oops" has an error;
// one holding "show" is formatted to "text=" and its text, and formatting a
// document that is not open fails. One holding "flat" has its symbols as a
// list, as older servers give them. With -plain it offers no formatting,
// folding or document symbols, and takes no change to its workspace folders.
// Once initialized it asks for its python and basedpyright settings, and
// hover says what it was told.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   any             `json:"error,omitempty"`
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
	config := ""
	folders := []string{} // the names of its workspace folders
	moved := ""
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
			RootURI          string `json:"rootUri"`
			WorkspaceFolders []struct {
				Name string `json:"name"`
			} `json:"workspaceFolders"`
			Event struct {
				Added, Removed []struct {
					Name string `json:"name"`
				}
			} `json:"event"`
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
			Item struct {
				Name string `json:"name"`
			} `json:"item"`
			NewName   string `json:"newName"`
			Position  pos    `json:"position"`
			Positions []pos  `json:"positions"`
			Context   struct {
				Only []string `json:"only"`
			} `json:"context"`
			Files []struct {
				OldURI string `json:"oldUri"`
				NewURI string `json:"newUri"`
			} `json:"files"`
			Query   string `json:"query"`
			Range   rng    `json:"range"`
			Options struct {
				TabSize      int  `json:"tabSize"`
				InsertSpaces bool `json:"insertSpaces"`
			} `json:"options"`
		}
		_ = json.Unmarshal(m.Params, &p)
		uri := p.TextDocument.URI
		published := func(text string) {
			if strings.Contains(text, "crash") {
				fmt.Fprintln(os.Stderr, "starting up")
				fmt.Fprintln(os.Stderr, "fakels needs a newer toolchain; token=s3cretValue99")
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
		if m.Method == "" && string(m.ID) == `"cfg"` {
			b, _ := json.Marshal(m.Result)
			config = string(b)
			continue
		}
		// The same hostile answer to every method whose answer the host caps:
		// more empty objects than the largest of their caps allows.
		if strings.Contains(docs[uri], "hostile-many") && slices.Contains([]string{"textDocument/codeAction", "textDocument/rename",
			"textDocument/inlayHint", "textDocument/signatureHelp", "textDocument/prepareRename",
			"textDocument/completion", "textDocument/foldingRange"}, m.Method) {
			many := make([]any, 500_000)
			for i := range many {
				many[i] = map[string]any{}
			}
			reply(many)
			continue
		}
		switch m.Method {
		case "initialized":
			items, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"section": "python"}, map[string]any{"section": "basedpyright"}}})
			send(message{ID: json.RawMessage(`"cfg"`), Method: "workspace/configuration", Params: items})
		case "initialize":
			root = p.RootURI
			for _, f := range p.WorkspaceFolders {
				folders = append(folders, f.Name)
			}
			caps := map[string]any{"documentFormattingProvider": true, "documentRangeFormattingProvider": map[string]any{}, "foldingRangeProvider": true, "selectionRangeProvider": true, "documentSymbolProvider": true,
				"renameProvider": map[string]any{"prepareProvider": true}, "signatureHelpProvider": map[string]any{"triggerCharacters": []string{"("}}, "inlayHintProvider": true,
				"implementationProvider": true, "typeDefinitionProvider": true, "callHierarchyProvider": true, "typeHierarchyProvider": true,
				"completionProvider": map[string]any{"resolveProvider": true},
				"workspace": map[string]any{"fileOperations": map[string]any{"willRename": map[string]any{}, "didRename": map[string]any{}},
					"workspaceFolders": map[string]any{"supported": true, "changeNotifications": true}}}
			if len(os.Args) > 1 && os.Args[1] == "-plain" {
				caps = map[string]any{"documentFormattingProvider": false}
			}
			reply(map[string]any{"capabilities": caps})
		case "textDocument/didOpen":
			published(p.TextDocument.Text)
		case "textDocument/didChange":
			published(p.ContentChanges[0].Text)
		case "textDocument/didClose":
			delete(docs, uri)
		case "workspace/didChangeWorkspaceFolders":
			for _, f := range p.Event.Removed {
				folders = slices.DeleteFunc(folders, func(n string) bool { return n == f.Name })
			}
			for _, f := range p.Event.Added {
				folders = append(folders, f.Name)
			}
		case "workspace/didChangeWatchedFiles":
			for _, c := range p.Changes {
				changed = append(changed, fmt.Sprintf("%d %s", c.Type, c.URI[strings.LastIndex(c.URI, "/")+1:]))
			}
		case "textDocument/hover":
			// What it holds, so a test can see what it was told.
			reply(map[string]any{"contents": map[string]any{"kind": "markdown",
				"value": fmt.Sprintf("open=%d text=%s changed=%s config=%s moved=%s folders=%s", len(docs), docs[uri], strings.Join(changed, ","), config, moved, strings.Join(folders, ","))}})
		case "workspace/didRenameFiles":
			moved = p.Files[0].OldURI + ">" + p.Files[0].NewURI
		case "workspace/willRenameFiles":
			// A move to "none" needs no edits; one to "far" edits outside the
			// checkout; one to "new" makes a file. Others edit the moved file
			// and other.go.
			to := p.Files[0].NewURI
			switch {
			case strings.HasSuffix(to, "/none.go"):
				reply(nil)
			case strings.HasSuffix(to, "/far.go"):
				reply(map[string]any{"changes": map[string]any{"file:///elsewhere/lib.go": []any{map[string]any{"range": line(0), "newText": "x"}}}})
			case strings.HasSuffix(to, "/new.go"):
				reply(map[string]any{"documentChanges": []any{map[string]any{"kind": "create", "uri": to}}})
			default:
				reply(map[string]any{"changes": map[string]any{
					p.Files[0].OldURI:  []any{map[string]any{"range": line(0), "newText": "moved"}},
					root + "/other.go": []any{map[string]any{"range": line(0), "newText": "import moved"}},
				}})
			}
		case "textDocument/definition":
			reply([]any{
				map[string]any{"uri": uri, "range": line(1)},
				map[string]any{"uri": "file:///elsewhere/lib.go", "range": line(0)},
			})
		case "textDocument/implementation":
			reply([]any{map[string]any{"uri": root + "/other.go", "range": line(0)}})
		case "textDocument/typeDefinition":
			reply([]any{map[string]any{"uri": uri, "range": line(1)}})
		case "textDocument/prepareCallHierarchy", "textDocument/prepareTypeHierarchy":
			name := "Thing"
			if m.Method == "textDocument/prepareTypeHierarchy" {
				name = "Shape"
			}
			reply([]any{map[string]any{"name": name, "kind": 12, "uri": uri, "range": line(0), "selectionRange": line(0), "data": "kept"}})
		case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls", "typeHierarchy/supertypes", "typeHierarchy/subtypes":
			// Named for the method and the item sent back, so a test sees both.
			item := map[string]any{"name": p.Item.Name + " " + m.Method, "kind": 12, "detail": "pkg", "uri": root + "/other.go", "range": line(0), "selectionRange": line(0)}
			switch m.Method {
			case "callHierarchy/incomingCalls":
				reply([]any{map[string]any{"from": item, "fromRanges": []any{}}})
			case "callHierarchy/outgoingCalls":
				reply([]any{map[string]any{"to": item, "fromRanges": []any{}}})
			default:
				reply([]any{item, map[string]any{"name": "Elsewhere", "uri": "file:///elsewhere/lib.go", "range": line(0), "selectionRange": line(0)}})
			}
		case "textDocument/references":
			reply([]any{map[string]any{"uri": root + "/other.go", "range": line(0)}})
		case "textDocument/codeAction":
			edit := func(u string) any {
				return map[string]any{"changes": map[string]any{u: []any{map[string]any{"range": line(0), "newText": "fixed"}}}}
			}
			actions := []any{
				map[string]any{"title": "Fix it", "kind": "quickfix", "edit": edit(uri)},
				map[string]any{"title": "Fix outside", "edit": edit("file:///elsewhere/lib.go")},
				map[string]any{"title": "Run something", "command": "fake.run"},
				map[string]any{"title": "Carried", "command": "_typescript.applyWorkspaceEdit", "arguments": []any{edit(uri)}},
			}
			// Refactorings only for a client that asks for them.
			if slices.Contains(p.Context.Only, "refactor") {
				actions = append(actions, map[string]any{"title": "Extract", "kind": "refactor.extract", "edit": edit(uri)})
			}
			reply(actions)
		case "textDocument/completion":
			at := pos{0, 2}
			reply(map[string]any{"isIncomplete": false, "items": []any{
				map[string]any{"label": "Println", "detail": "func(a ...any)", "documentation": map[string]any{"kind": "markdown", "value": "Println formats using the default formats."}},
				map[string]any{"label": "Printf", "insertText": "Printf", "documentation": "Printf formats according to a format specifier."},
				map[string]any{"label": "Print", "data": 7, "textEdit": map[string]any{"range": rng{pos{0, 0}, at}, "newText": "fmt.Print"}},
				map[string]any{"label": "Sprint", "textEdit": map[string]any{"insert": rng{pos{0, 0}, at}, "replace": rng{pos{0, 0}, pos{0, 4}}, "newText": "Sprint"}},
				map[string]any{"label": "snippet", "insertText": "for ${1:i} {}", "insertTextFormat": 2},
				map[string]any{"label": "far", "textEdit": map[string]any{"range": line(3), "newText": "far"}},
				map[string]any{"label": "two lines", "insertText": "a\nb"},
			}})
		case "completionItem/resolve":
			// The item comes back with documentation that names its data.
			var it map[string]any
			_ = json.Unmarshal(m.Params, &it)
			it["documentation"] = fmt.Sprintf("%v is resolved (data %v).", it["label"], it["data"])
			it["detail"] = "func(a ...any) (n int, err error)"
			reply(it)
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
		case "textDocument/prepareRename":
			// Line 1 has nothing to rename; line 2 gives a placeholder.
			switch p.Position.Line {
			case 1:
				reply(nil)
			case 2:
				reply(map[string]any{"range": line(2), "placeholder": "Thing"})
			default:
				reply(line(p.Position.Line))
			}
		case "textDocument/signatureHelp":
			if p.Position.Line == 1 {
				reply(nil)
				continue
			}
			reply(map[string]any{"activeSignature": 1, "activeParameter": 0, "signatures": []any{
				map[string]any{"label": "add(a int)", "parameters": []any{map[string]any{"label": "a int"}}},
				map[string]any{"label": "add(a, b int) int", "documentation": map[string]any{"kind": "markdown", "value": "Adds."},
					"parameters": []any{map[string]any{"label": []int{4, 5}}, map[string]any{"label": "b int"}}, "activeParameter": 1},
			}})
		case "textDocument/inlayHint":
			reply([]any{
				map[string]any{"position": pos{p.Range.Start.Line, 1}, "label": ": int", "kind": 1, "paddingLeft": true},
				map[string]any{"position": pos{p.Range.Start.Line, 2}, "label": []any{map[string]any{"value": "a"}, map[string]any{"value": ":"}}, "kind": 2, "paddingRight": true},
				map[string]any{"position": pos{p.Range.Start.Line, 3}, "label": "two\nlines"},
			})
		case "textDocument/formatting":
			text, open := docs[uri]
			switch {
			case !open:
				send(message{ID: m.ID, Error: map[string]any{"code": -32602, "message": "not open"}})
				continue
			case strings.Contains(text, "show"):
				reply([]any{map[string]any{"range": line(0), "newText": "text=" + text}})
				continue
			}
			// What it was asked, so a test can see it.
			reply([]any{map[string]any{"range": line(0), "newText": fmt.Sprintf("tab=%d spaces=%v", p.Options.TabSize, p.Options.InsertSpaces)}})
		case "textDocument/rangeFormatting":
			reply([]any{map[string]any{"range": p.Range, "newText": fmt.Sprintf("lines %d-%d", p.Range.Start.Line, p.Range.End.Line)}})
		case "textDocument/selectionRange":
			// The character, its line's start, the same again and one that
			// does not hold it, then the file's first lines.
			at := p.Positions[0]
			reply([]any{map[string]any{"range": rng{at, pos{at.Line, at.Character + 1}}, "parent": map[string]any{
				"range": rng{pos{at.Line, 0}, pos{at.Line, 4}}, "parent": map[string]any{
					"range": rng{pos{at.Line, 0}, pos{at.Line, 4}}, "parent": map[string]any{
						"range": rng{pos{at.Line + 5, 0}, pos{at.Line + 6, 0}}, "parent": map[string]any{
							"range": rng{pos{0, 0}, pos{at.Line + 1, 0}}}}}}}})
		case "textDocument/foldingRange":
			// The second is one line, which folds nothing.
			reply([]any{
				map[string]any{"startLine": 0, "endLine": 2, "startCharacter": 3},
				map[string]any{"startLine": 3, "endLine": 3},
				map[string]any{"startLine": 1, "endLine": 2, "kind": "comment"},
			})
		case "textDocument/documentSymbol":
			// A hostile answer: many empty objects, small on the wire and
			// many times larger decoded, or a few very long names.
			if strings.Contains(docs[uri], "hostile-many") {
				many := make([]any, 300_000)
				for i := range many {
					many[i] = map[string]any{}
				}
				reply(many)
				break
			}
			if strings.Contains(docs[uri], "hostile-long") {
				reply([]any{map[string]any{"name": strings.Repeat("x", 5<<20), "kind": 12, "range": line(0), "selectionRange": line(0)}})
				break
			}
			if strings.Contains(docs[uri], "flat") {
				reply([]any{
					map[string]any{"name": "Flat", "kind": 5, "location": map[string]any{"uri": uri, "range": line(0)}},
					map[string]any{"name": "Elsewhere", "kind": 12, "location": map[string]any{"uri": root + "/other.go", "range": line(0)}},
				})
				break
			}
			reply([]any{
				map[string]any{"name": "Server", "kind": 23, "detail": "struct", "range": rng{pos{0, 0}, pos{3, 1}}, "selectionRange": rng{pos{0, 5}, pos{0, 11}},
					"children": []any{map[string]any{"name": "Start", "kind": 6, "range": line(1), "selectionRange": line(1)}}},
				map[string]any{"name": "", "kind": 12, "range": line(2), "selectionRange": line(2)},
				map[string]any{"name": "main", "kind": 12, "range": line(4), "selectionRange": line(4)},
			})
		case "workspace/symbol":
			// Those that start with the query, so a limit has something to cut.
			found := []any{}
			for _, name := range []string{"Thing", "Thong", "Third", "Other"} {
				if strings.HasPrefix(name, p.Query) {
					found = append(found, map[string]any{"name": name, "kind": 12, "location": map[string]any{"uri": root + "/other.go", "range": line(0)}})
				}
			}
			reply(found)
		case "exit":
			return
		default:
			if len(m.ID) > 0 && m.Method != "" {
				reply(nil)
			}
		}
	}
}
