package team

import (
	"reflect"
	"strings"
	"testing"
)

func pane(id, parent, role, activity string) GraphPane {
	return GraphPane{ID: id, Parent: parent, Role: role, Name: id, Activity: activity, Status: activity}
}

func TestBuildGraphNestedTeam(t *testing.T) {
	g := BuildGraph([]GraphPane{
		pane("m", "", "manager", "idle"),
		pane("p", "m", "planner", "idle"),
		pane("w", "p", "worker", "idle"),
		pane("h", "w", "", "idle"),
	})

	if len(g.Teams) != 1 {
		t.Fatalf("teams = %+v, want one", g.Teams)
	}
	if got, want := g.Teams[0].Members, []string{"m", "p", "w", "h"}; !reflect.DeepEqual(got, want) {
		t.Errorf("members = %v, want %v", got, want)
	}
	for _, n := range g.Nodes {
		if n.Team != "m" {
			t.Errorf("node %s: team %q", n.Pane, n.Team)
		}
	}
	w, _ := g.Node("w")
	if w.Parent != "p" || !reflect.DeepEqual(w.Children, []string{"h"}) {
		t.Errorf("w parent %q children %v", w.Parent, w.Children)
	}
	if len(g.Solo) != 0 {
		t.Errorf("solo = %v, want none", g.Solo)
	}
}

func TestBuildGraphTwoTeamsAndSolo(t *testing.T) {
	g := BuildGraph([]GraphPane{
		pane("m1", "", "manager", "idle"),
		pane("a", "m1", "worker", "idle"),
		pane("m2", "", "manager", "idle"),
		pane("lone", "", "", "idle"),
		pane("sh", "", "", "idle"),
		pane("lead", "", "", "idle"),
		pane("b", "lead", "", "idle"),
	})

	var ids []string
	for _, tm := range g.Teams {
		ids = append(ids, tm.ID)
	}
	// A manager alone is still a team; a non-manager root needs a child.
	if want := []string{"m1", "m2", "lead"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("team ids = %v, want %v", ids, want)
	}
	if want := []string{"lone", "sh"}; !reflect.DeepEqual(g.Solo, want) {
		t.Errorf("solo = %v, want %v", g.Solo, want)
	}
	if a, _ := g.Node("a"); a.Team != "m1" {
		t.Errorf("a team = %q", a.Team)
	}
	if b, _ := g.Node("b"); b.Team != "lead" {
		t.Errorf("b team = %q", b.Team)
	}
	if l, _ := g.Node("lone"); l.Team != "" {
		t.Errorf("lone = %+v", l)
	}
}

func TestBuildGraphOrphan(t *testing.T) {
	g := BuildGraph([]GraphPane{
		pane("o", "gone", "worker", "idle"),
		pane("c", "o", "", "idle"),
		pane("x", "gone", "", "idle"),
	})

	o, _ := g.Node("o")
	if !o.Orphaned || o.Parent != "" || o.Team != "o" {
		t.Errorf("o = %+v, want an orphaned root of its own team", o)
	}
	if c, _ := g.Node("c"); c.Team != "o" || c.Orphaned {
		t.Errorf("c = %+v", c)
	}
	// An orphan with no children and no manager role is solo, still flagged.
	if x, _ := g.Node("x"); !x.Orphaned || x.Team != "" {
		t.Errorf("x = %+v", x)
	}
	if !reflect.DeepEqual(g.Solo, []string{"x"}) {
		t.Errorf("solo = %v", g.Solo)
	}
}

