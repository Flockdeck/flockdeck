package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/testiso"
	"github.com/jmwri/flockdeck/ui/help"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// root is the root of the repository, from this package's directory.
const root = "../.."

// An action or command the old interface has and the new one does not do must
// be replaced, cut or owned by a task. This is the test the whole tool is for:
// it fails with the name of the thing nobody has accounted for.
func TestEveryOldActionAndCommandIsAccountedFor(t *testing.T) {
	f, err := gather(root)
	if err != nil {
		t.Fatal(err)
	}
	_, _, problems := rows(f)
	for _, p := range problems {
		t.Error(p + "\n\tAdd it to cmd/parity/classify.go: cut with a reason, replaced by a command the new interface sends, or owned by a task, then run `go run ./cmd/parity -w`.")
	}
}

// commandWithoutAction are actions whose command the new interface sends, from a
// click, while the action's key is not run: the key table's selectTab is
// "Alt+1 … Alt+9", a range with no single binding, and the tab strip sends the
// command when a tab is pressed.
//
// changes is the same: the drawer's Changes tab sends the command when it opens,
// and the key that opens the tab is not wired yet.
var commandWithoutAction = map[string]bool{"selectTab": true, "changes": true}

// What is classified has to exist, or the table keeps lines for things that were
// renamed or removed. And a thing the new interface already does must not still
// be called cut.
func TestClassificationsNameRealThings(t *testing.T) {
	f, err := gather(root)
	if err != nil {
		t.Fatal(err)
	}
	for id := range keyVerdicts {
		if _, ok := help.Lookup(id); !ok {
			t.Errorf("classify.go classifies action %q, which is not in the key table", id)
		}
	}
	for name := range cmdVerdicts {
		if _, ok := f.OldCommands[name]; !ok {
			t.Errorf("classify.go classifies command %q, which the old interface does not send", name)
		}
	}
	for name, v := range cmdVerdicts {
		if f.NewCommands[name] {
			t.Errorf("command %q is classified (%v), but the new interface sends it: remove the line", name, v.Kind)
		}
	}
	for id := range keyVerdicts {
		if f.Implemented[id] {
			t.Errorf("action %q is classified, but the new shell runs it: remove the line", id)
		}
		// An action and the command of the same name are one feature. If the new
		// interface sends the command and the action is still waiting on a task,
		// one of the two lists is out of date.
		if f.NewCommands[id] && !f.Implemented[id] && !commandWithoutAction[id] {
			t.Errorf("action %q is not run by the new shell, but the new interface sends the command of the same name: the shell does not run the action, or the scan missed it", id)
		}
	}
}

// Every verdict says what it needs to: a cut has a reason, a planned thing a task
// of the board's form, a replaced one a command the new interface sends.
func TestVerdictsAreComplete(t *testing.T) {
	f, err := gather(root)
	if err != nil {
		t.Fatal(err)
	}
	task := regexp.MustCompile(`^T\d+ \(`)
	check := func(kind, name string, v Verdict) {
		switch v.Kind {
		case Cut:
			if strings.TrimSpace(v.Why) == "" {
				t.Errorf("%s %q is cut with no reason", kind, name)
			}
		case Planned:
			if !task.MatchString(v.To) {
				t.Errorf("%s %q is owned by %q, which is not a task of the form %q", kind, name, v.To, "T123 (title)")
			}
		case Replaced:
			if !f.NewCommands[v.To] {
				t.Errorf("%s %q is replaced by %q, which the new interface does not send", kind, name, v.To)
			}
		default:
			t.Errorf("%s %q has no kind", kind, name)
		}
	}
	for k, v := range keyVerdicts {
		check("action", k, v)
	}
	for k, v := range cmdVerdicts {
		check("command", k, v)
	}
}

