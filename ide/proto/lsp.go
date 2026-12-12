package proto

// Code intelligence from the language servers the host runs. Lines and
// characters count from 0, and characters are UTF-16 code units, as both
// language servers and the editor count them. Paths are relative to the
// checkout.

// MaxLSPText is the largest file whose contents are sent to a language server.
const MaxLSPText = 384 << 10

// LSPState is what one language server of a checkout is doing.
type LSPState string

// Language server states. "stopped" is a server that idled out and starts
// again when it is next needed; "failed" stays until it is restarted.
const (
	LSPMissing  LSPState = "missing"
	LSPStarting LSPState = "starting"
	LSPRunning  LSPState = "running"
	LSPStopped  LSPState = "stopped"
	LSPFailed   LSPState = "failed"
)

// LSPServer is one language's server for a checkout.
type LSPServer struct {
	CheckoutParams
	Language string   `json:"language"` // "go", "typescript" or "python"
	State    LSPState `json:"state"`
	Server   string   `json:"server"`            // the program's name
	Message  string   `json:"message,omitempty"` // why it is missing or failed
}

// LSPPosition is a place in a file.
type LSPPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// LSPRange is a stretch of a file.
type LSPRange struct {
	Start LSPPosition `json:"start"`
	End   LSPPosition `json:"end"`
}

// LSPDiagnostic is one problem. Severity is 1 error, 2 warning, 3
// information, 4 hint.
type LSPDiagnostic struct {
	Range    LSPRange `json:"range"`
	Severity int      `json:"severity"`
	Message  string   `json:"message"`
	Source   string   `json:"source,omitempty"`
}

// LSPFileDiagnostics are all of one file's problems; none clears them.
type LSPFileDiagnostics struct {
	CheckoutParams
	Language    string          `json:"language"`
	Path        string          `json:"path"`
	Diagnostics []LSPDiagnostic `json:"diagnostics"`
}

// LSPStatusResult is the checkout's servers and the problems they last
// reported. It starts nothing.
type LSPStatusResult struct {
	Servers []LSPServer          `json:"servers"`
	Files   []LSPFileDiagnostics `json:"files"`
}

// LSPSyncParams gives the host the editor's text of an open file, at most
// MaxLSPText bytes. It opens the file or replaces its text, and starts the
// language's server.
type LSPSyncParams struct {
	PathParams
	Text string `json:"text"`
}

// LSPSyncResult is the server that has the file, or an empty Language for a
// file no server reads.
type LSPSyncResult struct {
	Server LSPServer `json:"server"`
}

// LSPPositionParams asks about a place in a file that was synced.
type LSPPositionParams struct {
	PathParams
	LSPPosition
}

// LSPHover is what is known about a place. Text is empty for nothing.
type LSPHover struct {
	Text  string    `json:"text"`
	Range *LSPRange `json:"range,omitempty"`
}

// LSPLocation is a place a server pointed at. External means it is outside the
// checkout: Path is then absolute and the file cannot be opened here.
type LSPLocation struct {
	Path     string   `json:"path"`
	External bool     `json:"external"`
	Range    LSPRange `json:"range"`
	Preview  string   `json:"preview"` // the line, empty when External
}

// LSPHierarchyParams asks for one level of a hierarchy at a place: the
// callers or callees of the function there, or the supertypes or subtypes
// of the type there. A deeper level is asked at an item's own place.
type LSPHierarchyParams struct {
	LSPPositionParams
	Kind string `json:"kind"`
}

// The kinds of hierarchy.
const (
	LSPCallers    = "callers"
	LSPCallees    = "callees"
	LSPSupertypes = "supertypes"
	LSPSubtypes   = "subtypes"
)

// LSPHierarchyItem is a function or type of a hierarchy, at its name.
type LSPHierarchyItem struct {
	Name     string      `json:"name"`
	Kind     string      `json:"kind,omitempty"`
	Detail   string      `json:"detail,omitempty"`
	Location LSPLocation `json:"location"`
}

