package testrun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/jsonbound"
	"github.com/jmwri/flockdeck/ide/proto"
)

// maxVitestValues is the most objects and arrays a vitest report may hold:
// room for the tree's MaxTestNodes with their titles and failures, and far
// below what a report of empty objects within the output cap would decode to.
const maxVitestValues = 100_000

// vitestReader reads vitest's JSON report into the tree once the run ends:
// vitest writes it whole at the end, so the tree fills then.
type vitestReader struct {
	report
	files fileNames
}

// vitestReport is the part of vitest's JSON report the tree shows.
type vitestReport struct {
	NumTotalTests *int `json:"numTotalTests"`
	TestResults   []struct {
		Name             string `json:"name"`
		Status           string `json:"status"`
		Message          string `json:"message"`
		AssertionResults []struct {
			AncestorTitles  []string `json:"ancestorTitles"`
			Title           string   `json:"title"`
			Status          string   `json:"status"`
			Duration        float64  `json:"duration"`
			FailureMessages []string `json:"failureMessages"`
		} `json:"assertionResults"`
	} `json:"testResults"`
}

func (r *vitestReader) end(t *tree) {
	var rep vitestReport
	// The report is one line, or indented with its braces at the line's start.
	starts := func(l string) bool { return strings.TrimRight(l, "\r") == "{" || strings.HasPrefix(l, `{"num`) }
	read := func(text string) bool {
		if jsonbound.TooManyValues([]byte(text), maxVitestValues) {
			return false
		}
		return json.NewDecoder(strings.NewReader(text)).Decode(&rep) == nil && rep.NumTotalTests != nil
	}
	if !r.read(t, starts, read) {
		return
	}
	for _, f := range rep.TestResults {
		pkg := r.files.relative(f.Name)
		file := t.find(pkg, nil)
		if file == nil {
			return
		}
		if f.Message != "" {
			file.State = proto.TestFailed
			t.output(&file.out, f.Message+"\n")
		}
		for _, a := range f.AssertionResults {
			n := t.find(pkg, append(append([]string{}, a.AncestorTitles...), a.Title))
			if n == nil {
				return
			}
			n.State, n.Elapsed = vitestState(a.Status), int(a.Duration)
			for _, m := range a.FailureMessages {
				t.output(&n.out, m+"\n")
			}
		}
	}
	t.rollUp()
}

func vitestState(s string) string {
	switch s {
	case "passed":
		return proto.TestPassed
	case "failed":
		return proto.TestFailed
	}
	return proto.TestSkipped
}

// vitestScript is the project's own vitest, found in node_modules at or
// above the folder the run is in, within the checkout.
func vitestScript(checkout, at string) (string, error) {
	for dir := at; ; dir = filepath.Dir(dir) {
		rel, err := filepath.Rel(checkout, dir)
		if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
			break
		}
		script := filepath.Join(dir, "node_modules", "vitest", "vitest.mjs")
		if _, err := os.Stat(script); err == nil {
			return script, nil
		}
		if dir == checkout {
			break
		}
	}
	return "", api.Errorf(proto.CodeUnavailable, "vitest is not installed in the project's node_modules: install the project's packages first")
}
