package testrun

import (
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
)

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
	// parts is the test's name, a part for each level: one for a top-level test.
	parts []string
	out   tail
}

// tree is a run's packages, tests and subtests, built from a test command's
// output by the reader of its kind. sep joins the parts of a test's name.
type tree struct {
	nodes []*node
	byKey map[string]*node
	// loose is what was written outside any package, such as build errors.
	loose tail
	// read counts the output taken, which stops at proto.MaxTestRunOutput.
	read int
	full bool // nodes stopped at proto.MaxTestNodes
	sep  string
}

func newTree(sep string) *tree { return &tree{byKey: map[string]*node{}, sep: sep} }

func (t *tree) output(to *tail, s string) {
	if t.read+len(s) > proto.MaxTestRunOutput {
		to.cut = true
		return
	}
	t.read += len(s)
	to.add(s)
}

// find is a package's node, or with parts a test's, made with its parents
// if new; nil when the tree is full.
func (t *tree) find(pkg string, parts []string) *node {
	key := pkg + "\x00" + strings.Join(parts, "\x00")
	if n, ok := t.byKey[key]; ok {
		return n
	}
	parent, name := 0, pkg
	if len(parts) > 0 {
		p := t.find(pkg, parts[:len(parts)-1])
		if p == nil {
			return nil
		}
		parent, name = p.ID, parts[len(parts)-1]
	}
	if len(t.nodes) >= proto.MaxTestNodes {
		t.full = true
		return nil
	}
	n := &node{TestNode: proto.TestNode{ID: len(t.nodes) + 1, Parent: parent, Package: pkg, Test: strings.Join(parts, t.sep), Name: name, State: proto.TestRunning}, parts: slices.Clone(parts)}
	t.nodes = append(t.nodes, n)
	t.byKey[key] = n
	return n
}

// lookup is the node of a package, or of a test by its full name, if listed.
func (t *tree) lookup(pkg, test string) *node {
	for _, n := range t.nodes {
		if n.Package == pkg && n.Test == test {
			return n
		}
	}
	return nil
}

// rollUp gives a node still running whose children have all ended the
// state they add up to: failed if one failed, else passed if one passed.
// Readers whose output says how tests went but not their suites use it.
func (t *tree) rollUp() {
	for i := len(t.nodes) - 1; i >= 0; i-- {
		n := t.nodes[i]
		if n.State != proto.TestRunning {
			continue
		}
		seen := map[string]bool{}
		for _, c := range t.nodes[i+1:] {
			if c.Parent == n.ID {
				seen[c.State] = true
			}
		}
		switch {
		case len(seen) == 0 || seen[proto.TestRunning]:
		case seen[proto.TestFailed]:
			n.State = proto.TestFailed
		case seen[proto.TestPassed]:
			n.State = proto.TestPassed
		default:
			n.State = proto.TestSkipped
		}
	}
}

// end marks what never finished as stopped, once the test command has ended.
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
