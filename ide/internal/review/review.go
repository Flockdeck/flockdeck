// Package review keeps the comments a user writes on a checkout's diff: drafts
// until they are sent to a session, then sent, to be resolved, until they are
// deleted or the working tree is removed. They are kept on the host, in
// reviews.json, so that every device of the user sees the same drafts and a
// reload loses none.
package review

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/store"
)

const (
	maxBody        = 8 << 10
	maxPath        = 1 << 10
	maxLines       = 200
	maxLineText    = 2 << 10
	maxPerCheckout = 200
	maxName        = 200
	maxAll         = 2000
	// maxFile is the most reviews.json may hold; a change past it is refused.
	maxFile = 4 << 20
)

// entry is a comment and the checkout folder it belongs to.
type entry struct {
	Dir     string              `json:"dir"`
	Comment proto.ReviewComment `json:"comment"`
}

// Drafts is reviews.json.
type Drafts struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	list []entry
}

// Open reads the drafts kept in dir.
func Open(dir string) (*Drafts, error) {
	d := &Drafts{path: filepath.Join(dir, "reviews.json"), now: time.Now}
	if _, _, err := statefile.Recover(d.path, &d.list); err != nil {
		return nil, err
	}
	return d, nil
}

// save writes list and keeps it only if that worked. The caller holds d.mu.
func (d *Drafts) save(list []entry) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxFile && len(list) >= len(d.list) {
		return api.Errorf(proto.CodeInvalid, "the draft comments are too large to keep. Send or delete some first")
	}
	if err := store.WriteAtomic(d.path, data); err != nil {
		return err
	}
	d.list = list
	return nil
}

// List is the drafts on the checkout at dir, oldest first.
func (d *Drafts) List(dir string) proto.ReviewCommentList {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.listLocked(dir)
}

func (d *Drafts) listLocked(dir string) proto.ReviewCommentList {
	out := proto.ReviewCommentList{Comments: []proto.ReviewComment{}}
	for _, e := range d.list {
		if e.Dir == dir {
			out.Comments = append(out.Comments, e.Comment)
		}
	}
	return out
}

