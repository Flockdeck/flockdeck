// Command fakeclaude is a Claude Code for tests that drive a host. It says a
// version new enough to run, and then does what a real one does as it starts:
//
//   - it keeps its conversation where Claude Code does, as
//     <config>/projects/<folder>/<id>.jsonl, config being CLAUDE_CONFIG_DIR
//     or <home>/.claude, so that the host resumes it;
//   - it sends the SessionStart hook its --settings name to the host, with
//     the conversation's id;
//   - with FAKE_LAUNCHES set, it adds a line to that file saying what it was
//     started with: its process id, folder and arguments, as a launch;
//   - given --mcp-config, as a session that may start helpers is, and with
//     SPAWN_REPLY set, the first such session to get there asks the host for
//     the helper SPAWN_ARGS describes and writes the answer to SPAWN_REPLY.
//
// It then waits for its input to end, as an idle session's claude does, and
// ends when /exit is typed.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
)

// Launch is the line FAKE_LAUNCHES gets for each start.
type Launch struct {
	PID  int      `json:"pid"`
	Dir  string   `json:"dir"`
	Args []string `json:"args"`
}

func main() {
	args := os.Args[1:]
	if slices.Contains(args, "--version") {
		fmt.Println("2.1.300 (Claude Code)")
		return
	}
	flag := func(name string) string { return value(args, name) }
	dir, _ := os.Getwd()
	conversation := flag("--session-id")
	if r := flag("--resume"); r != "" && !slices.Contains(args, "--fork-session") {
		conversation = r
	}
	keep(dir, conversation)
	if path := os.Getenv("FAKE_LAUNCHES"); path != "" {
		line, _ := json.Marshal(Launch{PID: os.Getpid(), Dir: dir, Args: args})
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.Write(append(line, '\n'))
			_ = f.Close()
		}
	}
	if settings := flag("--settings"); settings != "" {
		started(settings, dir, conversation)
	}
	if config := flag("--mcp-config"); config != "" {
		spawn(config)
	}
	waitForExit(os.Stdin)
}

// waitForExit reads what is typed until its input ends, or /exit is typed,
// which ends Claude Code as the user means it to.
func waitForExit(in io.Reader) {
	var typed []byte
	buf := make([]byte, 256)
	for {
		n, err := in.Read(buf)
		typed = append(typed, buf[:n]...)
		if bytes.Contains(typed, []byte("/exit")) || err != nil {
			return
		}
		if len(typed) > 64 {
			typed = typed[len(typed)-64:]
		}
	}
}

// keep stores the conversation where Claude Code would, named as it names the
// folder of a directory's conversations.
func keep(dir, id string) {
	config := os.Getenv("CLAUDE_CONFIG_DIR")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		config = filepath.Join(home, ".claude")
	}
	if id == "" {
		return
	}
	name := []byte(dir)
	for i, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			name[i] = '-'
		}
	}
	folder := filepath.Join(config, "projects", string(name))
	path := filepath.Join(folder, id+".jsonl")
	if _, err := os.Stat(path); err == nil {
		return
	}
	_ = os.MkdirAll(folder, 0o700)
	_ = os.WriteFile(path, []byte(`{"type":"user","message":{"role":"user","content":"hello"}}`+"\n"), 0o600)
}

// started sends the SessionStart hook to the endpoint and session the hook
// command in the settings names, as that command would. It does not run the
// command: under a host in a test process, that is the test binary.
func started(settings, dir, conversation string) {
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Args []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	data, err := os.ReadFile(settings)
	if err != nil || json.Unmarshal(data, &s) != nil || len(s.Hooks["SessionStart"]) == 0 || len(s.Hooks["SessionStart"][0].Hooks) == 0 {
		return
	}
	a := s.Hooks["SessionStart"][0].Hooks[0].Args
	payload, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "session_id": conversation, "cwd": dir, "source": "startup"})
	post(value(a, "--endpoint")+"?session="+value(a, "--session"), payload)
}

// post sends body to the host with the token and launch id of the session's
// environment, and returns the answer.
func post(url string, body []byte) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("FLOCKDECK_HOOK_TOKEN"))
	req.Header.Set("Flockdeck-Launch", os.Getenv("FLOCKDECK_LAUNCH"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out, nil
}

// value is what follows name in args.
func value(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// spawn asks the host once for a helper, as Flockdeck's own MCP server would,
// with the endpoint and session the --mcp-config names.
func spawn(config string) {
	reply, err := os.OpenFile(os.Getenv("SPAWN_REPLY"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	defer reply.Close()
	var c struct {
		MCPServers map[string]struct {
			Args []string `json:"args"`
		} `json:"mcpServers"`
	}
	data, err := os.ReadFile(config)
	if err == nil {
		err = json.Unmarshal(data, &c)
	}
	if err != nil {
		fmt.Fprintln(reply, "error:", err)
		return
	}
	a := c.MCPServers["flockdeck"].Args
	body, _ := json.Marshal(map[string]json.RawMessage{"tool": json.RawMessage(`"spawn"`), "arguments": json.RawMessage(os.Getenv("SPAWN_ARGS"))})
	code, out, err := post(value(a, "--endpoint")+"?session="+value(a, "--session"), body)
	if err != nil {
		fmt.Fprintln(reply, "error:", err)
		return
	}
	fmt.Fprintf(reply, "%d %s", code, out)
}
