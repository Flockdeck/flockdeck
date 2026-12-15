package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Claude Code keeps each conversation as <config>/projects/<folder>/<id>.jsonl,
// the folder named after the directory it ran in. It is only ever read here.

const (
	maxSlug    = 200
	maxEarlier = 100
	// titleHead is how much of the start of a conversation is read for the
	// first thing asked, and titleTail how much of its end for the title
	// Claude or the user gave it, which is one short line.
	titleHead = 256 << 10
	titleTail = 64 << 10
	// maxTitles is how many titles are kept before the cache starts over.
	maxTitles = 4096
)

func projectsDir() string {
	dir := claudeHome()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "projects")
}

// slug is the folder of a directory's conversations, and whether it was cut:
// a long name ends in a hash that is not reproduced here.
func slug(cwd string) (string, bool) {
	b := []byte{}
	for _, r := range cwd {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b = append(b, byte(r))
		case r > 0xffff:
			b = append(b, '-', '-') // Claude counts UTF-16 units
		default:
			b = append(b, '-')
		}
	}
	if len(b) > maxSlug {
		return string(b[:maxSlug]) + "-", true
	}
	return string(b), false
}

// conversationDirs are the folders that hold cwd's conversations. Claude Code
// names the folder after the directory it runs in with links resolved, so a
// folder reached through a symbolic link (on macOS, anything under /var or
// /tmp) has its conversations under the resolved path's name, and any kept
// under the link's own name are found too.
func conversationDirs(cwd string) []string {
	root := projectsDir()
	if root == "" {
		return nil
	}
	cwds := []string{cwd}
	if real, err := filepath.EvalSymlinks(cwd); err == nil && real != cwd {
		cwds = []string{real, cwd}
	}
	var out []string
	for _, dir := range cwds {
		for _, d := range namedDirs(root, dir) {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

// namedDirs are the folders under root named for the directory cwd.
func namedDirs(root, cwd string) []string {
	name, cut := slug(cwd)
	if !cut {
		return []string{filepath.Join(root, name)}
	}
	all, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range all {
		if e.IsDir() && strings.HasPrefix(e.Name(), name) {
			out = append(out, filepath.Join(root, e.Name()))
		}
	}
	return out
}

// transcriptPath is the stored conversation, or empty if there is none:
// --resume of one that does not exist fails.
func transcriptPath(cwd, id string) string {
	if !validID(id) {
		return ""
	}
	for _, dir := range conversationDirs(cwd) {
		p := filepath.Join(dir, id+".jsonl")
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// openRegular opens path if it is a regular file, or a link to one: a pipe or
// a device there would hold the reader.
func openRegular(path string) (*os.File, error) {
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return os.Open(path)
}

// listWorktrees runs git; a test counts it.
var listWorktrees = gitx.List

type found struct {
	id, path, checkout, title string
	updated                   time.Time
}

// conversations lists those of a project and its worktrees, newest first,
// without titles.
func (m *Manager) conversations(projectID string) ([]found, error) {
	project, err := m.o.Projects.Get(projectID)
	if err != nil {
		return nil, err
	}
	checkouts := []string{project.Root}
	if trees, err := listWorktrees(project.Root); err == nil {
		for _, t := range trees {
			if p := filepath.Clean(t.Path); p != project.Root {
				checkouts = append(checkouts, p)
			}
		}
	}
	var out []found
	seen := map[string]bool{}
	for _, checkout := range checkouts {
		for _, dir := range conversationDirs(checkout) {
			files, _ := os.ReadDir(dir)
			for _, f := range files {
				id, ok := strings.CutSuffix(f.Name(), ".jsonl")
				if !ok || !validID(id) || strings.HasPrefix(id, "agent-") || seen[id] {
					continue
				}
				// A link counts only if it leads to a regular file.
				info, err := os.Stat(filepath.Join(dir, f.Name()))
				if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
					continue
				}
				seen[id] = true
				out = append(out, found{id: id, path: filepath.Join(dir, f.Name()), checkout: checkout, updated: info.ModTime()})
			}
		}
	}
	slices.SortFunc(out, func(a, b found) int { return b.updated.Compare(a.updated) })
	m.places.keep(projectID, out)
	return out, nil
}

func (m *Manager) conversation(projectID, id string) (found, error) {
	if _, err := m.o.Projects.Get(projectID); err != nil {
		return found{}, err
	}
	if f, ok := m.places.get(projectID, id); ok {
		f.title = m.titles.title(f.path)
		return f, nil
	}
	all, err := m.conversations(projectID)
	if err != nil {
		return found{}, err
	}
	for _, f := range all {
		if f.id == id {
			f.title = m.titles.title(f.path)
			return f, nil
		}
	}
	return found{}, api.Errorf(proto.CodeNotFound, "that conversation is not stored")
}

// places keeps where each conversation was last found. Listing them runs git
// for the project's worktrees, and a long conversation is read a page at a
// time: each page, and a conversation opened from a list or a search, finds
// its file here.
type places struct {
	mu sync.Mutex
	at map[[2]string]found
}

// keep notes where a project's conversations are.
func (p *places) keep(projectID string, all []found) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.at == nil || len(p.at)+len(all) > maxTitles {
		p.at = map[[2]string]found{}
	}
	for _, f := range all {
		p.at[[2]string{projectID, f.id}] = f
	}
}

// get is where the conversation was found, while its file is still there,
// in a checkout that is still there.
func (p *places) get(projectID, id string) (found, bool) {
	p.mu.Lock()
	f, ok := p.at[[2]string{projectID, id}]
	p.mu.Unlock()
	if !ok {
		return found{}, false
	}
	info, err := os.Stat(f.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return found{}, false
	}
	if dir, err := os.Stat(f.checkout); err != nil || !dir.IsDir() {
		return found{}, false
	}
	f.updated = info.ModTime()
	return f, true
}

// Earlier lists a project's past conversations that no session holds.
func (m *Manager) Earlier(projectID string) (proto.EarlierList, error) {
	list := proto.EarlierList{Conversations: []proto.EarlierConversation{}}
	all, err := m.conversations(projectID)
	if err != nil {
		return list, err
	}
	open := map[string]bool{}
	for _, s := range m.List() {
		if s.State != proto.StateExited && s.TermID != "" {
			open[s.ConversationID] = true
		}
	}
	for _, f := range all {
		if open[f.id] {
			continue
		}
		t := m.titles.title(f.path)
		if t == "" {
			continue // nothing was ever said in it
		}
		list.Conversations = append(list.Conversations, proto.EarlierConversation{
			ConversationID: f.id, Title: t, UpdatedAt: f.updated.UTC().Format(time.RFC3339),
		})
		if len(list.Conversations) == maxEarlier {
			break
		}
	}
	return list, nil
}

// titles keeps each conversation's title with the size and modification
// time of its file when it was read, so a list of earlier conversations reads
// only those that changed.
type titles struct {
	mu   sync.Mutex
	kept map[string]keptTitle
}

type keptTitle struct {
	size  int64
	mod   time.Time
	title string
}

// title is the conversation's title if Claude or the user gave it one, else
// the first thing asked, from the cache while the file is as it was.
func (c *titles) title(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	c.mu.Lock()
	k, ok := c.kept[path]
	c.mu.Unlock()
	if ok && k.size == info.Size() && k.mod.Equal(info.ModTime()) {
		return k.title
	}
	t := readTitle(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil || len(c.kept) >= maxTitles {
		c.kept = map[string]keptTitle{}
	}
	c.kept[path] = keptTitle{info.Size(), info.ModTime(), t}
	return t
}

// titleLine is a transcript line that can hold a title. Lines are checked
// for these words before they are parsed, so tool results are skipped.
type titleLine struct {
	Type    string `json:"type"`
	Custom  string `json:"customTitle"`
	AI      string `json:"aiTitle"`
	Summary string `json:"summary"`
	Meta    bool   `json:"isMeta"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

var (
	titleWords = [][]byte{[]byte(`"custom-title"`), []byte(`"ai-title"`), []byte(`"summary"`)}
	userWord   = []byte(`"user"`)
)

// readTitle reads a conversation's title from the two ends of its file.
func readTitle(path string) string {
	f, err := openRegular(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var custom, generated, asked string
	scan := func(r io.Reader) {
		br := bufio.NewReaderSize(r, 64<<10)
		for {
			line, err := br.ReadBytes('\n')
			wanted := asked == "" && bytes.Contains(line, userWord) ||
				slices.ContainsFunc(titleWords, func(w []byte) bool { return bytes.Contains(line, w) })
			var entry titleLine
			if wanted && json.Unmarshal(bytes.TrimSpace(line), &entry) == nil {
				switch entry.Type {
				case "custom-title":
					custom = entry.Custom
				case "ai-title":
					generated = entry.AI
				case "summary":
					generated = entry.Summary
				case "user":
					var text string
					// Tool results are lists; commands and their output start
					// with a tag.
					if asked == "" && !entry.Meta && json.Unmarshal(entry.Message.Content, &text) == nil &&
						!strings.HasPrefix(text, "<") {
						asked = text
					}
				}
			}
			if err != nil {
				return
			}
		}
	}
	scan(io.LimitReader(f, titleHead))
	if fi, err := f.Stat(); err == nil && fi.Size() > titleHead {
		if _, err := f.Seek(max(titleHead, fi.Size()-titleTail), io.SeekStart); err == nil {
			scan(f)
		}
	}
	for _, t := range []string{custom, generated, asked} {
		if t = shorten(t); t != "" {
			return t
		}
	}
	return ""
}
