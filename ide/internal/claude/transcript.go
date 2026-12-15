package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Searching and exporting what was said in a project's conversations, from
// the transcripts Claude Code stores.

const (
	maxLine      = 1 << 20  // longer lines hold tool output, and are passed over
	maxScan      = 64 << 20 // of one conversation, by a search
	maxSearched  = 200      // conversations, newest first
	maxMatches   = 50
	maxSnippets  = 3
	snippetRunes = 160
	maxQuery     = 200
	maxExport    = 8 << 20
	// maxSearchRead and maxExportRead bound the bytes one search or export
	// reads: a transcript is mostly tool output, which is passed over.
	maxSearchRead = 512 << 20
	maxExportRead = 512 << 20
	// A page of a conversation read in the app: at most this many messages,
	// this much of their text, and this many bytes of its file read.
	maxPageTurns = 200
	maxPageText  = 1 << 20
	maxPageRead  = 64 << 20
)

// said is one message: who said it, its text, and the tools it used.
type said struct {
	claude bool
	text   string
	tools  []string
}

// messages calls f with each message of the transcript, in order, until f
// returns false. Tool results, commands and the CLI's own notes are left out.
func messages(r io.Reader, f func(said) bool) error {
	return messagesIn(r, nil, f)
}

// messagesIn is messages, leaving out the lines keep says no to before they
// are parsed. A nil keep keeps every line.
func messagesIn(r io.Reader, keep func(line []byte) bool, f func(said) bool) error {
	_, err := messagesAt(r, keep, func(s said, _ int64) bool { return f(s) })
	return err
}

