package proto

import "encoding/json"

// Request is a control message from a client. ID is chosen by the client, is
// never 0 and is echoed in the response.
type Request struct {
	ID     uint64          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Response answers a request with a result or an error, never both.
type Response struct {
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// Notification is a control message the host sends unasked. Events are not
// replayed: after a reconnect the client calls the list methods again.
type Notification struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Code says what kind of failure an Error is.
type Code string

// Error codes. Messages never include tokens, keys or file contents.
const (
	CodeUnauthorized Code = "unauthorized" // token, origin or device not accepted
	CodeForbidden    Code = "forbidden"    // a watch connection tried to write
	CodeConflict     Code = "conflict"     // the file or commit moved since it was read
	CodeNotFound     Code = "not_found"    // path, session or device gone
	CodeInvalid      Code = "invalid"      // bad name, branch, path or request
	CodeTooLarge     Code = "too_large"    // over a size limit
	CodeGit          Code = "git"          // git exited non-zero; detail holds its first 20 lines
	CodeClaude       Code = "claude"       // Claude missing, too old, signed out or failed to start
	CodeUnavailable  Code = "unavailable"  // relay or language server down
	CodeInternal     Code = "internal"     // anything else; detail holds the id written to the log
)

// Error is why a method or a stream failed.
type Error struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Role is what a connection may do.
type Role string

// Roles. An owner may do everything a watcher may.
const (
	RoleOwner Role = "owner"
	RoleWatch Role = "watch"
)

// Allows reports whether a connection with role r may use something that needs
// need. An unknown role is allowed nothing.
func (r Role) Allows(need Role) bool {
	switch r {
	case RoleOwner:
		return need == RoleOwner || need == RoleWatch
	case RoleWatch:
		return need == RoleWatch
	}
	return false
}

// Limits that are not settings.
const (
	MaxFileSize      = 5 << 20
	MaxImageSize     = 10 << 20
	MaxSearchResults = 500
	// MaxReplaceMatches is the most matches a replace preview lists.
	MaxReplaceMatches = 1000
	// MaxMaskGlobs and MaxMaskBytes bound a search's file mask.
	MaxMaskGlobs = 32
	MaxMaskBytes = 1000
	// MaxNewFileContent bounds what a new file starts with.
	MaxNewFileContent = 64 << 10
	// MaxCopyFiles and MaxCopySize bound one copy: how many files and folders,
	// and their bytes all told.
	MaxCopyFiles   = 10000
	MaxCopySize    = 200 << 20
	TermReplaySize = 512 << 10
	// MaxCompareFiles bounds the files of each folder of a folder comparison,
	// and MaxCompareRead the bytes read to tell files of one size apart.
	MaxCompareFiles = 10000
	MaxCompareRead  = 256 << 20
	// MaxLineLogCommits is the most commits a line history lists.
	MaxLineLogCommits = 100
	// MaxIgnoredWalk bounds the files counted of a working tree about to be
	// removed, and MaxIgnoredPaths the names of them given.
	MaxIgnoredWalk  = 20000
	MaxIgnoredPaths = 5
)

// Empty is the params or result of a method that has none.
type Empty struct{}
