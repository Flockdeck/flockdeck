package testrun

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/jsonbound"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// coverage is how a run measures coverage: the host's own folder the report
// is written to, the report's file, and its reader once the run has ended.
// The folder is removed after.
type coverage struct {
	dir, report string
	read        func(report string, x *run) proto.Coverage
}

// coverDirPrefix starts the name of each run's coverage folder.
const coverDirPrefix = "flockdeck-coverage-"

// newCoverDir is a new folder of the host's for a run's coverage report.
func newCoverDir() (string, error) {
	return os.MkdirTemp("", coverDirPrefix)
}

// RemoveStaleCoverDirs removes the coverage folders of runs that ended
// without removing their own, as when the host stopped mid-run, once they
// are older than age, so another host's running tests keep theirs.
func RemoveStaleCoverDirs(age time.Duration) {
	defer guard.Recover("removing old coverage folders")
	tmp := os.TempDir()
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), coverDirPrefix) {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > age {
			os.RemoveAll(filepath.Join(tmp, e.Name()))
		}
	}
}

// The most lines of one file a report may mark, and in all: a block may say
// it spans any lines, and each line marked costs memory.
const (
	maxCoverLine  = 1_000_000
	maxCoverMarks = 5_000_000
)

// block is a piece of a file's code the report counts: where it starts and
// ends, its statements, and how many times it ran.
type block struct {
	from, fromCol, to, toCol, stmts int
	count                           int64
}

// coverFiles gathers a report's blocks by file, in the order files come, and
// makes them the run's coverage.
type coverFiles struct {
	order  []string
	pkgs   map[string]string
	blocks map[string][]block
	marks  int
	cut    bool
}

func newCoverFiles() *coverFiles {
	return &coverFiles{pkgs: map[string]string{}, blocks: map[string][]block{}}
}

func (c *coverFiles) add(file, pkg string, b block) {
	if b.from < 1 || b.to < b.from || b.to > maxCoverLine || b.stmts < 0 {
		return
	}
	if _, ok := c.blocks[file]; !ok {
		if len(c.order) >= proto.MaxCoverFiles {
			c.cut = true
			return
		}
		c.order = append(c.order, file)
		c.pkgs[file] = pkg
	}
	if c.marks += b.to - b.from + 1; c.marks > maxCoverMarks {
		c.cut = true
		return
	}
	c.blocks[file] = append(c.blocks[file], b)
}

// coverage is the files' statements counted and their lines in spans. A line
// is covered when every block on it ran, missed when none did, and partly
// covered otherwise. A block counted twice, as by packages that cover the
// same code, ran if either count did.
func (c *coverFiles) coverage() proto.Coverage {
	out := proto.Coverage{Files: []proto.FileCoverage{}, Cut: c.cut}
	spans := 0
	for _, file := range c.order {
		f := proto.FileCoverage{Path: file, Package: c.pkgs[file], Spans: []proto.CoverSpan{}}
		ran := map[block]bool{}
		var keys []block
		for _, b := range c.blocks[file] {
			k := b
			k.count = 0
			if _, seen := ran[k]; !seen {
				keys = append(keys, k)
			}
			ran[k] = ran[k] || b.count > 0
		}
		// Each line's marks: ran and not ran. A file's lines are at most
		// maxCoverLine, so this is a megabyte at most, one file at a time.
		const ranMark, missedMark = 1, 2
		last := 0
		for _, k := range keys {
			last = max(last, k.to)
		}
		marks := make([]uint8, last+1)
		for _, k := range keys {
			f.Total += k.stmts
			mark := uint8(missedMark)
			if ran[k] {
				f.Covered += k.stmts
				mark = ranMark
			}
			for l := k.from; l <= k.to; l++ {
				marks[l] |= mark
			}
		}
		for l, m := range marks {
			if m == 0 {
				continue
			}
			state := proto.CoverCovered
			if m == ranMark|missedMark {
				state = proto.CoverPartial
			} else if m == missedMark {
				state = proto.CoverMissed
			}
			if n := len(f.Spans); n > 0 && f.Spans[n-1].To == l-1 && f.Spans[n-1].State == state {
				f.Spans[n-1].To = l
				continue
			}
			if spans >= proto.MaxCoverSpans {
				out.Cut = true
				break
			}
			spans++
			f.Spans = append(f.Spans, proto.CoverSpan{From: l, To: l, State: state})
		}
		out.Files = append(out.Files, f)
	}
	return out
}

// openReport opens a coverage report, which a run without one, such as one
// whose package did not build, has not written. The tests run as the person
// and can leave something else in its place: only a regular file is read, so
// a link is not followed and a FIFO, which would block the open, is not
// opened.
func openReport(file string) (io.ReadCloser, error) {
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("the tests wrote no coverage report")
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("the coverage report is not a regular file")
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("the coverage report is not a regular file")
	}
	return f, nil
}

// goProfile is the name of go test's coverage profile in the run's folder.
const goProfile = "cover.out"