// messagesAt is messages, with how many bytes of r come before the line after
// each message. It returns how many bytes of r come before the line after the
// last whole line it read.
func messagesAt(r io.Reader, keep func(line []byte) bool, f func(said, int64) bool) (lines int64, err error) {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	var at int64
	long := false
	for {
		chunk, err := br.ReadSlice('\n')
		at += int64(len(chunk))
		if err == nil {
			lines = at
		}
		if !long && len(line)+len(chunk) <= maxLine {
			line = append(line, chunk...)
		} else {
			line, long = line[:0], true
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if !long && (keep == nil || keep(line)) {
			if m, ok := message(bytes.TrimSpace(line)); ok && !f(m, at) {
				return lines, nil
			}
		}
		line, long = line[:0], false
		if err == io.EOF {
			return lines, nil
		}
		if err != nil {
			return lines, err
		}
	}
}

func message(line []byte) (said, bool) {
	var entry struct {
		Type    string `json:"type"`
		Meta    bool   `json:"isMeta"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if len(line) == 0 || json.Unmarshal(line, &entry) != nil || entry.Meta || (entry.Type != "user" && entry.Type != "assistant") {
		return said{}, false
	}
	m := said{claude: entry.Type == "assistant"}
	var text string
	if json.Unmarshal(entry.Message.Content, &text) == nil {
		// Commands and their output start with a tag.
		if strings.HasPrefix(text, "<") {
			return said{}, false
		}
		m.text = text
	} else {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Name string `json:"name"`
		}
		if json.Unmarshal(entry.Message.Content, &blocks) != nil {
			return said{}, false
		}
		var parts []string
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if b.Text != "" && !strings.HasPrefix(b.Text, "<") {
					parts = append(parts, b.Text)
				}
			case "tool_use":
				if b.Name != "" {
					m.tools = append(m.tools, b.Name)
				}
			}
		}
		m.text = strings.Join(parts, "\n\n")
	}
	m.text = strings.TrimSpace(m.text)
	return m, m.text != "" || len(m.tools) > 0
}

// oneLine is text with no character a page would not show, its runs of spaces
// and lines made one space.
func oneLine(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			return ' '
		case api.Hidden(string(r), ""):
			return -1
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// snippet is the text around the match at [from, to), at most snippetRunes long.
func snippet(text string, from, to int) string {
	before, match, after := oneLine(text[:from]), oneLine(text[from:to]), oneLine(text[to:])
	room := max(0, snippetRunes-utf8.RuneCountInString(match))
	lead := []rune(before)
	if len(lead) > room/3 {
		lead = append([]rune("..."), lead[len(lead)-room/3:]...)
	}
	tail := []rune(after)
	if rest := room - len(lead); len(tail) > rest {
		tail = append(tail[:max(0, rest)], []rune("...")...)
	}
	return strings.TrimSpace(string(lead) + " " + match + " " + string(tail))
}

// Search finds the conversations of a project that said the query, newest
// first, each with a few lines around what matched.
func (m *Manager) Search(ctx context.Context, projectID, query string) (proto.SessionSearchResult, error) {
	result := proto.SessionSearchResult{Matches: []proto.ConversationMatch{}}
	query = strings.TrimSpace(query)
	if n := utf8.RuneCountInString(query); n < 2 || n > maxQuery || api.Hidden(query, "") {
		return result, api.Errorf(proto.CodeInvalid, "search for 2 to %d characters on one line", maxQuery)
	}
	find := regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	keep := mayHold(query)
	all, err := m.conversations(projectID)
	if err != nil {
		return result, err
	}
	held := map[string]string{}
	for _, s := range m.List() {
		if s.ProjectID == projectID {
			held[s.ConversationID] = s.ID
		}
	}
	left := m.searchRead
	for i, f := range all {
		if i == maxSearched || ctx.Err() != nil {
			break
		}
		if left <= 0 {
			// The budget is spent: older conversations may say it too.
			result.More = true
			break
		}
		var snippets []string
		if file, err := openRegular(f.path); err == nil {
			r := &counted{r: io.LimitReader(file, min(maxScan, left))}
			_ = messagesIn(r, keep, func(s said) bool {
				for _, at := range find.FindAllStringIndex(s.text, maxSnippets-len(snippets)) {
					who := "You: "
					if s.claude {
						who = "Claude: "
					}
					snippets = append(snippets, who+snippet(s.text, at[0], at[1]))
				}
				return len(snippets) < maxSnippets
			})
			file.Close()
			left -= r.n
		}
		if len(snippets) == 0 {
			continue
		}
		if len(result.Matches) == maxMatches {
			result.More = true
			break
		}
		result.Matches = append(result.Matches, proto.ConversationMatch{
			ConversationID: f.id, Title: m.titleOr(f.path), UpdatedAt: f.updated.UTC().Format(time.RFC3339),
			SessionID: held[f.id], Snippets: snippets,
		})
	}
	return result, nil
}

// mayHold is a check of a transcript line before it is parsed: whether it can
// hold query as text. A transcript is mostly tool output, and parsing every
// line was most of a search's time. For a query of ASCII, the line's text
// differs from its bytes only where JSON escapes a character, and case
// folding matches it to two characters beyond ASCII: K, the Kelvin sign,
// and the long s. A line that holds none of those and not the query, case
// aside, cannot hold it. Nil, for a query that is not ASCII or that JSON
// would escape, keeps every line.
func mayHold(query string) func(line []byte) bool {
	q := []byte(strings.ToLower(query))
	for _, c := range q {
		if c >= utf8.RuneSelf || c < ' ' || c == '"' || c == '\\' || c == '/' {
			return nil
		}
	}
	var lower []byte
	return func(line []byte) bool {
		lower = slices.Grow(lower[:0], len(line))[:len(line)]
		var high, escaped bool
		for i, c := range line {
			lower[i] = asciiLower[c]
			high = high || c >= utf8.RuneSelf
			escaped = escaped || c == '\\'
		}
		if bytes.Contains(lower, q) || high && (bytes.Contains(lower, kelvin) || bytes.Contains(lower, longS)) {
			return true
		}
		if !escaped {
			return false
		}
		// \uXXXX: a printable ASCII character, or one of the two, written
		// escaped. The control characters of terminal output are common in
		// tool results, and no query holds one. Escapes are read in order:
		// in C:\\Users the u follows an escaped backslash.
		for i := 0; i+1 < len(lower); i++ {
			if lower[i] != '\\' {
				continue
			}
			i++
			if lower[i] != 'u' {
				continue
			}
			v, err := strconv.ParseUint(string(lower[i+1:min(i+5, len(lower))]), 16, 32)
			if err != nil || ' ' <= v && v < 0x7f || v == 0x212a || v == 0x17f {
				return true
			}
		}
		return false
	}
}

var (
	kelvin = []byte("\u212a")
	longS  = []byte("\u017f")
	// asciiLower is each byte with A to Z as a to z.
	asciiLower = func() (t [256]byte) {
		for i := range t {
			t[i] = byte(i)
			if 'A' <= i && i <= 'Z' {
				t[i] += 'a' - 'A'
			}
		}
		return t
	}()
)

// counted is a reader that counts what was read through it.
type counted struct {
	r io.Reader
	n int64
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (m *Manager) titleOr(path string) string {
	if t := m.titles.title(path); t != "" {
		return t
	}
	return "Conversation"
}

// Turns is a page of a conversation's messages, from after, a place in its
// file that an earlier page gave as Next. A page ends at its count of
// messages, its share of text, or its read budget, whichever comes first, so
// a long conversation is read a page at a time and never whole.
func (m *Manager) Turns(projectID, conversationID string, after int64) (proto.TurnsPage, error) {
	page := proto.TurnsPage{Turns: []proto.Turn{}}
	f, err := m.conversation(projectID, conversationID)
	if err != nil {
		return page, err
	}
	page.Title, page.UpdatedAt = m.titleOr(f.path), f.updated.UTC().Format(time.RFC3339)
	file, err := openRegular(f.path)
	if err != nil {
		return page, api.Errorf(proto.CodeNotFound, "that conversation is not stored")
	}
	defer file.Close()
	if err := startOfLine(file, after); err != nil {
		return page, err
	}
	text, full := 0, false
	end := after
	r := &counted{r: io.LimitReader(file, m.pageRead)}
	lines, err := messagesAt(r, nil, func(s said, at int64) bool {
		page.Turns = append(page.Turns, proto.Turn{Claude: s.claude, Text: s.text, Tools: s.tools})
		text += len(s.text)
		end = after + at
		full = len(page.Turns) == m.pageTurns || text >= maxPageText
		return !full
	})
	if err != nil {
		return page, err
	}
	// The budget can end a message's line just before its newline, which
	// leaves it whole but unended: it is the next page's first, which starts
	// at that line.
	if r.n == m.pageRead && end > after+lines {
		page.Turns = page.Turns[:len(page.Turns)-1]
		end, full = after+lines, false
	}
	// The read budget ran out, as in a long stretch of tool output: the next
	// page goes on from the last whole line read. A line longer than the
	// whole budget ends the conversation there.
	if !full && r.n == m.pageRead {
		end = max(end, after+lines)
		full = end > after
	}
	if info, err := file.Stat(); err == nil && full && end < info.Size() {
		page.Next = end
	}
	return page, nil
}

// startOfLine seeks file to at, which must be the start of one of its lines.
func startOfLine(file *os.File, at int64) error {
	bad := api.Errorf(proto.CodeInvalid, "that is not a place in the conversation")
	if at == 0 {
		return nil
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if at < 0 || at > info.Size() {
		return bad
	}
	var before [1]byte
	if _, err := file.ReadAt(before[:], at-1); err != nil || before[0] != '\n' {
		return bad
	}
	_, err = file.Seek(at, io.SeekStart)
	return err
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N} _-]+`)

// Transcript is a conversation as Markdown, and a file name for it.
func (m *Manager) Transcript(projectID, conversationID string) (name string, text []byte, err error) {
	f, err := m.conversation(projectID, conversationID)
	if err != nil {
		return "", nil, err
	}
	file, err := openRegular(f.path)
	if err != nil {
		return "", nil, api.Errorf(proto.CodeNotFound, "that conversation is not stored")
	}
	defer file.Close()
	heading := m.titleOr(f.path)
	var b bytes.Buffer
	b.WriteString("# " + oneLine(heading) + "\n\n" + f.updated.UTC().Format("2 January 2006, 15:04 UTC") + "\n")
	first, lastClaude := true, false
	// One byte past the cap says the conversation is longer than it.
	r := &counted{r: io.LimitReader(file, m.exportRead+1)}
	err = messages(r, func(s said) bool {
		// Claude's turn is several messages, under one heading.
		if first || s.claude != lastClaude {
			if s.claude {
				b.WriteString("\n## Claude\n")
			} else {
				b.WriteString("\n## You\n")
			}
			first, lastClaude = false, s.claude
		}
		if s.text != "" {
			b.WriteString("\n" + s.text + "\n")
		}
		if len(s.tools) > 0 {
			b.WriteString("\n_Used " + strings.Join(s.tools, ", ") + "._\n")
		}
		return b.Len() <= maxExport
	})
	if err != nil {
		return "", nil, err
	}
	if b.Len() > maxExport {
		return "", nil, api.Errorf(proto.CodeTooLarge, "the conversation is over %d MB as text", maxExport>>20)
	}
	if r.n > m.exportRead {
		return "", nil, api.Errorf(proto.CodeTooLarge, "the conversation's file is over %d MB", m.exportRead>>20)
	}
	name = strings.Trim(unsafeName.ReplaceAllString(heading, "-"), " -")
	if r := []rune(name); len(r) > 60 {
		name = strings.TrimRight(string(r[:60]), " -")
	}
	if name == "" {
		name = "conversation"
	}
	return name + ".md", b.Bytes(), nil
}
