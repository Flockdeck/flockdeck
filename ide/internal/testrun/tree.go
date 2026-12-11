package testrun

import (
	"encoding/json"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
)

// event is a line of go test -json, as test2json writes it.
type event struct {
	Action     string  `json:"Action"`
	Package    string  `json:"Package"`
	ImportPath string  `json:"ImportPath"` // build-output and build-fail name the package so
	Test       string  `json:"Test"`
	Elapsed    float64 `json:"Elapsed"`
	Output     string  `json:"Output"`
}

// tail is the end of some output, at most proto.MaxTestOutput.
type tail struct {
	text []byte
	cut  bool
}

func (t *tail) add(s string) {
	t.text = append(t.text, s...)
	if over := len(t.text) - proto.MaxTestOutput; over > 0 {
		t.text, t.cut = append(t.text[:0:0], t.text[over:]...), true
	}
}

type node struct {
	proto.TestNode
	out tail
}

// tree is a run's packages, tests and subtests, built from go test's events.
type tree struct {
	nodes []*node
	byKey map[string]*node
	// loose is what was written outside any package, such as build errors.
	loose tail
	// read counts the output taken, which stops at proto.MaxTestRunOutput.
	read int
	full bool // nodes stopped at proto.MaxTestNodes
}

func newTree() *tree { return &tree{byKey: map[string]*node{}} }

// feed reads one line of go test's output: an event, or text it wrote itself.
func (t *tree) feed(line string) {
	var e event
	if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &e) != nil || e.Action == "" {
		t.output(&t.loose, line+"\n")
		return
	}
	if e.Package == "" {
		e.Package = e.ImportPath
	}
	if e.Package == "" {
		t.output(&t.loose, e.Output)
		return
	}
	n := t.find(e.Package, e.Test)
	if n == nil {
		return
	}
	switch e.Action {
	case "start", "run", "cont":
		n.State = proto.TestRunning
	case "pass":
		n.State, n.Elapsed = proto.TestPassed, int(e.Elapsed*1000)
	case "fail", "build-fail":
		n.State, n.Elapsed = proto.TestFailed, int(e.Elapsed*1000)
	case "skip":
		n.State, n.Elapsed = proto.TestSkipped, int(e.Elapsed*1000)
	case "output", "build-output":
		t.output(&n.out, e.Output)
	}
}

func (t *tree) output(to *tail, s string) {
	if t.read+len(s) > proto.MaxTestRunOutput {
		to.cut = true
		return
	}
	t.read += len(s)
	to.add(s)
}

// find is a package's or test's node, made with its parents if new; nil when
// the tree is full.
func (t *tree) find(pkg, test string) *node {
	key := pkg + "\x00" + test
	if n, ok := t.byKey[key]; ok {
		return n
	}
	parent := 0
	if test != "" {
		up := ""
		if i := strings.LastIndexByte(test, '/'); i > 0 {
			up = test[:i]
		}
		p := t.find(pkg, up)
		if p == nil {
			return nil
		}
		parent = p.ID
	}
	if len(t.nodes) >= proto.MaxTestNodes {
		t.full = true
		return nil
	}
	n := &node{TestNode: proto.TestNode{ID: len(t.nodes) + 1, Parent: parent, Package: pkg, Test: test, State: proto.TestRunning}}
	t.nodes = append(t.nodes, n)
	t.byKey[key] = n
	return n
}

// end marks what never finished as stopped, once go test has ended.
func (t *tree) end() {
	for _, n := range t.nodes {
		if n.State == proto.TestRunning {
			n.State = proto.TestStopped
		}
	}
}

// counts is how many tests and subtests are in each state.
func (t *tree) counts() proto.TestCounts {
	var c proto.TestCounts
	for _, n := range t.nodes {
		if n.Test == "" {
			continue
		}
		switch n.State {
		case proto.TestPassed:
			c.Passed++
		case proto.TestFailed:
			c.Failed++
		case proto.TestSkipped:
			c.Skipped++
		case proto.TestRunning:
			c.Running++
		}
	}
	return c
}

// listed is the nodes as the methods give them.
func (t *tree) listed() []proto.TestNode {
	out := make([]proto.TestNode, len(t.nodes))
	for i, n := range t.nodes {
		out[i] = n.TestNode
	}
	return out
}

// outputOf is a node's output, or with 0 what was written outside packages.
func (t *tree) outputOf(id int) (proto.TestOutput, bool) {
	o := &t.loose
	if id != 0 {
		if id < 1 || id > len(t.nodes) {
			return proto.TestOutput{}, false
		}
		o = &t.nodes[id-1].out
	}
	return proto.TestOutput{Text: string(o.text), Cut: o.cut}, true
}