func TestBuildGraphParentLoop(t *testing.T) {
	g := BuildGraph([]GraphPane{
		pane("a", "b", "", "idle"),
		pane("b", "a", "", "idle"),
		pane("c", "b", "", "idle"),
		pane("self", "self", "", "idle"),
	})

	// The loop is cut at a, its first pane. a becomes the root, b hangs below it
	// and c below b.
	a, _ := g.Node("a")
	if a.Parent != "" || !a.Orphaned || a.Team != "a" || !reflect.DeepEqual(a.Children, []string{"b"}) {
		t.Errorf("a = %+v", a)
	}
	b, _ := g.Node("b")
	if b.Parent != "a" || b.Team != "a" || !reflect.DeepEqual(b.Children, []string{"c"}) {
		t.Errorf("b = %+v", b)
	}
	if c, _ := g.Node("c"); c.Team != "a" {
		t.Errorf("c = %+v", c)
	}
	if want := []GraphTeam{{ID: "a", Root: "a", Members: []string{"a", "b", "c"}}}; !reflect.DeepEqual(g.Teams, want) {
		t.Errorf("teams = %+v", g.Teams)
	}
	// A pane that is its own parent is an orphaned solo pane.
	if s, _ := g.Node("self"); !s.Orphaned || s.Team != "" || len(s.Children) != 0 {
		t.Errorf("self = %+v", s)
	}
	if !reflect.DeepEqual(g.Solo, []string{"self"}) {
		t.Errorf("solo = %v", g.Solo)
	}
	// Nobody is waiting on a loop partner that is only a parent.
	if w := a.WaitingOn.Kind; w != WaitNone {
		t.Errorf("a waits on %s", w)
	}
}

func TestBuildGraphDuplicateIDs(t *testing.T) {
	g := BuildGraph([]GraphPane{
		pane("a", "", "", "idle"),
		pane("a", "", "", "idle"),
		pane("m", "", "manager", "idle"),
	})
	if len(g.Nodes) != 2 || !reflect.DeepEqual(g.Solo, []string{"a"}) {
		t.Errorf("nodes %d solo %v", len(g.Nodes), g.Solo)
	}
}

func TestBuildGraphManagerWithParent(t *testing.T) {
	g := BuildGraph([]GraphPane{
		pane("top", "", "manager", "idle"),
		pane("sub", "top", "manager", "idle"),
		pane("w", "sub", "worker", "idle"),
	})
	if len(g.Teams) != 1 || g.Teams[0].ID != "top" {
		t.Fatalf("teams = %+v, want one rooted at top", g.Teams)
	}
	if n, _ := g.Node("w"); n.Team != "top" {
		t.Errorf("w = %+v", n)
	}
}

func TestWaitingOnAcrossTeams(t *testing.T) {
	ps := []GraphPane{
		pane("m1", "", "manager", "idle"),
		pane("a", "m1", "worker", "idle"),
		pane("m2", "", "manager", "idle"),
		pane("b", "m2", "worker", "working"),
	}
	g := BuildGraph(ps)
	for pane, want := range map[string]string{"m1": WaitNone, "a": WaitNone, "m2": WaitHelpers, "b": WaitNone} {
		if n, _ := g.Node(pane); n.WaitingOn.Kind != want {
			t.Errorf("%s waits on %s, want %s", pane, n.WaitingOn.Kind, want)
		}
	}
}

func TestBuildGraphEmpty(t *testing.T) {
	g := BuildGraph(nil)
	if g.Teams == nil || g.Nodes == nil || g.Solo == nil {
		t.Errorf("nil slice in %+v; they should encode as []", g)
	}
}

