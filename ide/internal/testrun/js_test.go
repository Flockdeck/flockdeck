package testrun

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// recorded is a recorded report from testdata, with its checkout's folder
// put where it was recorded.
func recorded(t *testing.T, name, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "{{dir}}", filepath.ToSlash(dir))
}

// shape is a tree's nodes as "package | test | state", in order.
func shape(tree proto.TestTree) []string {
	var out []string
	for _, n := range tree.Nodes {
		out = append(out, n.Package+" | "+n.Test+" | "+n.State)
	}
	return out
}

func TestNodeTestsAreReadFromTheirJUnitReport(t *testing.T) {
	f := newFixture(t, &fakeGo{})
	f.goTest.stream = recorded(t, "node-junit.txt", f.dir)
	f.r.d.Runs = fakeRuns{"n": {ID: "n", Name: "node tests", Command: "node --test --test-reporter spec"}}
	ctx := context.Background()
	started, err := f.r.Start(ctx, proto.TestStartParams{ID: "n", Command: "node --test --test-reporter spec"})
	if err != nil {
		t.Fatal(err)
	}
	end := f.until(t, proto.TestDone)
	if end.Kind != "node" || end.Counts != (proto.TestCounts{Passed: 3, Failed: 2, Skipped: 1}) {
		t.Errorf("ended %+v", end)
	}
	if f.goTest.names[0] != "node" || !reflect.DeepEqual(f.goTest.asked[0], []string{"--test", "--test-reporter=junit", "--test-reporter-destination=stdout"}) {
		t.Errorf("ran %s %q", f.goTest.names[0], f.goTest.asked[0])
	}
	tree := f.r.Status("")
	want := []string{
		"test/math.test.js |  | fail",
		"test/math.test.js | adds | pass",
		"test/math.test.js | parse | fail",
		"test/math.test.js | parse > reads a number | pass",
		"test/math.test.js | parse > refuses junk | fail",
		"test/math.test.js | parse > later | skip",
		"test/other.test.js |  | pass",
		"test/other.test.js | works | pass",
	}
	if got := shape(tree); !reflect.DeepEqual(got, want) {
		t.Errorf("tree\n%s", strings.Join(got, "\n"))
	}
	if tree.Nodes[4].Name != "refuses junk" || tree.Nodes[1].Elapsed != 0 || tree.Nodes[4].Elapsed != 1 {
		t.Errorf("node %+v, %+v", tree.Nodes[1], tree.Nodes[4])
	}
	if out, _ := f.r.Output(proto.TestOutputParams{Run: started.Run, Node: 5}); !strings.Contains(out.Text, "NaN !== 0") {
		t.Errorf("failure output %q", out.Text)
	}
	if out, _ := f.r.Output(proto.TestOutputParams{Run: started.Run}); out.Text != "trying junk\n" {
		t.Errorf("the run's own output %q", out.Text)
	}

	// A rerun of one test runs its file, with a pattern of its suites' names
	// and its own: "refuses junk" alone would also run one of another suite.
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "n", Command: "node --test --test-reporter spec", Only: []proto.TestPick{{Package: "test/math.test.js", Test: "parse > refuses junk"}}}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"--test", "--test-name-pattern=^(?:parse refuses junk)$", "--test-reporter=junit", "--test-reporter-destination=stdout", "test/math.test.js"}; !reflect.DeepEqual(f.goTest.asked[1], want) {
		t.Errorf("reran %q", f.goTest.asked[1])
	}
}

