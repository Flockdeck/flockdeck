package testrun

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/gocmd"
	"github.com/jmwri/flockdeck/ide/internal/jscmd"
	"github.com/jmwri/flockdeck/ide/internal/pycmd"
	"github.com/jmwri/flockdeck/ide/proto"
)

func goLaunch(args []string) launch {
	return launch{kind: "go", name: "go", args: args, reader: goReader{}, sep: "/"}
}

// launchOf is how a run configuration's command runs in the test runner,
// with the tests picked, if any; parts is each pick's name in parts, as
// the latest run listed it. dir is the checkout and at the folder it runs in.
// coverDir, if not empty, is the host's folder for a coverage report.
func launchOf(command, dir, at string, only []proto.TestPick, parts [][]string, coverDir string) (launch, error) {
	if c, err := gocmd.Parse(command); err == nil && c.Verb == "test" {
		args, err := testArgs(c, only)
		l := goLaunch(args)
		if err != nil || coverDir == "" {
			return l, err
		}
		if slices.ContainsFunc(c.BuildFlags, ownsCoverage) || slices.ContainsFunc(c.Args, ownsCoverage) {
			return launch{}, api.Errorf(proto.CodeInvalid, "the command writes its own coverage profile; remove -coverprofile from it to run it with coverage")
		}
		profile := filepath.Join(coverDir, goProfile)
		l.args = slices.Insert(l.args, 2, "-coverprofile="+profile)
		l.cover = &coverage{dir: coverDir, report: profile, read: readGoProfile}
		return l, nil
	}
	if c, err := pycmd.Parse(command); err == nil {
		return pytestLaunch(c, dir, at, only, parts, coverDir)
	}
	c, err := jscmd.Parse(command)
	if err != nil {
		return launch{}, api.Errorf(proto.CodeInvalid, "only a go test, node --test, vitest or pytest command runs in the test runner")
	}
	picked, pattern, err := jsPicks(dir, at, only, parts)
	if err != nil {
		return launch{}, err
	}
	paths := fileNames{checkout: dir}
	if c.Kind == jscmd.Node {
		if coverDir != "" {
			return launch{}, api.Errorf(proto.CodeInvalid, "coverage runs for go test and vitest configurations")
		}
		return launch{kind: "node", name: "node", args: jscmd.NodeArgs(c, picked, pattern), reader: &junitReader{files: paths}, sep: " > "}, nil
	}
	script, err := vitestScript(dir, at)
	if err != nil {
		return launch{}, err
	}
	l := launch{kind: "vitest", name: "node", args: append([]string{script}, jscmd.VitestArgs(c, picked, pattern)...), reader: &vitestReader{files: paths}, sep: " > "}
	if coverDir == "" {
		return l, nil
	}
	if slices.ContainsFunc(c.Options, func(o jscmd.Option) bool { return strings.HasPrefix(o.Name, "--coverage") }) {
		return launch{}, api.Errorf(proto.CodeInvalid, "the command sets its own coverage options; remove them to run it with coverage")
	}
	provider, err := vitestProvider(dir, at)
	if err != nil {
		return launch{}, err
	}
	reports := filepath.Join(coverDir, vitestReports)
	// After the script and run, before the files.
	l.args = slices.Insert(l.args, 2, "--coverage.enabled=true", "--coverage.provider="+provider, "--coverage.reporter=json", "--coverage.reportsDirectory="+reports)
	l.cover = &coverage{dir: coverDir, report: filepath.Join(reports, vitestReportFile), read: readIstanbul}
	return l, nil
}

// ownsCoverage is a go test flag that writes coverage somewhere of its own.
func ownsCoverage(flag string) bool {
	name, _, _ := strings.Cut(strings.TrimLeft(flag, "-"), "=")
	return name == "coverprofile" || name == "test.coverprofile" || name == "test.gocoverdir"
}

// jsPicks is the files and the name pattern that run the tests picked: each
// pick's file, relative to the folder the run is in, and a pattern that
// matches the tests by name, unless a whole file is picked. node and vitest
// both match a test's full name: its suites' names and its own, joined by
// spaces.
func jsPicks(dir, at string, only []proto.TestPick, parts [][]string) ([]string, string, error) {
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
		// A file is an argument of its own: one that reads as an option, as
		// x/../-r=evil would, is refused.
		if rel = filepath.ToSlash(rel); strings.HasPrefix(rel, "-") {
			return nil, "", api.Errorf(proto.CodeInvalid, "pick a file and a test of this run")
		}
		if !slices.Contains(files, rel) {
			files = append(files, rel)
		}
		whole = whole || p.Test == ""
		name := parts[i]
		if len(name) == 0 {
			continue
		}
		// Both match a test by its suites' names and its own, joined by
		// spaces, so that "adds" in one suite does not run "adds" in another.
		if q := regexp.QuoteMeta(strings.Join(name, " ")); !slices.Contains(names, q) {
			names = append(names, q)
		}
	}
	if whole || len(names) == 0 {
		return files, "", nil
	}
	return files, "^(?:" + strings.Join(names, "|") + ")$", nil
}
