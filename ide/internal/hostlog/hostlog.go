// Package hostlog is the host's log file: logs/host.log in the state directory,
// five files of 5 MB. What is written to it is scrubbed of anything that looks
// like a token or key first.
package hostlog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const (
	files    = 5
	fileSize = 5 << 20
)

// Log writes the rotating file. A write never fails the caller: a log that
// cannot be written must not stop the host.
type Log struct {
	path string
	max  int64

	mu     sync.Mutex
	f      *os.File
	size   int64
	closed bool
}

// Open returns the log kept under dir.
func Open(dir string) (*Log, error) {
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return nil, err
	}
	l := &Log{path: filepath.Join(logs, "host.log"), max: fileSize}
	return l, l.open()
}

func (l *Log) open() error {
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, fi.Size()
	return nil
}

var secrets = []*regexp.Regexp{
	regexp.MustCompile(`(?s)-----BEGIN [^-]*PRIVATE KEY-----.*?(-----END [^-]*-----|\z)`),
	regexp.MustCompile(`\b(sk|ghp|gho|github_pat|xox[abp])[-_][A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`(?i)\b((token|secret|password|api[-_]?key|authorization)["']?\s*[=:]\s*["']?(bearer\s+)?)[^\s"'&,]+`),
	regexp.MustCompile(`(?i)(#[a-z]+=|\bbearer\s+)[A-Za-z0-9._~+/=-]{8,}`),
	regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`),
	// An OAuth or pairing code is long; "exit code: 1" is not one.
	regexp.MustCompile(`(?i)\b(code["']?\s*[=:]\s*["']?)[A-Za-z0-9._~+/=-]{6,}`),
}

// keepsName are the patterns whose first group, the name of what is hidden,
// stays in the text.
var keepsName = map[int]bool{2: true, 3: true, 5: true}

var long = regexp.MustCompile(`[A-Za-z0-9_+=-]{40,}`)

// Scrub takes out what looks like a secret.
func Scrub(s string) string {
	for i, re := range secrets {
		with := "[hidden]"
		if keepsName[i] {
			with = "${1}[hidden]"
		}
		s = re.ReplaceAllString(s, with)
	}
	// A long run of mixed case and digits is a key; a long file name is not.
	return long.ReplaceAllStringFunc(s, func(m string) string {
		if strings.ContainsAny(m, "0123456789") && m != strings.ToLower(m) && m != strings.ToUpper(m) {
			return "[hidden]"
		}
		return m
	})
}

// Write appends one log message.
func (l *Log) Write(p []byte) (int, error) {
	b := []byte(Scrub(string(p)))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return len(p), nil
	}
	if l.size > 0 && l.size+int64(len(b)) > l.max {
		l.rotate()
	}
	// A rotation that could not open the new file is tried again, so one
	// failure does not end the log for the rest of the host's life.
	if l.f == nil {
		_ = l.open()
	}
	if l.f != nil {
		n, _ := l.f.Write(b)
		l.size += int64(n)
	}
	return len(p), nil
}

func (l *Log) old(i int) string { return fmt.Sprintf("%s.%d", l.path, i) }

func (l *Log) rotate() {
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
	os.Remove(l.old(files - 1))
	for i := files - 2; i >= 1; i-- {
		os.Rename(l.old(i), l.old(i+1))
	}
	os.Rename(l.path, l.old(1))
	if err := l.open(); err != nil {
		l.size = 0
	}
}

// Close lets go of the file.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// Tail returns the last n lines of the current file, from no more than its
// last 256 KiB.
func (l *Log) Tail(n int) ([]string, error) {
	const most = 256 << 10
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.Open(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	from := max(0, fi.Size()-most)
	b, err := io.ReadAll(io.NewSectionReader(f, from, most))
	if err != nil {
		return nil, err
	}
	if from > 0 {
		_, b, _ = bytes.Cut(b, []byte("\n")) // part of a line
	}
	lines := []string{}
	if s := strings.TrimRight(string(b), "\n"); s != "" {
		lines = strings.Split(s, "\n")
	}
	return lines[max(0, len(lines)-n):], nil
}

// Size is how many bytes All would return now.
func (l *Log) Size() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var n int64
	for i := range files {
		path := l.path
		if i > 0 {
			path = l.old(i)
		}
		if fi, err := os.Stat(path); err == nil {
			n += fi.Size()
		}
	}
	return n
}

// All returns every file's text, oldest first.
func (l *Log) All() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []byte
	for i := files - 1; i >= 0; i-- {
		path := l.path
		if i > 0 {
			path = l.old(i)
		}
		b, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}
