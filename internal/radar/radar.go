// Package radar predicts which of the panes working in one repository will
// conflict when their work is merged, while they are still working.
//
// The prediction is git's own: each pane's checkout is snapshotted as a commit
// (gitx.Snapshot), and two snapshots are merged in memory (gitx.MergeTree), so
// what is reported is what git would report at merge time, including work not
// yet committed. It says nothing about whether the merged result builds or
// passes its tests, and nothing is shown for a pair git would merge cleanly.
package radar

import (
	"context"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// Predict merges the snapshot commits a and b under scratch, in dir, a
// checkout of their repository. It returns the paths git reports as
// conflicted, and clean when there are none.
//
// A commit's id names all it holds, and a scratch store's snapshots of the
// same work are the same commits, so the answer for a and b is kept: each
// window reads the forecast again within seconds of a file changing, and
// most pairs have not changed since.
func Predict(ctx context.Context, dir string, s *gitx.Scratch, a, b string) (paths []string, clean bool, err error) {
	key := [3]string{dir, a, b}
	if p, ok := predicted.get(key); ok {
		return slices.Clone(p.paths), p.clean, nil
	}
	out, conflict, err := gitx.MergeTree(ctx, dir, s, a, b)
	if err != nil {
		return nil, false, err
	}
	if conflict {
		paths = parseConflicts(out, a, b)
	}
	predicted.keep(key, prediction{paths, !conflict})
	return slices.Clone(paths), !conflict, nil
}

// maxPredicted bounds the answers kept: a forecast of eight trees asks
// for at most 28 pairs and 8 more against the project's own commit.
const maxPredicted = 4096

type prediction struct {
	paths []string
	clean bool
}

// predictions are Predict's answers by folder and pair of commits.
type predictions struct {
	mu sync.Mutex
	at map[[3]string]prediction
}

var predicted predictions

func (p *predictions) get(key [3]string) (prediction, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	got, ok := p.at[key]
	return got, ok
}

// keep notes an answer. Past the bound all are let go, and the next forecast
// asks git again.
func (p *predictions) keep(key [3]string, got prediction) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.at == nil || len(p.at) >= maxPredicted {
		p.at = map[[3]string]prediction{}
	}
	p.at[key] = got
}

// parseConflicts reads merge-tree's -z output: the merged tree's id, then each
// conflicted path, every one ended by a NUL.
//
// A file that conflicts with a directory of the same name is listed as
// foo~<commit>, naming the side that holds it by its commit. The suffix is taken
// off, so the path is the one in the repository.
func parseConflicts(out string, commits ...string) []string {
	fields := strings.Split(out, "\x00")
	var paths []string
	seen := map[string]bool{}
	for _, f := range fields[1:] {
		for _, c := range commits {
			f = strings.TrimSuffix(f, "~"+c)
		}
		if f != "" && !seen[f] {
			seen[f] = true
			paths = append(paths, f)
		}
	}
	return paths
}

// Region is one place where a merge conflicts: the file, the line in it on
// side a where the region starts, and what each side has there.
type Region struct {
	Path         string
	Line         int
	Ours, Theirs string
}

// Bounds on what Explain reads: the conflicted files, their size, the
// regions in all and the text kept of a side.
const (
	maxExplainedFiles = 20
	maxExplainedBytes = 1 << 20
	maxRegions        = 50
	maxSideText       = 2000
)

// Explain is Predict with the regions that conflict in each text file, read
// from the conflict markers git wrote in the merged tree. A file git wrote no
// markers in, such as a binary one or one a side deleted, has no regions.
func Explain(ctx context.Context, dir string, s *gitx.Scratch, a, b string) (paths []string, regions []Region, clean bool, err error) {
	out, conflict, err := gitx.MergeTree(ctx, dir, s, a, b)
	if err != nil || !conflict {
		return nil, nil, !conflict && err == nil, err
	}
	paths = parseConflicts(out, a, b)
	tree, _, _ := strings.Cut(out, "\x00")
	texts, err := gitx.ScratchBlobs(ctx, dir, s, tree, paths[:min(len(paths), maxExplainedFiles)], maxExplainedBytes)
	if err != nil {
		// The files are still named; only where in them is not.
		return paths, nil, false, nil
	}
	for i, p := range paths {
		if i == maxExplainedFiles || len(regions) >= maxRegions {
			break
		}
		text, ok := texts[p]
		if !ok {
			continue
		}
		for _, r := range markedRegions(p, text) {
			if len(regions) == maxRegions {
				break
			}
			regions = append(regions, r)
		}
	}
	return paths, regions, false, nil
}

// markedRegions reads the conflict blocks of text: "<<<<<<<" opens one, an
// optional "|||||||" starts the common ancestor's part, "=======" the other
// side's, and ">>>>>>>" closes it. Line counts the lines of side a, the
// first, so a region's line is where it starts in that side's file.
func markedRegions(path, text string) []Region {
	var out []Region
	const (
		outside = iota
		ours
		base
		theirs
	)
	state, line := outside, 0
	var r Region
	// A side keeps what fits under maxSideText, cut on a whole character:
	// one line of a minified file may be the whole megabyte.
	keep := func(side *string, l string) {
		add := l + "\n"
		if room := maxSideText - len(*side); len(add) > room {
			add = add[:max(room, 0)]
			// Drop a character the cut left part of.
			for i := len(add) - 1; i >= 0 && i >= len(add)-utf8.UTFMax; i-- {
				if utf8.RuneStart(add[i]) {
					if !utf8.FullRuneInString(add[i:]) {
						add = add[:i]
					}
					break
				}
			}
		}
		*side += add
	}
	for _, l := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		l = strings.TrimSuffix(l, "\r")
		switch {
		case state == outside && strings.HasPrefix(l, "<<<<<<<"):
			state, r = ours, Region{Path: path, Line: line + 1}
		case state == ours && strings.HasPrefix(l, "|||||||"):
			state = base
		case (state == ours || state == base) && l == "=======":
			state = theirs
		case state == theirs && strings.HasPrefix(l, ">>>>>>>"):
			state = outside
			out = append(out, r)
		case state == outside:
			line++
		case state == ours:
			line++
			keep(&r.Ours, l)
		case state == theirs:
			keep(&r.Theirs, l)
		}
	}
	return out
}
