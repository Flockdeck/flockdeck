package testrun

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/pycmd"
	"github.com/jmwri/flockdeck/ide/proto"
)

// pytestReport is the name of pytest's JUnit report in the run's folder.
const pytestReport = "pytest.xml"

// pytestLaunch is how a pytest command runs: with a JUnit report in a folder
// of the host's own, and the node ids picked, if any, in place of its files.
func pytestLaunch(c pycmd.Command, dir, at string, only []proto.TestPick, parts [][]string, coverDir string) (launch, error) {
	if coverDir != "" {
		return launch{}, api.Errorf(proto.CodeInvalid, "coverage runs for go test and vitest configurations")
	}
	ids, err := pytestIDs(dir, at, only, parts)
	if err != nil {
		return launch{}, err
	}
	folder, err := newCoverDir()
	if err != nil {
		return launch{}, api.Errorf(proto.CodeUnavailable, "could not make a folder for the test report: %s", err.Error())
	}
	report := filepath.Join(folder, pytestReport)
	r := &pytestReader{files: fileNames{checkout: dir}, at: at, folder: folder, path: report}
	return launch{kind: "pytest", name: c.Program, args: pycmd.Args(c, report, ids), reader: r, sep: "::"}, nil
}

// pytestIDs is the node ids that run the tests picked: each pick's file,
// relative to the folder the run is in, and for a test its classes and name,
// joined by ::. A whole file picked runs once, without its tests' ids.
// Every id is an argument of its own: one that would read as an option, or
// as pytest's @file of arguments, is refused, and so is a name part that
// would change the id.
func pytestIDs(dir, at string, only []proto.TestPick, parts [][]string) ([]string, error) {
	if len(only) == 0 {
		return nil, nil
	}
	if len(only) > proto.MaxTestPicks {
		return nil, api.Errorf(proto.CodeTooLarge, "rerun at most %d tests at once", proto.MaxTestPicks)
	}
	bad := api.Errorf(proto.CodeInvalid, "pick a file and a test of this run")
	files := make([]string, len(only))
	whole := map[string]bool{}
	for i, p := range only {
		rel, err := filepath.Rel(at, filepath.Join(dir, filepath.FromSlash(p.Package)))
		rel = filepath.ToSlash(rel)
		if err != nil || p.Package == "" || !filepath.IsLocal(filepath.FromSlash(p.Package)) || strings.HasPrefix(rel, "-") || strings.HasPrefix(rel, "@") || strings.Contains(rel, "::") {
			return nil, bad
		}
		if p.Test != "" && parts[i] == nil {
			return nil, bad
		}
		files[i] = rel
		whole[rel] = whole[rel] || p.Test == ""
	}
	var ids []string
	for i, p := range only {
		id := files[i]
		if p.Test != "" {
			if whole[id] {
				continue
			}
			for _, part := range parts[i] {
				if part == "" || strings.Contains(part, "::") || strings.ContainsAny(part, "\r\n") {
					return nil, bad
				}
			}
			id += "::" + strings.Join(parts[i], "::")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// pytestReader reads pytest's JUnit report into the tree once the run ends.
// pytest writes it to a file, and its output is the run's own. The report's
// xunit1 form names each test's file; a test's package is its file, and its
// name its classes' names and its own.
type pytestReader struct {
	report
	files      fileNames
	at, folder string
	path       string
}

type pytestCase struct {
	File      string `xml:"file,attr"`
	ClassName string `xml:"classname,attr"`
	Name      string `xml:"name,attr"`
	Time      string `xml:"time,attr"`
	Failure   *struct {
		Text string `xml:",chardata"`
	} `xml:"failure"`
	Error *struct {
		Text string `xml:",chardata"`
	} `xml:"error"`
	Skipped *struct{} `xml:"skipped"`
}

func (r *pytestReader) end(t *tree) {
	defer os.RemoveAll(r.folder)
	r.read(t, func(string) bool { return false }, nil)
	f, err := os.Open(r.path)
	if err != nil {
		return
	}
	defer f.Close()
	d := xml.NewDecoder(io.LimitReader(f, proto.MaxTestRunOutput))
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		if e, ok := tok.(xml.StartElement); ok && e.Name.Local == "testcase" {
			var c pytestCase
			if d.DecodeElement(&c, &e) != nil {
				break
			}
			r.add(t, c)
		}
	}
	t.rollUp()
}

func (r *pytestReader) add(t *tree, c pytestCase) {
	if c.File == "" {
		return
	}
	file := filepath.FromSlash(c.File)
	if !filepath.IsAbs(file) {
		file = filepath.Join(r.at, file)
	}
	// The class names follow the file's module in the class name.
	module := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(c.File), ".py"), "/", ".")
	var parts []string
	if rest, ok := strings.CutPrefix(c.ClassName, module+"."); ok && rest != "" {
		parts = strings.Split(rest, ".")
	}
	n := t.find(r.files.relative(file), append(parts, c.Name))
	if n == nil {
		return
	}
	n.State = proto.TestPassed
	if s, err := strconv.ParseFloat(c.Time, 64); err == nil {
		n.Elapsed = int(s * 1000)
	}
	switch {
	case c.Failure != nil:
		n.State = proto.TestFailed
		t.output(&n.out, strings.TrimSpace(c.Failure.Text)+"\n")
	case c.Error != nil:
		n.State = proto.TestFailed
		t.output(&n.out, strings.TrimSpace(c.Error.Text)+"\n")
	case c.Skipped != nil:
		n.State = proto.TestSkipped
	}
}