// Add keeps a new draft on the checkout at dir.
func (d *Drafts) Add(dir string, at proto.LineRange, body string) (proto.ReviewCommentList, error) {
	body = strings.TrimSpace(body)
	if err := checkRange(at); err != nil {
		return proto.ReviewCommentList{}, err
	}
	if err := checkBody(body); err != nil {
		return proto.ReviewCommentList{}, err
	}
	id, err := newID()
	if err != nil {
		return proto.ReviewCommentList{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	list := slices.Clone(d.list)
	if len(list) >= maxAll || len(d.listLocked(dir).Comments) >= maxPerCheckout {
		// The oldest resolved comment makes room: it was dealt with.
		i := slices.IndexFunc(list, func(e entry) bool { return e.Dir == dir && e.Comment.Resolved })
		if i < 0 {
			return proto.ReviewCommentList{}, api.Errorf(proto.CodeInvalid, "there are too many comments. Send, resolve or delete some first")
		}
		list = slices.Delete(list, i, i+1)
	}
	list = append(list, entry{dir, proto.ReviewComment{ID: id, LineRange: at, Body: body}})
	if err := d.save(list); err != nil {
		return proto.ReviewCommentList{}, err
	}
	return d.listLocked(dir), nil
}

// Edit changes the text of a draft on the checkout at dir.
func (d *Drafts) Edit(dir, id, body string) (proto.ReviewCommentList, error) {
	body = strings.TrimSpace(body)
	if err := checkBody(body); err != nil {
		return proto.ReviewCommentList{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	i := slices.IndexFunc(d.list, func(e entry) bool { return e.Dir == dir && e.Comment.ID == id })
	if i < 0 {
		return proto.ReviewCommentList{}, api.Errorf(proto.CodeNotFound, "that comment was deleted")
	}
	if d.list[i].Comment.SentAt != "" {
		return proto.ReviewCommentList{}, api.Errorf(proto.CodeConflict, "that comment was sent to %s, so it is no longer a draft", d.list[i].Comment.SentTo)
	}
	list := slices.Clone(d.list)
	list[i].Comment.Body = body
	if err := d.save(list); err != nil {
		return proto.ReviewCommentList{}, err
	}
	return d.listLocked(dir), nil
}

// Delete forgets drafts on the checkout at dir. Ids already gone are ignored,
// as two devices can send the same drafts.
func (d *Drafts) Delete(dir string, ids []string) (proto.ReviewCommentList, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(d.list), func(e entry) bool { return e.Dir == dir && slices.Contains(ids, e.Comment.ID) })
	if len(list) != len(d.list) {
		if err := d.save(list); err != nil {
			return proto.ReviewCommentList{}, err
		}
	}
	return d.listLocked(dir), nil
}

// MarkSent keeps the drafts ids on the checkout at dir as sent to the session
// named to, now. A comment already sent keeps whom and when it was first sent
// to, as two devices can send the same drafts; ids gone are ignored.
func (d *Drafts) MarkSent(dir string, ids []string, to string) (proto.ReviewCommentList, error) {
	if to == "" || len(to) > maxName || !utf8.ValidString(to) || strings.IndexFunc(to, unicode.IsControl) >= 0 {
		return proto.ReviewCommentList{}, api.Errorf(proto.CodeInvalid, "name the session in one line of plain text")
	}
	at := d.now().UTC().Format(time.RFC3339)
	return d.change(dir, ids, func(c *proto.ReviewComment) bool {
		if c.SentAt != "" {
			return false
		}
		c.SentTo, c.SentAt = to, at
		return true
	})
}

// Resolve marks the sent comments ids on the checkout at dir resolved, or open
// again. Drafts and ids gone are left as they are.
func (d *Drafts) Resolve(dir string, ids []string, resolved bool) (proto.ReviewCommentList, error) {
	return d.change(dir, ids, func(c *proto.ReviewComment) bool {
		if c.SentAt == "" || c.Resolved == resolved {
			return false
		}
		c.Resolved = resolved
		return true
	})
}

// change applies f to the comments ids on the checkout at dir, and keeps the
// list if f changed any. No checkout holds more than maxPerCheckout, so more
// ids than that are refused.
func (d *Drafts) change(dir string, ids []string, f func(*proto.ReviewComment) bool) (proto.ReviewCommentList, error) {
	if len(ids) > maxPerCheckout {
		return proto.ReviewCommentList{}, api.Errorf(proto.CodeInvalid, "at most %d comments at once", maxPerCheckout)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	list := slices.Clone(d.list)
	changed := false
	for i := range list {
		if list[i].Dir == dir && slices.Contains(ids, list[i].Comment.ID) && f(&list[i].Comment) {
			changed = true
		}
	}
	if changed {
		if err := d.save(list); err != nil {
			return proto.ReviewCommentList{}, err
		}
	}
	return d.listLocked(dir), nil
}

// Forget deletes every comment on the checkout at dir.
func (d *Drafts) Forget(dir string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(d.list), func(e entry) bool { return e.Dir == dir })
	if len(list) == len(d.list) {
		return nil
	}
	return d.save(list)
}

// Removals says when a working tree is removed.
type Removals interface {
	OnRemoved(func(dir string))
}

// Follow forgets a working tree's drafts once it is removed. logf hears of a
// file that could not be saved; the drafts then stay until the next try.
func (d *Drafts) Follow(r Removals, logf func(format string, args ...any)) {
	r.OnRemoved(func(dir string) {
		if err := d.Forget(dir); err != nil {
			logf("the drafts of %s were not deleted: %v", dir, err)
		}
	})
}

// checkBody refuses a body that is not plain text. It is typed into a session
// as it is, where a control character would press a key.
func checkBody(body string) error {
	if body == "" || len(body) > maxBody || !utf8.ValidString(body) {
		return api.Errorf(proto.CodeInvalid, "a comment is 1 to %d KB of text", maxBody>>10)
	}
	if strings.IndexFunc(body, func(r rune) bool { return unicode.IsControl(r) && r != '\t' && r != '\n' }) >= 0 {
		return api.Errorf(proto.CodeInvalid, "a comment is plain text, without control characters")
	}
	return nil
}

// checkRange refuses a range that could not have come from a diff. The text
// is only ever shown and quoted, never used to reach a file.
func checkRange(at proto.LineRange) error {
	n := at.EndLine - at.Line + 1
	switch {
	case at.Path == "" || len(at.Path) > maxPath || strings.ContainsAny(at.Path, "\x00\r\n"):
		return api.Errorf(proto.CodeInvalid, "the comment names no file")
	case files.NotUTF8(at.Path):
		// Quoted to a session, a look-alike name could lead it to another file.
		return api.Errorf(proto.CodeInvalid, files.NotUTF8Message)
	case at.Side != proto.SideNew && at.Side != proto.SideOld:
		return api.Errorf(proto.CodeInvalid, "the side is %q, not new or old", at.Side)
	case at.Line < 1 || n < 1 || n > maxLines:
		return api.Errorf(proto.CodeInvalid, "a comment is on 1 to %d lines", maxLines)
	case len(at.Lines) != n:
		return api.Errorf(proto.CodeInvalid, "the comment has the text of %d lines, not %d", len(at.Lines), n)
	}
	for _, l := range at.Lines {
		if len(l) > maxLineText || strings.ContainsAny(l, "\r\n") {
			return api.Errorf(proto.CodeInvalid, "a line of the comment is too long")
		}
	}
	return nil
}

func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