// The intended cuts are the tiling, rearranging and broadcast the plan names, and
// the hint bar of tips the routing history button (T258) and the task board (T203), and nothing else. A cut that is not of those needs a decision, not a line here.
func TestOnlyTheIntendedCutsAreCut(t *testing.T) {
	allowed := []string{whyTiling, whyRearrange, whyBroadcast, whyHints, whyRoutingLog, whyTaskBoard}
	for _, set := range []map[string]Verdict{keyVerdicts, cmdVerdicts} {
		for name, v := range set {
			if v.Kind != Cut {
				continue
			}
			ok := false
			for _, a := range allowed {
				if strings.HasPrefix(v.Why, a) {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%q is cut for a reason that is not an intended cut: %q", name, v.Why)
			}
		}
	}
}

// The places the old interface builds a command name at run time are the ones
// this tool cannot read the names of. A new one means a command may be missing.
func TestDynamicCommandSitesAreTheKnownOnes(t *testing.T) {
	f, err := gather(root)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Clone(f.DynamicSites)
	want := slices.Clone(dynamicSites)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the old interface's dynamic command sites are\n\t%q\nclassify.go knows\n\t%q\nLook at the new site, add the names it can take to cmdVerdicts, and list it in dynamicSites.", got, want)
	}
}

// A mistake in the scan shows as a command the server has never heard of, or as
// too few of them.
func TestTheScanFindsWhatIsThere(t *testing.T) {
	f, err := gather(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.OldCommands) < 120 {
		t.Errorf("only %d old commands found", len(f.OldCommands))
	}
	if len(f.NewCommands) < 8 {
		t.Errorf("only %d new commands found: %v", len(f.NewCommands), f.NewCommands)
	}
	for _, want := range []string{
		// IMPLEMENTED in shell/app.js.
		"palette", "toggleRail", "projects", "nextRegion", "prevRegion", "help",
		// The actions block of shell/Live.js, written as `name: () => {`,
		// `name: () => send(...)` and `name: needPane(...)`.
		"nextNeedsYou", "prevNeedsYou", "managerBar", "newAgentTab", "newAgentTabChoose", "newShellTab", "startTeam",
		"nextTab", "prevTab", "moveTabLeft", "moveTabRight", "zoomPane", "restartPane", "lockPane", "closePane",
	} {
		if !f.Implemented[want] {
			t.Errorf("the scan does not find %q among the actions the new shell runs: %v", want, f.Implemented)
		}
	}
	known, err := serverKnows(root)
	if err != nil {
		t.Fatal(err)
	}
	for name := range f.OldCommands {
		if !known[name] {
			t.Errorf("the old interface sends %q, which no `case %q` in internal/server handles: a scan mistake, or a command with no handler", name, name)
		}
	}
	for name := range f.NewCommands {
		if !known[name] {
			t.Errorf("the new interface sends %q, which no `case %q` in internal/server handles", name, name)
		}
	}
}

// The scan has to find what it is built to find. These are the shapes of the
// old interface's sends, written out.
func TestScanCommandsReadsTheShapesItMeets(t *testing.T) {
	src := `
  send({ cmd: "one", id });
  ws.send(JSON.stringify({cmd:"two"}));
  // send({ cmd: "inComment" })
   * { cmd: "inDoc" }
  send({ cmd: kind === "a" ? "three" : "four", x: 1 });
  const c = { cmd: msg.resend, path };
  send({ cmd: 'five' });
`
	lits, dyn := scanCommands(src)
	if lits["one"] != 1 || lits["two"] != 1 {
		t.Errorf("literals %v", lits)
	}
	if _, ok := lits["inComment"]; ok {
		t.Error("a command in a comment was read as sent")
	}
	if _, ok := lits["inDoc"]; ok {
		t.Error("a command in a doc comment was read as sent")
	}
	want := []string{"'five' }", `kind === "a" ? "three" : "four"`, "msg.resend"}
	// The single-quoted name is reported as a site; its trailing text is not
	// part of the contract, so match on the start.
	if len(dyn) != 3 {
		t.Fatalf("dynamic sites %q, want %d", dyn, 3)
	}
	for _, w := range want[1:] {
		if !slices.Contains(dyn, w) {
			t.Errorf("dynamic sites %q lack %q", dyn, w)
		}
	}
	if !strings.HasPrefix(dyn[0], "'five'") {
		t.Errorf("a single-quoted name was not reported as a dynamic site: %q", dyn)
	}
}

