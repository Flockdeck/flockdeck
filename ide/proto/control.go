package proto

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"

	"github.com/jmwri/flockdeck/ide/proto/wire"
)

// Request is a control message from a client. ID is chosen by the client, is
// never 0 and is echoed in the response. Have is the Digest of the answer the
// client holds from the same method with the same params, if any.
type Request struct {
	ID     uint64          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
	Have   string          `json:"have,omitempty"`
}

// Response answers a request with a result or an error, never both. A result
// of DigestFrom bytes or more that opens no stream carries its Digest; when
// that is the request's Have, Same is set and the result is left out, as the
// client holds it already. When the host sent the answer named by Have to a
// connection of the same role, this one or an earlier one, and the new one
// differs from it a little, Patch turns the one into the other in place of
// the result.
type Response struct {
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
	Digest string          `json:"digest,omitempty"`
	Same   bool            `json:"same,omitempty"`
	Patch  *Patch          `json:"patch,omitempty"`
}

// Patch makes a new result, a JSON object, from the one the request's Have
// names. Splice changes the arrays it names, in order; then Set replaces or
// adds whole fields and Unset removes them. Check is the CanonicalDigest of
// the new result, which the client compares with its own before using it.
type Patch struct {
	Splice map[string][]Splice        `json:"splice,omitempty"`
	Set    map[string]json.RawMessage `json:"set,omitempty"`
	Unset  []string                   `json:"unset,omitempty"`
	Check  string                     `json:"check"`
}

// CanonicalDigest is the Digest of result written as a browser can write it
// again from what it parsed: object keys in code point order, no space, and
// only what JSON must escape in strings, apart from U+2028 and U+2029, which
// are escaped too. Numbers are read as float64 and written as ES6 writes them.
func CanonicalDigest(result []byte) (string, error) {
	var v any
	if err := json.Unmarshal(result, &v); err != nil {
		return "", err
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return Digest(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}

// Splice removes Del elements of an array at At and puts Ins there. At counts
// in the array as the splices before it left it, which is the new array's
// index.
type Splice struct {
	At  int               `json:"at"`
	Del int               `json:"del,omitempty"`
	Ins []json.RawMessage `json:"ins,omitempty"`
}

// DigestFrom is the size from which a result carries a digest: below it, the
// result costs less to send again than to compare.
const DigestFrom = 1024

// Digest names a result's JSON bytes: the first 16 bytes of their SHA-256, in
// unpadded base64url.
func Digest(result []byte) string {
	sum := sha256.Sum256(result)
	return base64.RawURLEncoding.EncodeToString(sum[:16])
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
	CodeLowMemory    Code = "low_memory"   // a start would leave the computer short of memory; asked again with StartAnyway it goes ahead
)

// Reason is what a refusal is, for a client to act on without reading the
// message, whose words may change. From minor 18; older hosts send none.
type Reason string

// Reasons.
const (
	ReasonWatchOnly Reason = "watch_only" // a Watch device asked for what only an Owner may do
	ReasonAtMachine Reason = "at_machine" // only a window on the machine itself may do it
	ReasonNotRepo   Reason = "not_repo"   // the folder is in no git repository
)

// Error is why a method or a stream failed.
type Error struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
	Reason  Reason `json:"reason,omitempty"`
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Role is what a connection may do. It is wire's, which the secure channel
// shares.
type Role = wire.Role

// Roles. An owner may do everything a watcher may.
const (
	RoleOwner = wire.RoleOwner
	RoleWatch = wire.RoleWatch
)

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
