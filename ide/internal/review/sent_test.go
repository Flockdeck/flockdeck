package review

import (
	"errors"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A sent comment is kept, saying to whom and when, and can be resolved and
// reopened; it is no longer a draft to edit. Two devices may mark the same
// comments sent: the first send counts.
func TestSentCommentsAreKeptAndCanBeResolved(t *testing.T) {
	state := t.TempDir()
	d := open(t, state)
	d.now = func() time.Time { return time.Date(2026, 12, 11, 14, 5, 0, 0, time.UTC) }
	l, _ := d.Add("/work/a", on(1, "a"), "first")
	first := l.Comments[0].ID
	l, _ = d.Add("/work/a", on(2, "b"), "second")
	second := l.Comments[1].ID

	l, err := d.MarkSent("/work/a", []string{first, "gone"}, "Moves")
	if err != nil {
		t.Fatal(err)
	}
	if c := l.Comments[0]; c.SentTo != "Moves" || c.SentAt != "2026-12-11T14:05:00Z" || c.Resolved {
		t.Fatalf("sent comment %+v", c)
	}
	if c := l.Comments[1]; c.SentTo != "" || c.SentAt != "" {
		t.Fatalf("a draft not sent was marked %+v", c)
	}
	if l, _ := d.MarkSent("/work/a", []string{first}, "Other"); l.Comments[0].SentTo != "Moves" {
		t.Fatal("a second send changed whom it went to")
	}
	if _, err := d.MarkSent("/work/b", []string{second}, "Moves"); err != nil || d.List("/work/a").Comments[1].SentTo != "" {
		t.Fatal("a comment was marked sent through another checkout")
	}
	code(t, editErr(d, first), proto.CodeConflict)

	if l, err = d.Resolve("/work/a", []string{first, second}, true); err != nil {
		t.Fatal(err)
	}
	if !l.Comments[0].Resolved || l.Comments[1].Resolved {
		t.Fatalf("resolved %v, %v: only a sent comment can be", l.Comments[0].Resolved, l.Comments[1].Resolved)
	}
	if c := open(t, state).List("/work/a").Comments[0]; !c.Resolved || c.SentTo != "Moves" {
		t.Fatalf("after a restart %+v", c)
	}
	if l, _ = d.Resolve("/work/a", []string{first}, false); l.Comments[0].Resolved {
		t.Fatal("the comment was not reopened")
	}
}

// The name a comment went to is shown as text: it is a session's name, one
// line of plain text.
func TestASentCommentNamesItsSessionPlainly(t *testing.T) {
	d := open(t, t.TempDir())
	l, _ := d.Add("/work/a", on(1, "a"), "first")
	for _, to := range []string{"", "two\nlines", "esc\x1b[31m", string(make([]byte, maxName+1))} {
		code(t, sentErr(d, l.Comments[0].ID, to), proto.CodeInvalid)
	}
}

// A full checkout makes room by dropping its oldest resolved comment; with
// none resolved, a new draft is refused as before.
func TestResolvedCommentsMakeRoom(t *testing.T) {
	d := open(t, t.TempDir())
	var ids []string
	for i := range maxPerCheckout {
		l, err := d.Add("/work/a", on(i+1, "a"), "x")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, l.Comments[i].ID)
	}
	if _, err := d.Add("/work/a", on(1, "a"), "over"); err == nil {
		t.Fatal("a draft over the limit was added")
	}
	_, _ = d.MarkSent("/work/a", ids[3:5], "Moves")
	_, _ = d.Resolve("/work/a", ids[3:5], true)
	l, err := d.Add("/work/a", on(1, "a"), "over")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Comments) != maxPerCheckout || l.Comments[3].ID != ids[4] || l.Comments[len(l.Comments)-1].Body != "over" {
		t.Fatalf("%d comments, the fourth %s", len(l.Comments), l.Comments[3].ID)
	}
}

// No checkout holds more comments than maxPerCheckout, so no call names more.
func TestTooManyIDsAreRefused(t *testing.T) {
	d := open(t, t.TempDir())
	ids := make([]string, maxPerCheckout+1)
	_, err := d.MarkSent("/work/a", ids, "Moves")
	code(t, err, proto.CodeInvalid)
	_, err = d.Resolve("/work/a", ids, true)
	code(t, err, proto.CodeInvalid)
}

func editErr(d *Drafts, id string) error {
	_, err := d.Edit("/work/a", id, "changed")
	return err
}

func sentErr(d *Drafts, id, to string) error {
	_, err := d.MarkSent("/work/a", []string{id}, to)
	return err
}

func code(t *testing.T, err error, want proto.Code) {
	t.Helper()
	var pe *proto.Error
	if !errors.As(err, &pe) || pe.Code != want {
		t.Fatalf("error %v, want code %s", err, want)
	}
}
