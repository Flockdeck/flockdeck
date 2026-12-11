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

// reportTries is the most lines read tries as a document's start. Each try
// reads the text from there to the end, so more would make output with many
// lines like a start slow to read.
const reportTries = 3

// read finds the document, which the command writes last: of the lines that
// starts, the latest whose text from there on read takes, trying at most
// reportTries of them. The lines before it go to the run's own output.
func (r *report) read(t *tree, starts func(line string) bool, read func(text string) bool) bool {
	text := strings.Join(r.lines, "\n")
	at, offset := len(r.lines), len(text)
	for i, tries := len(r.lines)-1, 0; i >= 0 && tries < reportTries; i-- {
		offset -= len(r.lines[i])
		if i < len(r.lines)-1 {
			offset--
		}
		if !starts(r.lines[i]) {
			continue
		}
		tries++
		if read(text[offset:]) {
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