// LSPHierarchy is the function or type at the place asked about, and the
// level of the hierarchy under it. No Item means nothing there has one.
type LSPHierarchy struct {
	Item      *LSPHierarchyItem  `json:"item,omitempty"`
	Items     []LSPHierarchyItem `json:"items"`
	Truncated bool               `json:"truncated"`
}

// LSPLocations is the answer to definition and references.
type LSPLocations struct {
	Locations []LSPLocation `json:"locations"`
	Truncated bool          `json:"truncated"`
}

// LSPExternalParams names a file outside the project that a language server
// pointed to, by its absolute path as the location gave it.
type LSPExternalParams struct {
	Path string `json:"path"`
}

// LSPExternalFile is the text of a file outside the project, to show read only.
type LSPExternalFile struct {
	Text string `json:"text"`
}

// LSPRangeParams asks about a stretch of a synced file.
type LSPRangeParams struct {
	PathParams
	Range LSPRange `json:"range"`
}

// LSPTextEdit replaces a range with NewText.
type LSPTextEdit struct {
	Range   LSPRange `json:"range"`
	NewText string   `json:"newText"`
}

// LSPFileEdit is the edits to one file. The client applies them to its buffer;
// the host writes nothing.
type LSPFileEdit struct {
	Path  string        `json:"path"`
	Edits []LSPTextEdit `json:"edits"`
}

// LSPAction is one quick fix, refactoring or tidying.
type LSPAction struct {
	Title string `json:"title"`
	// Kind is the server's kind of action, such as quickfix or
	// source.organizeImports; empty when it gave none.
	Kind  string        `json:"kind,omitempty"`
	Files []LSPFileEdit `json:"files"`
}

// LSPRenameParams renames the symbol at a place.
type LSPRenameParams struct {
	LSPPositionParams
	NewName string `json:"newName"`
}

// LSPFormatParams asks for the edits that format a synced file, or only Range
// of it when set. TabSize and InsertSpaces are the editor's indent.
type LSPFormatParams struct {
	PathParams
	Range        *LSPRange `json:"range,omitempty"`
	TabSize      int       `json:"tabSize"`
	InsertSpaces bool      `json:"insertSpaces"`
}

// LSPEdits are edits to one file, all against its synced text. The client
// makes them in its buffer; the host writes nothing.
type LSPEdits struct {
	Edits []LSPTextEdit `json:"edits"`
}

// LSPFold is a stretch of lines that can be folded: the lines after StartLine,
// to EndLine, are hidden.
type LSPFold struct {
	StartLine int `json:"startLine"`
	EndLine   int `json:"endLine"`
}

// LSPFolds are a file's foldable stretches, at most MaxFolds. None when its
// server does not say.
type LSPFolds struct {
	Folds []LSPFold `json:"folds"`
}

// LSPSelectionRanges are the pieces of code around a place that extend
// selection steps through, the smallest first, each holding the one before;
// at most MaxSelectionRanges. None when the file's server does not say.
type LSPSelectionRanges struct {
	Ranges []LSPRange `json:"ranges"`
}

// MaxSelectionRanges is the most selection ranges passed on for one place.
const MaxSelectionRanges = 64

// MaxFolds is the most folds passed on for one file.
const MaxFolds = 5000

// LSPCompletionItem is one thing that can be written at a place. Edit, when
// set, is what to write and where, on the line of the place; without it Text
// takes the place of the word before it.
type LSPCompletionItem struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	// Doc is the item's documentation, as plain text or markdown.
	Doc  string       `json:"doc,omitempty"`
	Text string       `json:"text"`
	Edit *LSPTextEdit `json:"edit,omitempty"`
	// Resolve, from 1, is set on an item without Doc whose documentation
	// lsp.completionDoc can fetch.
	Resolve int `json:"resolve,omitempty"`
}

// LSPCompletionDocParams name an item of a completion list: the list's
// number and the item's Resolve.
type LSPCompletionDocParams struct {
	PathParams
	List int `json:"list"`
	Item int `json:"item"`
}

