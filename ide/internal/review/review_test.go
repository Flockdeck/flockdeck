package review

import (
	"context"
	"errors"
	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func on(line int, text ...string) proto.LineRange {
	return proto.LineRange{Path: "src/a.go", Side: proto.SideNew, Line: line, EndLine: line + len(text) - 1, Lines: text}
}

func open(t *testing.T, dir string) *Drafts {
	t.Helper()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func bodies(l proto.ReviewCommentList) string {
	var out []string
	for _, c := range l.Comments {
		out = append(out, c.Body)
	}
	return strings.Join(out, "|")
}

// Drafts outlive the host, and each checkout has its own.
func TestDraftsAreKeptPerCheckoutAcrossARestart(t *testing.T) {
	state := t.TempDir()
	d := open(t, state)
	if _, err := d.Add("/work/a", on(3, "x := 1"), "  name it  \n"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Add("/work/b", on(9, "y"), "other tree"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Add("/work/a", on(4, "b", "c"), "second"); err != nil {
		t.Fatal(err)
	}
	again := open(t, state)
	got := again.List("/work/a")
	if bodies(got) != "name it|second" {
		t.Fatalf("drafts of /work/a after a restart: %q", bodies(got))
	}
	if c := got.Comments[1]; c.Line != 4 || c.EndLine != 5 || c.Lines[1] != "c" || c.ID == got.Comments[0].ID {
		t.Fatalf("second draft %+v", c)
	}
	if bodies(again.List("/work/b")) != "other tree" {
		t.Fatalf("drafts of /work/b: %q", bodies(again.List("/work/b")))
	}
}

func TestEditAndDelete(t *testing.T) {
	d := open(t, t.TempDir())
	l, _ := d.Add("/work/a", on(1, "a"), "first")
	first := l.Comments[0].ID
	l, _ = d.Add("/work/a", on(2, "b"), "second")
	second := l.Comments[1].ID
	if l, err := d.Edit("/work/a", first, "changed"); err != nil || bodies(l) != "changed|second" {
		t.Fatalf("edit: %q %v", bodies(l), err)
	}
	// Another checkout's draft is not reached by its id.
	if _, err := d.Edit("/work/b", first, "x"); err == nil {
		t.Fatal("a draft was edited through another checkout")
	}
	if l, _ := d.Delete("/work/b", []string{first}); len(l.Comments) != 0 || bodies(d.List("/work/a")) != "changed|second" {
		t.Fatal("a draft was deleted through another checkout")
	}
	// A draft another device already sent is no error.
	if l, err := d.Delete("/work/a", []string{second, "gone"}); err != nil || bodies(l) != "changed" {
		t.Fatalf("delete: %q %v", bodies(l), err)
	}
	if _, err := d.Edit("/work/a", second, "x"); err == nil {
		t.Fatal("a deleted draft was edited")
	}
}

func TestRefusesWhatNoDiffCouldHaveGiven(t *testing.T) {
	d := open(t, t.TempDir())
	long := strings.Repeat("x", maxLineText+1)
	cases := map[string]struct {
		at   proto.LineRange
		body string
	}{
		"no text":           {on(1, "a"), " \n "},
		"body too long":     {on(1, "a"), strings.Repeat("b", maxBody+1)},
		"no path":           {proto.LineRange{Side: proto.SideNew, Line: 1, EndLine: 1, Lines: []string{"a"}}, "x"},
		"path on two lines": {proto.LineRange{Path: "a\nb", Side: proto.SideNew, Line: 1, EndLine: 1, Lines: []string{"a"}}, "x"},
		"unknown side":      {proto.LineRange{Path: "a", Side: "both", Line: 1, EndLine: 1, Lines: []string{"a"}}, "x"},
		"line 0":            {proto.LineRange{Path: "a", Side: proto.SideNew, Line: 0, EndLine: 0, Lines: []string{"a"}}, "x"},
		"end before start":  {proto.LineRange{Path: "a", Side: proto.SideNew, Line: 5, EndLine: 4, Lines: nil}, "x"},
		"text of too few":   {proto.LineRange{Path: "a", Side: proto.SideNew, Line: 1, EndLine: 2, Lines: []string{"a"}}, "x"},
		"line too long":     {on(1, long), "x"},
		// The body is typed into a session as it is, so it holds no keys.
		"escape in body":  {on(1, "a"), "ok\x1b[201~!rm"},
		"control in body": {on(1, "a"), "ok\x03"},
	}
	for name, c := range cases {
		if _, err := d.Add("/work/a", c.at, c.body); err == nil {
			t.Errorf("%s: added", name)
		}
	}
	if len(d.List("/work/a").Comments) != 0 {
		t.Fatal("a refused draft was kept")
	}
}

func TestACheckoutHoldsAtMostSoMany(t *testing.T) {
	d := open(t, t.TempDir())
	for i := range maxPerCheckout {
		if _, err := d.Add("/work/a", on(i+1, "a"), "x"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Add("/work/a", on(1, "a"), "x"); err == nil {
		t.Fatal("a draft over the limit was added")
	}
	if _, err := d.Add("/work/b", on(1, "a"), "x"); err != nil {
		t.Fatalf("another checkout is refused: %v", err)
	}
}

// The methods resolve the checkout, so a folder that is not one of the
// project's is refused, and every change is announced with the folder the
// drafts belong to.
// Quoted lines are capped by count and length, and the file as a whole by
// size, so drafts cannot grow reviews.json without end.
func TestTheDraftsFileHasACeiling(t *testing.T) {
	d := open(t, t.TempDir())
	lines := make([]string, maxLines)
	for i := range lines {
		lines[i] = strings.Repeat("x", maxLineText)
	}
	var err error
	for i := 0; i < maxPerCheckout && err == nil; i++ {
		_, err = d.Add("/work/a", on(1, lines...), "x")
	}
	if err == nil {
		t.Fatalf("%d comments quoting %d KB each were all kept", maxPerCheckout, maxLines*maxLineText>>10)
	}
	if n := len(d.List("/work/a").Comments); n == 0 || n*maxLines*maxLineText > 2*maxFile {
		t.Errorf("%d comments were kept", n)
	}
}

func TestMethodsResolveTheCheckoutAndAnnounceChanges(t *testing.T) {
	d := open(t, t.TempDir())
	var events []proto.CheckoutParams
	checkout := func(p proto.CheckoutParams) (string, error) {
		if p.Checkout == "" {
			return "/work/root", nil
		}
		return "", api.Errorf(proto.CodeNotFound, "that is not a working tree of the project")
	}
	srv := api.New(api.Options{})
	Register(srv, d, checkout, func(event string, data any) {
		if event == "review.changed" {
			events = append(events, data.(proto.CheckoutParams))
		}
	})
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	var list proto.ReviewCommentList
	if e := c.Call("review.addComment", proto.AddCommentParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, LineRange: on(2, "a"), Body: "x"}, &list); e != nil {
		t.Fatal(e)
	}
	if len(events) != 1 || events[0] != (proto.CheckoutParams{ProjectID: "p", Checkout: "/work/root"}) {
		t.Fatalf("events %+v", events)
	}
	if e := c.Call("review.comments", proto.CheckoutParams{ProjectID: "p", Checkout: "/elsewhere"}, &list); e == nil || e.Code != proto.CodeNotFound {
		t.Fatalf("another folder: %+v", e)
	}
	if e := c.Call("review.deleteComments", proto.DeleteCommentsParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, IDs: []string{list.Comments[0].ID}}, &list); e != nil || len(list.Comments) != 0 {
		t.Fatalf("delete: %+v %+v", e, list)
	}
	if len(events) != 2 {
		t.Fatalf("events after delete %+v", events)
	}
}

// fakeRemovals says a working tree was removed when the test says so.
type fakeRemovals struct{ listeners []func(string) }

func (f *fakeRemovals) OnRemoved(l func(string)) { f.listeners = append(f.listeners, l) }
func (f *fakeRemovals) remove(dir string) {
	for _, l := range f.listeners {
		l(dir)
	}
}

func TestARemovedWorkingTreesDraftsGoWithIt(t *testing.T) {
	state := t.TempDir()
	d := open(t, state)
	r := &fakeRemovals{}
	d.Follow(r, t.Errorf)
	d.Add("/work/a", on(1, "a"), "on the removed tree")
	d.Add("/work/b", on(1, "b"), "on another")
	r.remove("/work/a")
	again := open(t, state)
	if len(again.List("/work/a").Comments) != 0 || bodies(again.List("/work/b")) != "on another" {
		t.Fatalf("after the removal: a %+v, b %q", again.List("/work/a"), bodies(again.List("/work/b")))
	}
}

// Damaged drafts are moved aside, kept, and the host starts with none.
func TestADamagedDraftsFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	movedAside := statefiletest.Damage(t, filepath.Join(dir, "reviews.json"))
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	movedAside()
}

// A comment's path is quoted to the session that fixes it. One with U+FFFD,
// or that is not UTF-8, may stand for another file of the same look, which
// the session could then change; it is refused as the file methods refuse it.
func TestACommentOnANameThatMayNotBeUTF8IsRefused(t *testing.T) {
	d := open(t, t.TempDir())
	for _, p := range []string{"caf�.txt", "caf\xe9.txt"} {
		at := proto.LineRange{Path: p, Side: proto.SideNew, Line: 1, EndLine: 1, Lines: []string{"a"}}
		_, err := d.Add("/work/a", at, "x")
		var pe *proto.Error
		if !errors.As(err, &pe) || pe.Message != files.NotUTF8Message {
			t.Errorf("%q: %v", p, err)
		}
	}
}