func TestVitestTestsAreReadFromTheirJSONReport(t *testing.T) {
	f := newFixture(t, &fakeGo{})
	f.goTest.stream = recorded(t, "vitest.json.txt", f.dir)
	f.r.d.Runs = fakeRuns{"v": {ID: "v", Name: "unit", Command: "npx vitest"}}
	ctx := context.Background()
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "v", Command: "npx vitest"}); err == nil {
		t.Fatal("ran without vitest installed")
	}
	script := filepath.Join(f.dir, "node_modules", "vitest", "vitest.mjs")
	os.MkdirAll(filepath.Dir(script), 0o700)
	os.WriteFile(script, nil, 0o600)
	started, err := f.r.Start(ctx, proto.TestStartParams{ID: "v", Command: "npx vitest"})
	if err != nil {
		t.Fatal(err)
	}
	end := f.until(t, proto.TestDone)
	if end.Kind != "vitest" || end.Counts != (proto.TestCounts{Passed: 3, Failed: 2, Skipped: 1}) {
		t.Errorf("ended %+v", end)
	}
	if f.goTest.names[0] != "node" || !reflect.DeepEqual(f.goTest.asked[0], []string{script, "run", "--reporter=json"}) {
		t.Errorf("ran %s %q", f.goTest.names[0], f.goTest.asked[0])
	}
	want := []string{
		"src/parse.test.ts |  | fail",
		"src/parse.test.ts | adds | pass",
		"src/parse.test.ts | parse | fail",
		"src/parse.test.ts | parse > reads a number | pass",
		"src/parse.test.ts | parse > refuses junk | fail",
		"src/parse.test.ts | parse > later | skip",
		"src/other.test.ts |  | pass",
		"src/other.test.ts | works | pass",
	}
	if got := shape(f.r.Status("")); !reflect.DeepEqual(got, want) {
		t.Errorf("tree\n%s", strings.Join(got, "\n"))
	}
	if out, _ := f.r.Output(proto.TestOutputParams{Run: started.Run, Node: 5}); !strings.Contains(out.Text, "expected NaN to be +0") {
		t.Errorf("failure output %q", out.Text)
	}
	if out, _ := f.r.Output(proto.TestOutputParams{Run: started.Run}); !strings.HasSuffix(out.Text, "trying junk\n") {
		t.Errorf("the run's own output %q", out.Text)
	}
	// vitest matches a test's full name; a whole file needs no pattern.
	f.r.Start(ctx, proto.TestStartParams{ID: "v", Command: "npx vitest", Only: []proto.TestPick{{Package: "src/parse.test.ts", Test: "parse > refuses junk"}}})
	f.until(t, proto.TestDone)
	f.r.Start(ctx, proto.TestStartParams{ID: "v", Command: "npx vitest", Only: []proto.TestPick{{Package: "src/other.test.ts"}}})
	if want := []string{script, "run", "--reporter=json", "--testNamePattern=^(?:parse refuses junk)$", "src/parse.test.ts"}; !reflect.DeepEqual(f.goTest.asked[1], want) {
		t.Errorf("reran %q", f.goTest.asked[1])
	}
	if want := []string{script, "run", "--reporter=json", "src/other.test.ts"}; len(f.goTest.asked) < 3 || !reflect.DeepEqual(f.goTest.asked[2], want) {
		t.Errorf("reran %q", f.goTest.asked)
	}
}

// A pick must name a file and a test the latest run listed.
func TestAJavaScriptRerunPicksOnlyWhatTheRunListed(t *testing.T) {
	f := newFixture(t, &fakeGo{})
	f.goTest.stream = recorded(t, "node-junit.txt", f.dir)
	f.r.d.Runs = fakeRuns{"n": {ID: "n", Name: "node tests", Command: "node --test"}}
	ctx := context.Background()
	f.r.Start(ctx, proto.TestStartParams{ID: "n", Command: "node --test"})
	f.until(t, proto.TestDone)
	for _, pick := range []proto.TestPick{{Package: "../x.test.js"}, {Package: "test/math.test.js", Test: "not listed"}, {Package: "-r=evil"}} {
		if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "n", Command: "node --test", Only: []proto.TestPick{pick}}); err == nil {
			t.Errorf("%+v was rerun", pick)
		}
	}
	if len(f.goTest.asked) != 1 {
		t.Errorf("ran %q", f.goTest.asked)
	}
}

// A report of many small values is not decoded, and output full of lines
// like a report's start is read once, not once a line.
func TestAVitestReportTooBigToDecodeIsLeftAsOutput(t *testing.T) {
	var lines []string
	for range 20000 {
		lines = append(lines, `{"level":"info","msg":"x"}`)
	}
	empties := strings.Repeat("{},", 200_000)
	lines = append(lines, `{"numTotalTests":1,"testResults":[`+empties+`{}]}`)
	r := &vitestReader{files: fileNames{checkout: t.TempDir()}}
	tr := newTree(" > ")
	for _, l := range lines {
		r.feed(tr, l)
	}
	r.end(tr)
	if len(tr.nodes) != 0 || len(tr.loose.text) == 0 {
		t.Errorf("%d nodes, %d bytes of output", len(tr.nodes), len(tr.loose.text))
	}
}

