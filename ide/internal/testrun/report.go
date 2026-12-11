package testrun

import (
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
)

// report keeps a test command's output whole, up to the run's limit, for a
// reader whose command writes its results as one document at the end. The
// lines before the document are what the tests wrote, the run's own output.
type report struct {
	lines []string
	size  int
	cut   bool
}

func (r *report) feed(_ *tree, line string) {
	if r.size+len(line) >= proto.MaxTestRunOutput {
		r.cut = true
		return
	}
	r.size += len(line) + 1
	r.lines = append(r.lines, line)
}

// read finds the document: the first line that starts holds whose text from
// there on read takes. The lines before it go to the run's own output.
func (r *report) read(t *tree, starts func(line string) bool, read func(text string) bool) bool {
	at := len(r.lines)
	for i, l := range r.lines {
		if starts(strings.TrimSpace(l)) && read(strings.Join(r.lines[i:], "\n")) {
			at = i
			break
		}
	}
	for _, l := range r.lines[:at] {
		t.output(&t.loose, l+"\n")
	}
	if r.cut {
		t.loose.cut = true
	}
	return at < len(r.lines)
}

// fileNames makes a test's file a package: its path relative to the checkout,
// with / between its parts, or its name alone when it is outside.
type fileNames struct{ checkout string }

func (f fileNames) relative(p string) string {
	rel, err := filepath.Rel(f.checkout, filepath.FromSlash(p))
	if err != nil || !filepath.IsLocal(rel) {
		return filepath.Base(filepath.FromSlash(p))
	}
	return filepath.ToSlash(rel)
}
