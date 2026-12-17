package lsp

import (
	"encoding/json"
	"path/filepath"
	"slices"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The parts of the Language Server Protocol that are used.

const (
	maxDiagnostics = 200
	maxDiagMessage = 1000
)

// maxDiagnosticFiles is the most files a server's problems are kept for; a
// file past it is left out until one of the others has none. A variable for
// the tests.
var maxDiagnosticFiles = 2000

type rawDiagnostic struct {
	Range    proto.LSPRange  `json:"range"`
	Severity int             `json:"severity,omitempty"`
	Code     json.RawMessage `json:"code,omitempty"`
	Source   string          `json:"source,omitempty"`
	Message  string          `json:"message"`
	Data     json.RawMessage `json:"data,omitempty"`
}

type location struct {
	URI   string         `json:"uri"`
	Range proto.LSPRange `json:"range"`
	// A LocationLink instead.
	TargetURI   string         `json:"targetUri"`
	TargetRange proto.LSPRange `json:"targetSelectionRange"`
}

type workspaceEdit struct {
	Changes         map[string][]proto.LSPTextEdit `json:"changes"`
	DocumentChanges []struct {
		Kind         string `json:"kind"` // a file operation when set
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Edits []proto.LSPTextEdit `json:"edits"`
	} `json:"documentChanges"`
}

// capabilities are the requests a server said it answers, of those that
// clients need not assume.
type capabilities struct {
	formatting, rangeFormatting, folding, symbols, prepareRename, signatureHelp, inlayHints bool
	selectionRange                                                                          bool
	implementation, typeDefinition, callHierarchy, typeHierarchy                            bool
	willRename, didRename                                                                   bool
	resolveCompletion                                                                       bool
	// folderChanges is whether it takes workspace/didChangeWorkspaceFolders.
	folderChanges bool
}

func (c *capabilities) UnmarshalJSON(b []byte) error {
	var raw struct {
		Formatting      json.RawMessage `json:"documentFormattingProvider"`
		RangeFormatting json.RawMessage `json:"documentRangeFormattingProvider"`
		Folding         json.RawMessage `json:"foldingRangeProvider"`
		SelectionRange  json.RawMessage `json:"selectionRangeProvider"`
		Symbols         json.RawMessage `json:"documentSymbolProvider"`
		Rename          json.RawMessage `json:"renameProvider"`
		SignatureHelp   json.RawMessage `json:"signatureHelpProvider"`
		InlayHints      json.RawMessage `json:"inlayHintProvider"`
		Implementation  json.RawMessage `json:"implementationProvider"`
		TypeDefinition  json.RawMessage `json:"typeDefinitionProvider"`
		CallHierarchy   json.RawMessage `json:"callHierarchyProvider"`
		TypeHierarchy   json.RawMessage `json:"typeHierarchyProvider"`
		Completion      struct {
			Resolve bool `json:"resolveProvider"`
		} `json:"completionProvider"`
		Workspace struct {
			FileOperations struct {
				WillRename json.RawMessage `json:"willRename"`
				DidRename  json.RawMessage `json:"didRename"`
			} `json:"fileOperations"`
			WorkspaceFolders struct {
				// true, or the id it registers the notification under.
				ChangeNotifications json.RawMessage `json:"changeNotifications"`
			} `json:"workspaceFolders"`
		} `json:"workspace"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	// Each is true or its options.
	offered := func(v json.RawMessage) bool {
		s := string(v)
		return s != "" && s != "false" && s != "null"
	}
	// Rename is true or its options; only the options can offer prepareRename.
	var rename struct {
		Prepare bool `json:"prepareProvider"`
	}
	_ = json.Unmarshal(raw.Rename, &rename)
	*c = capabilities{
		formatting: offered(raw.Formatting), rangeFormatting: offered(raw.RangeFormatting), folding: offered(raw.Folding), selectionRange: offered(raw.SelectionRange), symbols: offered(raw.Symbols),
		prepareRename: rename.Prepare, signatureHelp: offered(raw.SignatureHelp), inlayHints: offered(raw.InlayHints),
		implementation: offered(raw.Implementation), typeDefinition: offered(raw.TypeDefinition),
		callHierarchy: offered(raw.CallHierarchy), typeHierarchy: offered(raw.TypeHierarchy),
		willRename: offered(raw.Workspace.FileOperations.WillRename), didRename: offered(raw.Workspace.FileOperations.DidRename),
		folderChanges:     offered(raw.Workspace.WorkspaceFolders.ChangeNotifications),
		resolveCompletion: raw.Completion.Resolve,
	}
	return nil
}

func (s *server) uri(path string) string {
	return toURI(filepath.Join(s.dir, filepath.FromSlash(path)))
}

// workspaceFolder is a folder of the protocol's.
type workspaceFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// workspaceFolders is the server's workspace folders for the checkout at dir:
// the checkout, or in a project folder that holds repositories rather than
// being one, each repository, so that a server such as gopls takes each
// one's module as its own. A repository is named by its path in the folder,
// which tells libs/shared from apps/shared.
func workspaceFolders(dir string) []workspaceFolder {
	var out []workspaceFolder
	for _, r := range files.Repos(dir) {
		if r.Path != "" {
			out = append(out, workspaceFolder{URI: toURI(filepath.Join(dir, filepath.FromSlash(r.Path))), Name: r.Path})
		}
	}
	if len(out) == 0 {
		return []workspaceFolder{{URI: toURI(dir), Name: filepath.Base(dir)}}
	}
	return out
}

// foldersChange is what turns workspace folders was into now, as
// workspace/didChangeWorkspaceFolders gives it, and false when nothing does.
func foldersChange(was, now []workspaceFolder) (any, bool) {
	added := slices.DeleteFunc(slices.Clone(now), func(f workspaceFolder) bool { return slices.Contains(was, f) })
	removed := slices.DeleteFunc(slices.Clone(was), func(f workspaceFolder) bool { return slices.Contains(now, f) })
	if len(added) == 0 && len(removed) == 0 {
		return nil, false
	}
	// Empty lists, never null, which the protocol does not allow.
	return map[string]any{"event": map[string]any{"added": append([]workspaceFolder{}, added...), "removed": append([]workspaceFolder{}, removed...)}}, true
}

func initParams(s *server, program string, folders []workspaceFolder) any {
	options := map[string]any{}
	if s.lang == ruff {
		options["settings"] = map[string]any{
			"lint":   map[string]any{"enable": false},
			"format": map[string]any{"backend": "internal"},
		}
	}
	if s.lang.name == "typescript" {
		options["disableAutomaticTypingAcquisition"] = true
		if lib := tsserver(program); lib != "" {
			options["tsserver"] = map[string]any{"path": lib}
		}
	}
	return map[string]any{
		"processId":             nil,
		"rootUri":               toURI(s.dir),
		"workspaceFolders":      folders,
		"initializationOptions": options,
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-16"}},
			"textDocument": map[string]any{
				"synchronization":    map[string]any{},
				"publishDiagnostics": map[string]any{"versionSupport": true},
				"hover":              map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"definition":         map[string]any{},
				"references":         map[string]any{},
				"rename":             map[string]any{"prepareSupport": true},
				// Plain labels with the parameters' places in them.
				"signatureHelp": map[string]any{"signatureInformation": map[string]any{
					"documentationFormat":  []string{"plaintext", "markdown"},
					"parameterInformation": map[string]any{"labelOffsetSupport": true},
				}},
				"inlayHint":       map[string]any{},
				"formatting":      map[string]any{},
				"rangeFormatting": map[string]any{},
				// Whole lines, as the editor folds them.
				"foldingRange":   map[string]any{"lineFoldingOnly": true},
				"selectionRange": map[string]any{},
				// A tree, so a file's structure shows what holds what.
				"documentSymbol": map[string]any{"hierarchicalDocumentSymbolSupport": true},
				// Plain text only: no snippets, and edits beside the one at
				// the place (auto-imports) are not asked for.
				"completion": map[string]any{"completionItem": map[string]any{
					"snippetSupport":      false,
					"documentationFormat": []string{"plaintext", "markdown"},
					"resolveSupport":      map[string]any{"properties": []string{"documentation", "detail"}},
				}},
				"codeAction": map[string]any{
					"codeActionLiteralSupport": map[string]any{"codeActionKind": map[string]any{"valueSet": actionKinds}},
					"resolveSupport":           map[string]any{"properties": []string{"edit"}},
					"dataSupport":              true,
				},
			},
			"workspace": map[string]any{
				"configuration":         true,
				"workspaceFolders":      true,
				"didChangeWatchedFiles": map[string]any{"dynamicRegistration": true},
				"workspaceEdit":         map[string]any{"documentChanges": true},
				// A move in the file tree asks for the import edits first.
				"fileOperations": map[string]any{"willRename": true, "didRename": true},
				"symbol":         map[string]any{},
			},
		},
	}
}

// onCall answers a server, with settings for its workspace/configuration. It
// is never let change a file.
func (s *server) onCall(settings map[string]any, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "workspace/configuration":
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		_ = json.Unmarshal(params, &p)
		out := make([]any, min(len(p.Items), 100))
		for i := range out {
			out[i] = settings[p.Items[i].Section]
		}
		return out, nil
	case "workspace/workspaceFolders":
		return workspaceFolders(s.dir), nil
	case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create", "window/showMessageRequest":
		return nil, nil
	case "workspace/applyEdit":
		return map[string]any{"applied": false}, nil
	}
	return nil, &rpcError{Code: -32601, Message: "not supported"}
}

func (m *Manager) onNotify(s *server, gen int, method string, params json.RawMessage) {
	if method != "textDocument/publishDiagnostics" || s.lang.formatOnly {
		return
	}
	var p struct {
		URI string `json:"uri"`
		// The text the list was made for, when the server says.
		Version     *int            `json:"version"`
		Diagnostics []rawDiagnostic `json:"diagnostics"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	path, ok := relative(s.dir, p.URI)
	if !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.gen != gen {
		return
	}
	// A list made for an older text would be drawn on the newer one, a line
	// or a word away; the one for the newer text is on its way.
	if d := s.docs[path]; d != nil && p.Version != nil && *p.Version < d.version {
		return
	}
	// A copy: the first ones held in the decoded list held all of it, and a
	// server that found 100,000 problems in each of many files kept them all.
	list := slices.Clone(p.Diagnostics[:min(len(p.Diagnostics), maxDiagnostics)])
	if len(list) == 0 {
		if _, had := s.diags[path]; !had {
			return
		}
		delete(s.diags, path)
	} else {
		if _, had := s.diags[path]; !had && len(s.diags) >= maxDiagnosticFiles {
			return
		}
		s.diags[path] = list
	}
	m.opts.Broadcast("lsp.diagnostics", s.fileDiagnostics(path, list))
}

func (s *server) fileDiagnostics(path string, list []rawDiagnostic) proto.LSPFileDiagnostics {
	out := proto.LSPFileDiagnostics{CheckoutParams: s.params, Language: s.lang.name, Path: path, Diagnostics: []proto.LSPDiagnostic{}}
	for _, d := range list {
		severity := d.Severity
		if severity < 1 || severity > 4 {
			severity = 1
		}
		out.Diagnostics = append(out.Diagnostics, proto.LSPDiagnostic{
			Range: d.Range, Severity: severity, Message: cut(d.Message, maxDiagMessage), Source: cut(d.Source, 60),
		})
	}
	return out
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return api.Clip(s, n) + "..."
}

func (s *server) didOpen(path string, d *doc) {
	s.run.rpc.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": s.uri(path), "languageId": s.lang.id(path), "version": d.version, "text": d.text,
	}})
}

// hoverText is the three shapes a hover's contents take, as markdown.
func hoverText(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var one struct {
		Language string `json:"language"`
		Value    string `json:"value"`
	}
	if json.Unmarshal(raw, &one) == nil {
		if one.Language != "" {
			return "```" + one.Language + "\n" + one.Value + "\n```"
		}
		return one.Value
	}
	var many []json.RawMessage
	if json.Unmarshal(raw, &many) != nil {
		return ""
	}
	out := ""
	for _, m := range many {
		if t := hoverText(m); t != "" {
			if out != "" {
				out += "\n\n"
			}
			out += t
		}
	}
	return out
}

var symbolKinds = []string{
	"", "file", "module", "namespace", "package", "class", "method", "property", "field", "constructor",
	"enum", "interface", "function", "variable", "constant", "string", "number", "boolean", "array",
	"object", "key", "null", "enum member", "struct", "event", "operator", "type parameter",
}
