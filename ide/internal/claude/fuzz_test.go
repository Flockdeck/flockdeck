package claude

import (
	"encoding/json"
	"testing"
)

// FuzzHookPayload feeds a hook's request body, which any process holding the
// hook token can send, through what the host reads of it before it is kept.
func FuzzHookPayload(f *testing.F) {
	f.Add([]byte(`{"hook_event_name":"PermissionRequest","session_id":"s","tool_name":"Bash","tool_input":{"command":"ls"}}`))
	f.Add([]byte(`{"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"q"}],"answers":{}}}`))
	f.Add([]byte(`{"hook_event_name":"Notification","message":"m","tool_input":[[[1e999]]]}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > maxPayload {
			return
		}
		e, err := parse(body)
		if err != nil {
			return
		}
		requestKey(e.ToolName, e.rawInput)
		shown, _ := cardInput(e.rawInput)
		if b, err := json.Marshal(shown); err != nil || len(b) > maxInput {
			t.Fatalf("a card's input is %d bytes, past %d: %v", len(b), maxInput, err)
		}
	})
}
