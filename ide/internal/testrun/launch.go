package testrun

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/gocmd"
	"github.com/jmwri/flockdeck/ide/internal/jscmd"
	"github.com/jmwri/flockdeck/ide/proto"
)

func goLaunch(args []string) launch {
	return launch{kind: "go", name: "go", args: args, reader: goReader{}, sep: "/"}
}

// launchOf is how a run configuration's command runs in the test runner,
// with the tests picked, if any; parts is each pick's name in parts, as
// the latest run listed it. dir is the checkout and at the folder it runs in.
func launchOf(command, dir, at string, only []proto.TestPick, parts [][]string) (launch, error) {
	if c, err := gocmd.Parse(command); err == nil && c.Verb == "test" {
		args, err := testArgs(c, only)
		return goLaunch(args), err
	}
	c, err := jscmd.Parse(command)
	if err != nil {
		return launch{}, api.Errorf(proto.CodeInvalid, "only a go test, node --test or vitest command runs in the test runner")
	}
	picked, pattern, err := jsPicks(c.Kind, dir, at, only, parts)
	if err != nil {
		return launch{}, err
	}
	paths := fileNames{checkout: dir}
	if c.Kind == jscmd.Node {
		return launch{kind: "node", name: "node", args: jscmd.NodeArgs(c, picked, pattern), reader: &junitReader{files: paths}, sep: " > "}, nil
	}
	script, err := vitestScript(dir, at)
	if err != nil {
		return launch{}, err
	}
	return launch{kind: "vitest", name: "node", args: append([]string{script}, jscmd.VitestArgs(c, picked, pattern)...), reader: &vitestReader{files: paths}, sep: " > "}, nil
}

// jsPicks is the files and the name pattern that run the tests picked: each
// pick's file, relative to the folder the run is in, and a pattern that
// matches the tests by name, unless a whole file is picked. node matches a
// test's own name, vitest its full name, its suites' names and its own
// joined by spaces.
func jsPicks(kind jscmd.Kind, dir, at string, only []proto.TestPick, parts [][]string) ([]string, string, error) {
	if len(only) == 0 {
		return nil, "", nil
	}
	if len(only) > proto.MaxTestPicks {
		return nil, "", api.Errorf(proto.CodeTooLarge, "rerun at most %d tests at once", proto.MaxTestPicks)
	}
	var files, names []string
	whole := false
	for i, p := range only {
		file := filepath.Join(dir, filepath.FromSlash(p.Package))
		rel, err := filepath.Rel(at, file)
		if err != nil || p.Package == "" || strings.HasPrefix(p.Package, "-") || !filepath.IsLocal(filepath.FromSlash(p.Package)) || (p.Test != "" && parts[i] == nil) {
			return nil, "", api.Errorf(proto.CodeInvalid, "pick a file and a test of this run")
		}
		if rel = filepath.ToSlash(rel); !slices.Contains(files, rel) {
			files = append(files, rel)
		}
		whole = whole || p.Test == ""
		name := parts[i]
		if len(name) == 0 {
			continue
		}
		n := name[len(name)-1]
		if kind == jscmd.Vitest {
			n = strings.Join(name, " ")
		}
		if q := regexp.QuoteMeta(n); !slices.Contains(names, q) {
			names = append(names, q)
		}
	}
	if whole || len(names) == 0 {
		return files, "", nil
	}
	return files, "^(?:" + strings.Join(names, "|") + ")$", nil
}