// LSPCompletionDoc is a completion item's documentation and detail, empty
// when the server has none or the list is no longer the last one.
type LSPCompletionDoc struct {
	Doc    string `json:"doc,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// LSPCompletion is what can be written at a place, at most MaxCompletions.
// Incomplete is set when typing more may bring others.
type LSPCompletion struct {
	Items      []LSPCompletionItem `json:"items"`
	Incomplete bool                `json:"incomplete"`
	// List numbers the list, for lsp.completionDoc.
	List int `json:"list,omitempty"`
}

// MaxCompletions is the most completion items passed on.
const MaxCompletions = 100

// LSPPrepareRename is what a rename at a place would rename: the range of the
// name and the text to start the new name from.
type LSPPrepareRename struct {
	Range       LSPRange `json:"range"`
	Placeholder string   `json:"placeholder"`
}

// LSPSignatureHelp is the calls that fit the call being typed at a place.
// Active is the index of the likeliest signature and Parameter that of the
// argument the place is in. No signatures means there is no call there.
type LSPSignatureHelp struct {
	Signatures []LSPSignature `json:"signatures"`
	Active     int            `json:"active"`
	Parameter  int            `json:"parameter"`
}

// LSPSignature is one way to call a function. Params are where each parameter
// is in Label.
type LSPSignature struct {
	Label  string    `json:"label"`
	Doc    string    `json:"doc,omitempty"`
	Params []LSPSpan `json:"params"`
}

// LSPSpan is a stretch of a string, as UTF-16 offsets.
type LSPSpan struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// MaxSignatures is the most signatures passed on.
const MaxSignatures = 10

// LSPInlayHints are the notes a server puts between the text of a range, such
// as the types of variables and the names of arguments.
type LSPInlayHints struct {
	Hints []LSPInlayHint `json:"hints"`
}

// LSPInlayHint is one note, shown before Position. Kind is "type",
// "parameter" or "".
type LSPInlayHint struct {
	Position LSPPosition `json:"position"`
	Label    string      `json:"label"`
	Kind     string      `json:"kind,omitempty"`
	PadLeft  bool        `json:"padLeft,omitempty"`
	PadRight bool        `json:"padRight,omitempty"`
}

// MaxInlayHints is the most hints passed on for one range.
const MaxInlayHints = 2000

// LSPActions are the quick fixes and refactorings for a range.
type LSPActions struct {
	Actions []LSPAction `json:"actions"`
}

// LSPWorkspaceSymbolsParams searches the checkout's symbols by name. Limit is
// the most to return, up to MaxWorkspaceSymbols; 0 is that many.
type LSPWorkspaceSymbolsParams struct {
	CheckoutParams
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

// MaxWorkspaceSymbols is the most symbols one search returns.
const MaxWorkspaceSymbols = 100

// LSPSymbol is one named thing in the code, found by a search.
type LSPSymbol struct {
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	Container string      `json:"container,omitempty"`
	Location  LSPLocation `json:"location"`
}

// LSPWorkspaceSymbols is the answer to a symbol search.
type LSPWorkspaceSymbols struct {
	Symbols   []LSPSymbol `json:"symbols"`
	Truncated bool        `json:"truncated"`
}

// LSPDocumentSymbol is one named thing in a file, with the things inside it.
// Range is all of it; Selection is its name, where the editor goes.
type LSPDocumentSymbol struct {
	Name      string              `json:"name"`
	Kind      string              `json:"kind"`
	Detail    string              `json:"detail,omitempty"`
	Range     LSPRange            `json:"range"`
	Selection LSPRange            `json:"selection"`
	Children  []LSPDocumentSymbol `json:"children,omitempty"`
}

// LSPDocumentSymbols is a file's structure, at most MaxDocumentSymbols in all.
// None when its server does not say.
type LSPDocumentSymbols struct {
	Symbols   []LSPDocumentSymbol `json:"symbols"`
	Truncated bool                `json:"truncated"`
}

// MaxDocumentSymbols is the most symbols passed on for one file.
const MaxDocumentSymbols = 2000

// LSPRestartParams restarts a language's server, also one that failed.
type LSPRestartParams struct {
	CheckoutParams
	Language string `json:"language"`
}
