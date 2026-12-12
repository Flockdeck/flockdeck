package vcs

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// reviewDiff is a diff as the review shows it, of span: a range of commits
// with branchDiffArgs, or a commit against the working tree with
// worktreeDiffArgs. Every file is listed with its counts;
// the patch holds the hunks of the files, in order, that fit in maxMergeDiff
// bytes, and those after are Cut. Generated files, such as lockfiles, are
// listed without their hunks, which would spend the patch's bytes on lines no
// one reads. Files in Flockdeck's state folder are left out. more says the
// list stopped at proto.MaxReviewFiles.
func reviewDiff(ctx context.Context, dir string, diff []string, span string) (patch string, list []proto.ReviewFile, more bool, err error) {
	prefix, err := repo(ctx, dir)
	if err != nil {
		return "", nil, false, err
	}
	// Renames paired, as the patch pairs them, so each file is one record.
	stat, statCut, err := gitx.ReadOnlyPrefix(ctx, dir, maxLogRead, statArgs(diff, span, "-z", "--find-renames")...)
	if err != nil {
		return "", nil, false, gitFailed(err)
	}
	stats := parseNumstat(stat, statCut)
	var skip []string
	patched := 0
	for i := range stats {
		if stats[i].Generated = generated(stats[i].Path); stats[i].Generated {
			skip = append(skip, ":(top,exclude,literal)"+stats[i].Path)
		} else {
			patched++
		}
	}
	// diff-index writes a patch only when asked.
	text, cut, err := gitx.ReadOnlyPrefix(ctx, dir, maxMergeDiff, slices.Concat(diff, []string{"--patch", span, "--"}, skip)...)
	if err != nil {
		return "", nil, false, gitFailed(err)
	}
	chunks := fileChunks(text, cut)
	// Both list the files in the same order; were they ever to differ,
	// no file's hunks are trusted to be its own.
	if !cut && len(chunks) != patched {
		chunks = nil
	}
	// The diff names files from the top, so the shield is asked from there:
	// a state folder outside a subfolder checkout is left out too.
	hidden := files.Shielded(topOf(dir, prefix))
	var b strings.Builder
	list = []proto.ReviewFile{}
	next := 0
	for _, f := range stats {
		// The patch has a chunk for each file but the generated ones, hidden or not.
		chunk := next
		if !f.Generated {
			next++
		}
		if hidden(f.Path) || f.From != "" && hidden(f.From) {
			continue
		}
		rel, inside := strings.CutPrefix(f.Path, prefix)
		if len(list) == proto.MaxReviewFiles {
			return b.String(), list, true, nil
		}
		if inside {
			f.Rel = rel
		}
		switch {
		case f.Generated:
		case chunk < len(chunks):
			b.WriteString(chunks[chunk])
		default:
			f.Cut = true
		}
		list = append(list, f)
	}
	return b.String(), list, statCut, nil
}

// lockfiles are written by package managers, from what their manifests say.
var lockfiles = map[string]bool{
	"package-lock.json": true, "npm-shrinkwrap.json": true, "yarn.lock": true, "pnpm-lock.yaml": true, "bun.lockb": true, "bun.lock": true,
	"go.sum": true, "Cargo.lock": true, "poetry.lock": true, "Pipfile.lock": true, "uv.lock": true, "Gemfile.lock": true,
	"composer.lock": true, "packages.lock.json": true, "flake.lock": true, "Package.resolved": true, "pubspec.lock": true, "mix.lock": true,
}

// generated reports whether path names a file a program writes and a review
// need not read line by line: a lockfile, minified code, a source map, or
// code generated from protocol buffers.
func generated(path string) bool {
	name := path[strings.LastIndexByte(path, '/')+1:]
	if lockfiles[name] {
		return true
	}
	for _, end := range []string{".min.js", ".min.css", ".js.map", ".css.map", ".pb.go", "_pb2.py"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

// parseNumstat reads git diff --numstat -z: "added\tremoved\tpath\0", or for a
// rename "added\tremoved\t\0from\0to\0", with "-" for both counts of a binary
// file. Cut, the last record may be partial and is left out.
func parseNumstat(out string, cut bool) []proto.ReviewFile {
	fields := strings.Split(out, "\x00")
	var list []proto.ReviewFile
	for i := 0; i < len(fields); i++ {
		parts := strings.SplitN(fields[i], "\t", 3)
		if len(parts) < 3 {
			continue
		}
		f := proto.ReviewFile{Path: parts[2]}
		if f.Path == "" {
			if i+2 >= len(fields) {
				break
			}
			f.From, f.Path = fields[i+1], fields[i+2]
			i += 2
		}
		if parts[0] == "-" {
			f.Binary = true
		} else {
			f.Added, _ = strconv.Atoi(parts[0])
			f.Removed, _ = strconv.Atoi(parts[1])
		}
		list = append(list, f)
	}
	// A record ends in "\0": without the last one's, it may be partial.
	if cut && len(list) > 0 && !strings.HasSuffix(out, "\x00") {
		list = list[:len(list)-1]
	}
	return list
}

// fileChunks splits a patch at each "diff --git" line into the patch of each
// file. A file that changed between a file and a link is written as two, each
// with the same "diff --git" line, and is one here. Cut, the last may be
// partial and is left out.
func fileChunks(text string, cut bool) []string {
	// Where each file's patch starts: the start of each "diff --git" line
	// not the same as the one before. Each chunk is a slice of text, with
	// nothing copied.
	var starts []int
	prev := ""
	for at := 0; at < len(text); {
		end := strings.IndexByte(text[at:], '\n') + 1
		if end == 0 {
			end = len(text) - at
		}
		line := text[at : at+end]
		if strings.HasPrefix(line, "diff --git ") {
			if line != prev {
				starts = append(starts, at)
			}
			prev = line
		}
		at += end
	}
	chunks := make([]string, len(starts))
	for k, start := range starts {
		end := len(text)
		if k+1 < len(starts) {
			end = starts[k+1]
		}
		chunks[k] = text[start:end]
	}
	if cut && len(chunks) > 0 {
		chunks = chunks[:len(chunks)-1]
	}
	return chunks
}

// topOf is the top of the repository whose checkout at dir is the folder
// prefix ("sub/", as git rev-parse --show-prefix gives it) below the top.
func topOf(dir, prefix string) string {
	for range strings.Count(prefix, "/") {
		dir = filepath.Dir(dir)
	}
	return dir
}
