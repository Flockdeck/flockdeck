package spawn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Path is where the host serves the tools.
const Path = "/spawn"

type call struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

type reply struct {
	Text    string `json:"text"`
	IsError bool   `json:"isError,omitempty"`
}

// Handler receives tool calls. The token proves the caller is a session's
// process, and the launch id which one.
func (t *Team) Handler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !api.HasBearer(r, token) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		parent, err := t.sessions.Caller(r.URL.Query().Get("session"), r.Header.Get(api.LaunchHeader))
		if err != nil || !t.MaySpawn(parent.RoleID) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var c call
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&c); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var out reply
		if out.Text, err = t.tool(r.Context(), parent.ID, c, func(a SpawnArgs) (string, error) {
			return t.Spawn(r.Context(), parent, a)
		}); err != nil {
			out = reply{Text: err.Error(), IsError: true}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
}

func (t *Team) tool(ctx context.Context, parentID string, c call, spawn func(SpawnArgs) (string, error)) (string, error) {
	bad := errors.New("bad arguments")
	switch c.Tool {
	case "spawn":
		var a SpawnArgs
		if json.Unmarshal(c.Arguments, &a) != nil {
			return "", bad
		}
		id, err := spawn(a)
		if err != nil {
			return "", err
		}
		return "Started helper " + id, nil
	case "wait":
		var a struct {
			IDs     []string `json:"ids"`
			Timeout int      `json:"timeout"` // seconds
		}
		if json.Unmarshal(c.Arguments, &a) != nil {
			return "", bad
		}
		return t.Wait(ctx, parentID, a.IDs, time.Duration(max(0, min(a.Timeout, int(maxWait/time.Second))))*time.Second)
	case "result":
		var a struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(c.Arguments, &a) != nil {
			return "", bad
		}
		return t.Result(parentID, a.ID)
	}
	return "", errors.New("no such tool")
}

const tools = `[
{"name":"spawn","description":"Start a helper Claude session on a task. The user is asked first unless they turned that off. Returns the helper's id at once.","inputSchema":{"type":"object","properties":{"task":{"type":"string","description":"The helper's first prompt"},"worktree":{"type":"string","description":"Name of a new branch to give the helper its own working tree. Empty shares this folder."},"repos":{"type":"array","items":{"type":"string"},"description":"In a project folder that holds several git repositories, the ones the worktree is of, as paths in the folder, such as api or libs/shared. Name several to give the helper the branch in each, in one folder laid out as the project folder is. Empty uses this session's repository, or the one holding the file it changed last."},"model":{"type":"string","description":"Model for the helper; empty uses the role's, or else the one this session runs on"},"provider":{"type":"string","description":"Provider to run the helper on, by name or id, such as a local model the user set up; empty uses the role's, or else the one this session runs on"},"role":{"type":"string","description":"Role id; worker if empty"}},"required":["task"]}},
{"name":"wait","description":"Wait until one of your helpers finishes, runs out of Claude usage, needs the user or exits. Returns the final answers of those that stopped, and when a limited one resets.","inputSchema":{"type":"object","properties":{"ids":{"type":"array","items":{"type":"string"},"description":"Helper ids; every helper if empty"},"timeout":{"type":"integer","description":"Seconds, at most 540"}}}},
{"name":"result","description":"A helper's state, final answer, branch, commits and changed files.","inputSchema":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}}
]`

// RunMCP is the `flockdeck mcp` command: an MCP server on stdin and stdout that
// hands each tool call to the host.
func RunMCP(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", "", "")
	session := fs.String("session", "", "")
	if fs.Parse(args) != nil {
		return 2
	}
	host, ok := api.ToHost(*endpoint, *session)
	if !ok {
		return 2
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu      sync.Mutex
		calls   sync.WaitGroup
		cancels = map[string]context.CancelFunc{}
	)
	send := func(id json.RawMessage, key string, value any) {
		b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, key: value})
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_, _ = stdout.Write(append(b, '\n'))
	}
	in := bufio.NewReader(stdin)
	for {
		line, err := readLine(in, maxLine)
		if errors.Is(err, errLineTooLong) {
			// The id cannot be read from what was cut, so the error has none;
			// the server stays up for the calls that follow.
			send(json.RawMessage("null"), "error", map[string]any{"code": -32600, "message": "the request is over 1 MB"})
			continue
		}
		if err != nil && len(line) == 0 {
			break
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string          `json:"protocolVersion"`
				Name            string          `json:"name"`
				Arguments       json.RawMessage `json:"arguments"`
				RequestID       json.RawMessage `json:"requestId"`
			} `json:"params"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		if m.ID == nil {
			if m.Method == "notifications/cancelled" {
				mu.Lock()
				if stop := cancels[string(m.Params.RequestID)]; stop != nil {
					stop()
				}
				mu.Unlock()
			}
			continue
		}
		switch m.Method {
		case "initialize":
			send(m.ID, "result", map[string]any{
				"protocolVersion": m.Params.ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "flockdeck", "version": "1"},
			})
		case "ping":
			send(m.ID, "result", map[string]any{})
		case "tools/list":
			send(m.ID, "result", map[string]any{"tools": json.RawMessage(tools)})
		case "tools/call":
			callCtx, stop := context.WithCancel(ctx)
			mu.Lock()
			cancels[string(m.ID)] = stop
			mu.Unlock()
			calls.Add(1)
			go func(id json.RawMessage, c call) {
				defer guard.Recover("a helper tool call")
				defer calls.Done()
				defer stop()
				out := forward(callCtx, host, c)
				mu.Lock()
				delete(cancels, string(id))
				mu.Unlock()
				send(id, "result", map[string]any{"content": []any{map[string]any{"type": "text", "text": out.Text}}, "isError": out.IsError})
			}(m.ID, call{Tool: m.Params.Name, Arguments: m.Params.Arguments})
		default:
			send(m.ID, "error", map[string]any{"code": -32601, "message": "method not found"})
		}
	}
	// Claude has gone: nothing is left to answer.
	cancel()
	calls.Wait()
	return 0
}

// maxLine is the longest request line RunMCP reads.
const maxLine = 1 << 20

var errLineTooLong = errors.New("line too long")

// readLine returns the next line without its end. A line over limit is read
// to its end and dropped, with errLineTooLong.
func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	long := false
	for {
		part, err := r.ReadSlice('\n')
		if !long {
			if len(line)+len(part) > limit+2 { // the end may be \r\n
				line, long = nil, true
			} else {
				line = append(line, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if long {
			return nil, errLineTooLong
		}
		return bytes.TrimRight(line, "\r\n"), err
	}
}

func forward(ctx context.Context, host api.HostTarget, c call) reply {
	failed := reply{Text: "Flockdeck could not be reached", IsError: true}
	if len(c.Arguments) == 0 {
		c.Arguments = json.RawMessage("{}")
	}
	body, err := json.Marshal(c)
	if err != nil {
		return failed
	}
	res, err := host.Post(ctx, "", body)
	if err != nil {
		return failed
	}
	defer res.Body.Close()
	var out reply
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out) != nil {
		return reply{Text: "Flockdeck refused this call", IsError: true}
	}
	return out
}