// docs/parity.md is generated, and a copy that is out of date would say a thing
// is planned that is done.
func TestParityDocIsCurrent(t *testing.T) {
	want, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, outFile))
	if err != nil {
		t.Fatalf("%v\nrun `go run ./cmd/parity -w` from the repository root", err)
	}
	if strings.ReplaceAll(string(got), "\r\n", "\n") != want {
		t.Errorf("%s is out of date: run `go run ./cmd/parity -w` from the repository root", outFile)
	}
}

// The old interface is deleted, so its commands are the frozen list in
// oldcommands.txt. Every one stays a command the server handles, so the views the
// new interface lacks can be built on them without a server change; and the
// helper and server-supplied commands are on that list and handled too.
func TestNoServerCommandOfTheOldInterfaceWasDropped(t *testing.T) {
	f, err := gather(root)
	if err != nil {
		t.Fatal(err)
	}
	known, err := serverKnows(root)
	if err != nil {
		t.Fatal(err)
	}
	for name := range f.OldCommands {
		if !known[name] {
			t.Errorf("the old interface sent %q and the server no longer handles it. The missing views are meant to be added back on the server commands, so keep it; if it was removed on purpose, take it off oldcommands.txt and its verdict off classify.go and say why in the PR.", name)
		}
	}
	for _, name := range helperCommands {
		if _, ok := f.OldCommands[name]; !ok {
			t.Errorf("helperCommands lists %q, which is not on the old interface's list", name)
		}
		if !known[name] {
			t.Errorf("helperCommands lists %q, which the server does not handle", name)
		}
	}
	for _, name := range serverSuppliedCommands {
		if !known[name] {
			t.Errorf("serverSuppliedCommands lists %q, which the server does not handle", name)
		}
	}
	for _, name := range blocksRetirement {
		if _, ok := f.OldCommands[name]; !ok {
			t.Errorf("blocksRetirement lists %q, which the old interface does not send", name)
		}
	}
}

// The safety and security controls have a section of their own in the generated
// file, naming the owner and the task that must wait for them.
func TestRetirementGateIsInTheDoc(t *testing.T) {
	out, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(out, "## Safety and security controls")
	if !ok {
		t.Fatal("the generated file has no section for the safety and security controls")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	if !strings.Contains(section, "T162") {
		t.Error("the section does not name T162")
	}
	for _, n := range blocksRetirement {
		line := ""
		for _, l := range strings.Split(section, "\n") {
			if strings.HasPrefix(l, "| `"+n+"` |") {
				line = l
			}
		}
		if line == "" || !strings.Contains(line, "T143") || !strings.Contains(line, "T162") {
			t.Errorf("%s has no row naming its owner and T162: %q", n, line)
		}
	}
}

// The gaps the new interface ships with are pinned. A command that gets built
// leaves the planned list and a new gap enters it, and either way this list is
// changed in the same PR, so nobody is surprised by what is missing.
func TestKnownGapsArePinned(t *testing.T) {
	f, err := gather(root)
	if err != nil {
		t.Fatal(err)
	}
	keyRows, cmdRows, _ := rows(f)
	var planned []string
	for _, r := range append(keyRows, cmdRows...) {
		if r.Status == "planned" {
			planned = append(planned, r.Name)
		}
	}
	slices.Sort(planned)
	want := []string{
		"ghChecks", "ghInstall", "ghIssue", "ghIssueComment", "ghIssueCreate", "ghIssues", "ghLogin", "ghLoginCancel", "ghLogout",
		"ghPR", "ghPRComment", "ghPRCreate", "ghPRs", "ghStatus",
	}
	if !slices.Equal(planned, want) {
		t.Errorf("planned (not yet in the new interface) is\n\t%q\nwant\n\t%q\nIf one was built, remove it here; if a gap was added, name it in knownGaps in classify.go too.", planned, want)
	}
	out, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range knownGaps {
		if !strings.Contains(out, g.What) {
			t.Errorf("the generated file does not name the gap %q", g.What)
		}
	}
	for _, must := range []string{"GitHub view", "Recording a structured pane", "Phone team view", "Tips bar", "Tiling"} {
		found := false
		for _, g := range knownGaps {
			found = found || g.What == must
		}
		if !found {
			t.Errorf("knownGaps lacks %q", must)
		}
	}
}
