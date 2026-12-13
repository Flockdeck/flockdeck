// Command spawnclaude is a Claude Code that starts one helper. A session whose
// role may start helpers is given --mcp-config; spawnclaude reads the
// endpoint and session from it, as Flockdeck's own MCP server would, and asks
// the host once for the helper SPAWN_ARGS describes, writing the answer to
// SPAWN_REPLY. The first session to get there makes the reply file, so the
// helper, which inherits the same environment, asks for nothing. Otherwise it
// waits for its input to end, as an idle session's claude does.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
)

func main() {
	args := os.Args[1:]
	if slices.Contains(args, "--version") {
		fmt.Println("2.1.300 (Claude Code)")
		return
	}
	if i := slices.Index(args, "--mcp-config"); i >= 0 && i+1 < len(args) {
		spawn(args[i+1])
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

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
	flag := func(name string) string {
		if i := slices.Index(a, name); i >= 0 && i+1 < len(a) {
			return a[i+1]
		}
		return ""
	}
	body, _ := json.Marshal(map[string]json.RawMessage{"tool": json.RawMessage(`"spawn"`), "arguments": json.RawMessage(os.Getenv("SPAWN_ARGS"))})
	req, err := http.NewRequest(http.MethodPost, flag("--endpoint")+"?session="+flag("--session"), bytes.NewReader(body))
	if err != nil {
		fmt.Fprintln(reply, "error:", err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("FLOCKDECK_HOOK_TOKEN"))
	req.Header.Set("Flockdeck-Launch", os.Getenv("FLOCKDECK_LAUNCH"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(reply, "error:", err)
		return
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	fmt.Fprintf(reply, "%d %s", resp.StatusCode, out)
}