// The editor's run mark names a test by its parts, so it runs before any run
// has listed it: node --test by its own name, vitest by its full name. A Go
// configuration, and a name a pattern cannot be made of, are refused.
func TestATestNamedByTheEditorRunsBeforeAnyRunListedIt(t *testing.T) {
	f := newFixture(t, &fakeGo{})
	f.goTest.stream = recorded(t, "node-junit.txt", f.dir)
	script := filepath.Join(f.dir, "node_modules", "vitest", "vitest.mjs")
	os.MkdirAll(filepath.Dir(script), 0o700)
	os.WriteFile(script, nil, 0o600)
	f.r.d.Runs = fakeRuns{
		"n": {ID: "n", Name: "node tests", Command: "node --test"},
		"v": {ID: "v", Name: "unit", Command: "npx vitest"},
		"g": {ID: "g", Name: "go", Command: "go test ./..."},
	}
	ctx := context.Background()
	pick := proto.TestPick{Package: "test/math.test.js", Test: "math > adds (a + b)", Name: []string{"math", "adds (a + b)"}}
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "n", Command: "node --test", Only: []proto.TestPick{pick}}); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	if want := []string{"--test", `--test-name-pattern=^(?:math adds \(a \+ b\))$`, "--test-reporter=junit", "--test-reporter-destination=stdout", "test/math.test.js"}; !reflect.DeepEqual(f.goTest.asked[0], want) {
		t.Errorf("ran %q", f.goTest.asked[0])
	}
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "v", Command: "npx vitest", Only: []proto.TestPick{pick}}); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	if want := []string{script, "run", "--reporter=json", `--testNamePattern=^(?:math adds \(a \+ b\))$`, "test/math.test.js"}; !reflect.DeepEqual(f.goTest.asked[1], want) {
		t.Errorf("ran %q", f.goTest.asked[1])
	}
	refused := []proto.TestStartParams{
		{ID: "g", Command: "go test ./...", Only: []proto.TestPick{{Package: "example.com/m", Test: "TestX", Name: []string{"TestX"}}}},
		{ID: "n", Command: "node --test", Only: []proto.TestPick{{Package: "a.test.js", Test: "x", Name: []string{}}}},
		{ID: "n", Command: "node --test", Only: []proto.TestPick{{Package: "a.test.js", Test: "x", Name: []string{"x", ""}}}},
		{ID: "n", Command: "node --test", Only: []proto.TestPick{{Package: "a.test.js", Test: "x", Name: make([]string, proto.MaxTestNameParts+1)}}},
		{ID: "n", Command: "node --test", Only: []proto.TestPick{{Package: "../x.test.js", Test: "x", Name: []string{"x"}}}},
		{ID: "n", Command: "node --test", Only: []proto.TestPick{{Package: "x/../-r=evil", Test: "x", Name: []string{"x"}}}},
	}
	for _, p := range refused {
		if _, err := f.r.Start(ctx, p); err == nil {
			t.Errorf("%+v started", p.Only[0])
		}
	}
	if len(f.goTest.asked) != 2 {
		t.Errorf("ran %q", f.goTest.asked[2:])
	}
}

// A name is matched as written: each part is escaped in the pattern, which
// is one argument, so a name like a regex runs only its own test and one
// like an option stays inside the pattern.
func TestANamedTestsPatternMatchesOnlyItsName(t *testing.T) {
	f := newFixture(t, &fakeGo{})
	f.goTest.stream = recorded(t, "node-junit.txt", f.dir)
	script := filepath.Join(f.dir, "node_modules", "vitest", "vitest.mjs")
	os.MkdirAll(filepath.Dir(script), 0o700)
	os.WriteFile(script, nil, 0o600)
	f.r.d.Runs = fakeRuns{"n": {ID: "n", Name: "node tests", Command: "node --test"}, "v": {ID: "v", Name: "unit", Command: "npx vitest"}}
	ctx := context.Background()
	pick := proto.TestPick{Package: "a.test.js", Test: "-r=evil > a.*", Name: []string{"-r=evil", "a.*"}}
	for _, id := range []string{"n", "v"} {
		cmd := map[string]string{"n": "node --test", "v": "npx vitest"}[id]
		if _, err := f.r.Start(ctx, proto.TestStartParams{ID: id, Command: cmd, Only: []proto.TestPick{pick}}); err != nil {
			t.Fatal(err)
		}
		f.until(t, proto.TestDone)
	}
	if want := []string{"--test", `--test-name-pattern=^(?:-r=evil a\.\*)$`, "--test-reporter=junit", "--test-reporter-destination=stdout", "a.test.js"}; !reflect.DeepEqual(f.goTest.asked[0], want) {
		t.Errorf("node ran %q", f.goTest.asked[0])
	}
	if want := []string{script, "run", "--reporter=json", `--testNamePattern=^(?:-r=evil a\.\*)$`, "a.test.js"}; !reflect.DeepEqual(f.goTest.asked[1], want) {
		t.Errorf("vitest ran %q", f.goTest.asked[1])
	}
	for _, args := range f.goTest.asked {
		for _, a := range args {
			if a == "-r=evil" {
				t.Errorf("the name became an argument: %q", args)
			}
		}
	}
}
