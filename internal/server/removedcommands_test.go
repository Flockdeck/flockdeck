package server

import (
	"strings"
	"testing"
	"time"
)

// removedTaskCommands are the commands API 2.0 removed with the task board.
var removedTaskCommands = []string{
	"taskAdd", "taskAssign", "taskBranch", "taskDepends", "taskEstimate", "taskGet",
	"taskList", "taskNote", "taskPrune", "taskStatus", "taskTeam",
}

// A removed command is not known: the control socket answers it as it answers any
// name it has never had, with an "unsupported" that names it, and does nothing
// else. Before 2.0 each of these was handled, and refused with a teamResult when
// it had no project to run in.
func TestRemovedTaskCommandsAreUnknownAndAnsweredUnsupported(t *testing.T) {
	srv, _ := newTestServer(t)
	conn := dialControl(t, srv)
	nextHello(t, conn)
	for _, name := range removedTaskCommands {
		if isKnownCommand(name) {
			t.Errorf("%s is still a known command", name)
		}
		sendCmd(t, conn, command{Cmd: name, Root: "/r", ID: "T1", Req: "r-" + name})
		m := nextOfType(t, conn, "unsupported")
		if m["cmd"] != name {
			t.Errorf("%s was answered %v", name, m)
		}
		if s, _ := m["text"].(string); !strings.Contains(s, name) {
			t.Errorf("%s: the sentence is %q", name, s)
		}
	}
	if !noneOfType(conn, "teamResult", 300*time.Millisecond) {
		t.Error("a removed command was answered as a team command")
	}
}