// readGoProfile reads go test's coverage profile: a mode line, then a line a
// block, "import/path/file.go:line.col,line.col statements count". A file
// is named by its package's import path, which the modules of the run map
// to a folder of the checkout; a file outside the checkout is left out.
func readGoProfile(report string, x *run) proto.Coverage {
	f, err := openReport(report)
	if err != nil {
		return proto.Coverage{Files: []proto.FileCoverage{}, Unread: err.Error()}
	}
	defer f.Close()
	files := newCoverFiles()
	in := bufio.NewScanner(io.LimitReader(f, proto.MaxCoverReport+1))
	in.Buffer(nil, maxLine)
	read := 0
	for in.Scan() {
		line := in.Text()
		if read += len(line) + 1; read > proto.MaxCoverReport {
			files.cut = true
			break
		}
		name, b, ok := goBlock(line)
		if !ok {
			continue
		}
		pkg := path.Dir(name)
		folder, ok := folderOf(x.modules, pkg)
		if !ok {
			continue
		}
		files.add(path.Join(folder, path.Base(name)), pkg, b)
	}
	return files.coverage()
}

// goBlock reads one block line of a Go coverage profile.
func goBlock(line string) (string, block, bool) {
	at := strings.LastIndexByte(line, ':')
	if at < 0 {
		return "", block{}, false
	}
	var b block
	if n, err := fmt.Sscanf(line[at+1:], "%d.%d,%d.%d %d %d", &b.from, &b.fromCol, &b.to, &b.toCol, &b.stmts, &b.count); n != 6 || err != nil {
		return "", block{}, false
	}
	return line[:at], b, true
}

// vitestReports is the folder of the run's own folder that vitest's json
// coverage reporter writes vitestReportFile to. vitest empties it first.
const (
	vitestReports    = "report"
	vitestReportFile = "coverage-final.json"
)

// maxCoverValues is the most objects and arrays an istanbul report may hold:
// each statement is three, and a report within MaxCoverReport that is all
// empty objects would decode to millions.
const maxCoverValues = 1_500_000

// istanbulFile is one file of an istanbul coverage report, as vitest's json
// coverage reporter writes it: each statement's place, and its count.
type istanbulFile struct {
	StatementMap map[string]struct {
		Start struct{ Line, Column int } `json:"start"`
	} `json:"statementMap"`
	S map[string]int64 `json:"s"`
}

// readIstanbul reads vitest's coverage report, files by absolute path. A file
// outside the checkout is left out; a file's package is its folder.
func readIstanbul(report string, x *run) proto.Coverage {
	f, err := openReport(report)
	if err != nil {
		return proto.Coverage{Files: []proto.FileCoverage{}, Unread: err.Error()}
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, proto.MaxCoverReport+1))
	if err != nil {
		return proto.Coverage{Files: []proto.FileCoverage{}, Unread: "the coverage report could not be read: " + err.Error()}
	}
	if len(b) > proto.MaxCoverReport || jsonbound.TooManyValues(b, maxCoverValues) {
		return proto.Coverage{Files: []proto.FileCoverage{}, Unread: "the coverage report is too large to read", Cut: true}
	}
	var files map[string]istanbulFile
	if err := json.Unmarshal(b, &files); err != nil {
		return proto.Coverage{Files: []proto.FileCoverage{}, Unread: "the coverage report could not be read: " + err.Error()}
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	out := newCoverFiles()
	for _, name := range names {
		rel, err := filepath.Rel(x.dir, filepath.FromSlash(name))
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		rel = filepath.ToSlash(rel)
		file := files[name]
		ids := make([]string, 0, len(file.StatementMap))
		for id := range file.StatementMap {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, func(a, b string) int { return statementOrder(a) - statementOrder(b) })
		for _, id := range ids {
			s := file.StatementMap[id]
			// A statement marks the line it starts on, as istanbul's own line
			// counts do: one that spans lines holds others, such as an if.
			out.add(rel, path.Dir(rel), block{from: s.Start.Line, fromCol: s.Start.Column, to: s.Start.Line, toCol: s.Start.Column, stmts: 1, count: file.S[id]})
		}
	}
	return out.coverage()
}

// statementOrder is a statement id's number, as istanbul numbers them from 0.
func statementOrder(id string) int {
	n, _ := strconv.Atoi(id)
	return n
}

// vitestProviders are vitest's coverage providers, by their package, in the
// order one is taken when the project has more than one.
var vitestProviders = []struct{ name, pkg string }{{"v8", "coverage-v8"}, {"istanbul", "coverage-istanbul"}}

// vitestProvider is the coverage provider installed in the project's
// node_modules, at or above the run's folder within the checkout.
func vitestProvider(checkout, at string) (string, error) {
	for dir := at; ; dir = filepath.Dir(dir) {
		rel, err := filepath.Rel(checkout, dir)
		if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
			break
		}
		for _, p := range vitestProviders {
			if _, err := os.Stat(filepath.Join(dir, "node_modules", "@vitest", p.pkg, "package.json")); err == nil {
				return p.name, nil
			}
		}
		if dir == checkout {
			break
		}
	}
	return "", api.Errorf(proto.CodeUnavailable, "no coverage provider is installed in the project's node_modules: add @vitest/coverage-v8 or @vitest/coverage-istanbul to the project")
}
