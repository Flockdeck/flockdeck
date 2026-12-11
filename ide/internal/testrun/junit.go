package testrun

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
)

// junitReader reads node --test's JUnit report into the tree once the run
// ends. node writes the file of every test only there: its TAP names the
// file of a failure alone. A test's package is its file, and its name its
// suites' names and its own.
type junitReader struct {
	report
	files fileNames
}

type junitCase struct {
	Name    string `xml:"name,attr"`
	File    string `xml:"file,attr"`
	Time    string `xml:"time,attr"`
	Failure *struct {
		Message string `xml:"message,attr"`
		Text    string `xml:",chardata"`
	} `xml:"failure"`
	Skipped *struct{} `xml:"skipped"`
}

func (r *junitReader) end(t *tree) {
	starts := func(l string) bool { return strings.HasPrefix(l, "<?xml") || strings.HasPrefix(l, "<testsuites") }
	r.read(t, starts, func(text string) bool { return r.cases(t, text) })
	t.rollUp()
}

// cases puts the report's test cases in the tree, in the order written,
// each under the suites it is in.
func (r *junitReader) cases(t *tree, text string) bool {
	d := xml.NewDecoder(strings.NewReader(text))
	var suites []string
	seen := false
	for {
		tok, err := d.Token()
		if err != nil {
			return seen
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "testsuites":
				seen = true
			case "testsuite":
				suites = append(suites, attr(e, "name"))
			case "testcase":
				var c junitCase
				if d.DecodeElement(&c, &e) != nil {
					return seen
				}
				r.add(t, suites, c)
			}
		case xml.EndElement:
			if e.Name.Local == "testsuite" && len(suites) > 0 {
				suites = suites[:len(suites)-1]
			}
			if e.Name.Local == "testsuites" {
				return true
			}
		}
	}
}

func (r *junitReader) add(t *tree, suites []string, c junitCase) {
	pkg := "tests"
	if c.File != "" {
		pkg = r.files.relative(c.File)
	}
	n := t.find(pkg, append(append([]string{}, suites...), c.Name))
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
	case c.Skipped != nil:
		n.State = proto.TestSkipped
	}
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