func TestWaitingOn(t *testing.T) {
	long := strings.Repeat("é", 300)
	prompt := func(p GraphPane, text string) GraphPane {
		p.HasPrompt, p.PromptText = true, text
		return p
	}
	failed := func(p GraphPane) GraphPane { p.Failed, p.Exited = true, true; return p }
	exited := func(p GraphPane) GraphPane { p.Exited = true; return p }

	tests := []struct {
		name  string
		panes []GraphPane
		pane  string
		want  WaitingOn
		clipN int // when set, the text must be exactly this many runes
	}{
		{
			name:  "user permission",
			panes: []GraphPane{prompt(pane("a", "", "", "waiting"), "rm -rf build")},
			pane:  "a", want: WaitingOn{Kind: WaitUser, Text: "rm -rf build"},
		},
		{
			name:  "user blocked",
			panes: []GraphPane{prompt(pane("a", "", "", "blocked"), "Which branch?")},
			pane:  "a", want: WaitingOn{Kind: WaitUser, Text: "Which branch?"},
		},
		{
			name:  "user text clipped",
			panes: []GraphPane{prompt(pane("a", "", "", "waiting"), long)},
			pane:  "a", want: WaitingOn{Kind: WaitUser}, clipN: MaxWaitText,
		},
		{
			name:  "waiting without a prompt is not the user",
			panes: []GraphPane{pane("a", "", "", "waiting")},
			pane:  "a", want: WaitingOn{Kind: WaitNone},
		},
		{
			name:  "down exited",
			panes: []GraphPane{exited(pane("a", "", "", "exited"))},
			pane:  "a", want: WaitingOn{Kind: WaitDown, Text: "exited", Ref: "a"},
		},
		{
			name:  "down failed",
			panes: []GraphPane{failed(pane("a", "", "", "failed"))},
			pane:  "a", want: WaitingOn{Kind: WaitDown, Text: "failed", Ref: "a"},
		},
		{
			name: "exited and failed helpers are not busy",
			panes: []GraphPane{
				pane("m", "", "manager", "idle"),
				func() GraphPane { p := pane("h1", "m", "", "working"); p.Exited = true; return p }(),
				func() GraphPane { p := pane("h2", "m", "", "waiting"); p.Failed = true; return p }(),
			},
			pane: "m", want: WaitingOn{Kind: WaitNone},
		},
		{
			name:  "control characters are removed",
			panes: []GraphPane{prompt(pane("a", "", "", "waiting"), "ls\x1b[31m\n\tdone")},
			pane:  "a", want: WaitingOn{Kind: WaitUser, Text: "ls [31m done"},
		},
		{
			name: "helpers working",
			panes: []GraphPane{
				pane("m", "", "manager", "idle"),
				pane("h1", "m", "", "idle"),
				pane("h2", "m", "", "working"),
				pane("h3", "m", "", "waiting"),
			},
			pane: "m", want: WaitingOn{Kind: WaitHelpers, Text: "2 helpers are busy", Ref: "h2"},
		},
		{
			name: "one helper",
			panes: []GraphPane{
				pane("m", "", "manager", "idle"),
				pane("h", "m", "", "working"),
			},
			pane: "m", want: WaitingOn{Kind: WaitHelpers, Text: "1 helper is busy", Ref: "h"},
		},
		{
			name: "only direct children count",
			panes: []GraphPane{
				pane("m", "", "manager", "idle"),
				pane("p", "m", "", "idle"),
				pane("h", "p", "", "working"),
			},
			pane: "m", want: WaitingOn{Kind: WaitNone},
		},
		{
			name: "down beats a leftover prompt",
			panes: []GraphPane{func() GraphPane {
				p := pane("a", "", "", "waiting")
				p.HasPrompt, p.PromptText, p.Exited = true, "ok?", true
				return p
			}()},
			pane: "a", want: WaitingOn{Kind: WaitDown, Text: "exited", Ref: "a"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := BuildGraph(tc.panes)
			n, ok := g.Node(tc.pane)
			if !ok {
				t.Fatalf("no node for %s", tc.pane)
			}
			got := n.WaitingOn
			if tc.clipN > 0 {
				if c := len([]rune(got.Text)); c != tc.clipN {
					t.Errorf("text has %d runes, want %d", c, tc.clipN)
				}
				got.Text = ""
			}
			if got != tc.want {
				t.Errorf("waiting on = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestBuildGraphLeavesInputAlone(t *testing.T) {
	panes := []GraphPane{pane("m", "", "manager", "idle"), pane("a", "m", "", "working")}
	before := append([]GraphPane(nil), panes...)
	BuildGraph(panes)
	if !reflect.DeepEqual(panes, before) {
		t.Errorf("panes changed: %+v", panes)
	}
}
