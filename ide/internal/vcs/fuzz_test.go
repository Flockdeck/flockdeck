package vcs

import (
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// The parsers here read git's output, which carries names, paths, messages
// and file contents that other people wrote.

func FuzzParseStatus(f *testing.F) {
	f.Add("# branch.oid abc\x00# branch.head main\x00# branch.upstream origin/main\x00# branch.ab +1 -2\x00" +
		"1 .M N... 100644 100644 100644 a b sub/f.go\x002 R. N... 100644 100644 100644 a b R100 sub/new\x00sub/old\x00? sub/u\x00u UU N... 1 2 3 4 a b c sub/c\x00")
	f.Fuzz(func(t *testing.T, out string) {
		var res proto.StatusResult
		parseStatus(out, "sub/", &res)
	})
}

// FuzzLogParse fuzzes the text of a commit's fields between the layout's
// separators, as a name, subject or message may hold anything but NUL.
func FuzzLogParse(f *testing.F) {
	f.Add("abc", "p1 p2", "A \x1e\x1fname", "a@b", "2026-01-01T00:00:00Z", "subject\r\n", "body")
	f.Fuzz(func(t *testing.T, id, parents, author, email, date, subject, body string) {
		l := newCommitLayout()
		fields := []string{id, parents, author, email, date, subject, body}
		for _, v := range fields {
			if strings.Contains(v, "\x00") {
				return
			}
		}
		out := l.record + strings.Join(fields, l.field) + "\n"
		commits, bodies := l.parse(out+out, true)
		if len(commits) != 2 || len(bodies) != 2 {
			t.Fatalf("two commits read as %d", len(commits))
		}
		if commits[0].Author != author || commits[0].Subject != strings.TrimRight(subject, "\r\n") {
			t.Fatalf("read %q %q", commits[0].Author, commits[0].Subject)
		}
		l.parse(out, false)
	})
}

func FuzzParseNameStatus(f *testing.F) {
	f.Add("M\x00a.go\x00R100\x00old\x00new\x00A\x00b\x00")
	f.Fuzz(func(t *testing.T, out string) { parseNameStatus(out) })
}

func FuzzNumstat(f *testing.F) {
	f.Add("1\t2\ta.go\x00-\t-\tbin\x003\t0\t\x00old\x00new\x00")
	f.Fuzz(func(t *testing.T, out string) {
		parseNumstat(out, false)
		parseNumstat(out, true)
		fileStats(out, 3)
		numstatPaths(out)
	})
}

func FuzzParseBlame(f *testing.F) {
	f.Add("abcdef0123456789abcdef0123456789abcdef01 1 1 2\nauthor A\nauthor-mail <a@b>\nauthor-time 1700000000\nauthor-tz +0100\nsummary s\nfilename f\n\tline one\n" +
		"abcdef0123456789abcdef0123456789abcdef01 2 2\n\tline two\n0000000000000000000000000000000000000000 3 3 1\n\tnew\n")
	f.Fuzz(func(t *testing.T, out string) { parseBlame(out) })
}

// FuzzHunks fuzzes a one-file diff through what stages, unstages and reviews
// part of it.
func FuzzHunks(f *testing.F) {
	f.Add("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,3 +1,3 @@ x\n a\n-b\n+c\n d\n@@ -10 +10,2 @@\n-e\n+f\n+g\n", 1, 2, true)
	f.Fuzz(func(t *testing.T, diff string, n, line int, reverse bool) {
		if p, ok := hunkPatch(diff, n%8); ok {
			pickLines(p, []proto.DiffLine{{Side: proto.SideNew, Line: line}, {Side: proto.SideOld, Line: line}}, reverse)
			hunkBody(p)
			atNewName(p)
		}
		var old, now int
		hunkStarts(diff, &old, &now)
		fileChunks(diff, false)
		fileChunks(diff, true)
	})
}
