package testrun

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// writesReport makes the fake test command write a report where the flag
// with prefix says, under the name given, and keeps the folder it wrote to.
func writesReport(t *testing.T, f *fixture, prefix, name, text string) *string {
	folder := new(string)
	f.goTest.before = func(args []string) {
		for _, a := range args {
			if at, ok := strings.CutPrefix(a, prefix); ok {
				file := filepath.Join(at, name)
				os.MkdirAll(filepath.Dir(file), 0o700)
				if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
					t.Error(err)
				}
				*folder = filepath.Dir(file)
			}
		}
	}
	return folder
}

func TestAGoRunWithCoverageReadsItsProfileIntoLinesAndCounts(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: "ok\n"})
	f.r.d.Runs = fakeRuns{"c": {ID: "c", Name: "cover", Command: "go test ./..."}}
	b, _ := os.ReadFile(filepath.Join("testdata", "go-cover.out"))
	wrote := writesReport(t, f, "-coverprofile=", "", string(b))
	ctx := context.Background()
	started, err := f.r.Start(ctx, proto.TestStartParams{ID: "c", Command: "go test ./...", Coverage: true})
	if err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	if !slices.ContainsFunc(f.goTest.asked[0], func(a string) bool { return strings.HasPrefix(a, "-coverprofile=") }) || f.goTest.asked[0][1] != "-json" {
		t.Errorf("ran %q", f.goTest.asked[0])
	}
	if !f.r.Status("").Coverage {
		t.Error("the tree does not say the run measured coverage")
	}
	got, err := f.r.Coverage(proto.TestRunParams{Run: started.Run})
	if err != nil {
		t.Fatal(err)
	}
	want := proto.Coverage{Files: []proto.FileCoverage{{
		Path: "a/parse.go", Package: "example.com/m/a", Covered: 6, Total: 11,
		Spans: []proto.CoverSpan{
			{From: 7, To: 8, State: proto.CoverCovered},
			{From: 9, To: 10, State: proto.CoverMissed},
			{From: 11, To: 11, State: proto.CoverCovered},
			{From: 14, To: 14, State: proto.CoverCovered},
			{From: 17, To: 20, State: proto.CoverMissed},
			{From: 23, To: 23, State: proto.CoverPartial},
		},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("coverage\n%+v\nwant\n%+v", got, want)
	}
	// The report's folder is the host's, and gone once read.
	if _, err := os.Stat(*wrote); !os.IsNotExist(err) || strings.HasPrefix(*wrote, f.dir) {
		t.Errorf("the report's folder %s is left, or in the checkout", *wrote)
	}
}

func TestCoverageIsSaidWhenThereIsNone(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: "ok\n"})
	f.r.d.Runs = fakeRuns{"c": {ID: "c", Name: "cover", Command: "go test ./..."}, "own": {ID: "own", Name: "own", Command: "go test -coverprofile=c.out ./..."}, "n": {ID: "n", Name: "node", Command: "node --test"}}
	ctx := context.Background()
	// A run without coverage has none to give.
	started, _ := f.r.Start(ctx, proto.TestStartParams{ID: "c", Command: "go test ./..."})
	f.until(t, proto.TestDone)
	if _, err := f.r.Coverage(proto.TestRunParams{Run: started.Run}); err == nil {
		t.Error("a run without coverage gave some")
	}
	// A run whose tests wrote no profile, as when a package did not build, says so.
	started, _ = f.r.Start(ctx, proto.TestStartParams{ID: "c", Command: "go test ./...", Coverage: true})
	f.until(t, proto.TestDone)
	if got, err := f.r.Coverage(proto.TestRunParams{Run: started.Run}); err != nil || got.Unread == "" || len(got.Files) != 0 {
		t.Errorf("%+v, %v", got, err)
	}
	// A command with its own profile, and node, are refused coverage.
	for _, id := range []string{"own", "n"} {
		if _, err := f.r.Start(ctx, proto.TestStartParams{ID: id, Command: f.r.d.Runs.(fakeRuns)[id].Command, Coverage: true}); err == nil {
			t.Errorf("%s ran with coverage", id)
		}
	}
}

func TestAVitestRunWithCoverageUsesTheProjectsProvider(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: "{\"numTotalTests\":0,\"testResults\":[]}\n"})
	f.r.d.Runs = fakeRuns{"v": {ID: "v", Name: "unit", Command: "npx vitest"}}
	script := filepath.Join(f.dir, "node_modules", "vitest", "vitest.mjs")
	os.MkdirAll(filepath.Dir(script), 0o700)
	os.WriteFile(script, nil, 0o600)
	b, _ := os.ReadFile(filepath.Join("testdata", "istanbul.json"))
	writesReport(t, f, "--coverage.reportsDirectory=", vitestReportFile, strings.ReplaceAll(string(b), "{{dir}}", filepath.ToSlash(f.dir)))
	ctx := context.Background()
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "v", Command: "npx vitest", Coverage: true}); err == nil || !strings.Contains(err.Error(), "coverage provider") {
		t.Fatalf("ran without a coverage provider: %v", err)
	}
	provider := filepath.Join(f.dir, "node_modules", "@vitest", "coverage-istanbul", "package.json")
	os.MkdirAll(filepath.Dir(provider), 0o700)
	os.WriteFile(provider, []byte("{}"), 0o600)
	started, err := f.r.Start(ctx, proto.TestStartParams{ID: "v", Command: "npx vitest", Coverage: true})
	if err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	if args := f.goTest.asked[0]; !reflect.DeepEqual(args[1:6], []string{"run", "--coverage.enabled=true", "--coverage.provider=istanbul", "--coverage.reporter=json", args[5]}) {
		t.Errorf("ran %q", args)
	}
	got, err := f.r.Coverage(proto.TestRunParams{Run: started.Run})
	if err != nil {
		t.Fatal(err)
	}
	want := proto.Coverage{Files: []proto.FileCoverage{{
		Path: "src/math.ts", Package: "src", Covered: 3, Total: 4,
		Spans: []proto.CoverSpan{{From: 1, To: 1, State: proto.CoverCovered}, {From: 3, To: 3, State: proto.CoverCovered}, {From: 4, To: 4, State: proto.CoverPartial}},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("coverage\n%+v\nwant\n%+v", got, want)
	}
}

// A report's size and its blocks' lines are bounded before they cost memory.
func TestCoverageOfAnOversizedReportIsCut(t *testing.T) {
	x := &run{dir: t.TempDir(), modules: map[string]string{"m": ""}}
	file := filepath.Join(x.dir, "cover.out")
	os.WriteFile(file, []byte("mode: set\nm/a.go:1.1,999999.1 1 1\nm/a.go:1.1,999999.1 1 1\nm/b.go:1.1,999999.1 1 1\nm/c.go:1.1,999999.1 1 1\nm/d.go:1.1,999999.1 1 1\nm/e.go:1.1,999999.1 1 1\nm/f.go:1.1,9999999.1 1 1\n"), 0o600)
	got := readGoProfile(file, x)
	if !got.Cut || len(got.Files) > 6 {
		t.Errorf("cut %v, %d files", got.Cut, len(got.Files))
	}
	empties := filepath.Join(x.dir, "coverage-final.json")
	os.WriteFile(empties, []byte(`{"a":{"statementMap":{`+strings.Repeat(`"1":{},`, 2_000_000)+`"0":{}}}}`), 0o600)
	if got := readIstanbul(empties, x); got.Unread == "" || len(got.Files) != 0 {
		t.Errorf("an oversized istanbul report was read: %+v", got.Unread)
	}
}
