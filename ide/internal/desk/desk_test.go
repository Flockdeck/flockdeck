package desk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestOpenFindsARunningHostAndStartsOneOnlyWhenNoneAnswers(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(state.ProofHandler("tok"))
	defer srv.Close()
	starts := 0
	start := func() error {
		starts++
		return state.WriteHost(dir, state.HostInfo{Addr: strings.TrimPrefix(srv.URL, "http://"), Token: "tok"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for range 2 {
		url, err := Open(ctx, dir, start)
		if err != nil || url != srv.URL+"/#token=tok" {
			t.Fatal(url, err)
		}
	}
	if starts != 1 {
		t.Errorf("started %d times", starts)
	}
}

func TestTheTokenGoesOnlyToThisComputer(t *testing.T) {
	dir := t.TempDir()
	if err := state.WriteHost(dir, state.HostInfo{Addr: "example.com:80", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	if url, ok := URL(dir); ok {
		t.Fatal(url)
	}
}

func TestAHostThatNeverStartsIsSaid(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := Open(ctx, t.TempDir(), func() error { return nil }); err == nil {
		t.Fatal("opened")
	}
}

// A host that died leaves host.json behind, and another program can later
// listen on its port. Its page was opened with the token in the address,
// where that page's script could read it. Only a host that proves it holds
// the token, without being sent it, is opened now.
func TestAnotherProgramOnTheHostsPortIsNotOpened(t *testing.T) {
	dir := t.TempDir()
	var asked []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String()+" "+strings.Join(r.Header.Values("Authorization"), ","))
		w.Header().Set(state.ProofHeader, "0123")
	}))
	defer other.Close()
	if err := state.WriteHost(dir, state.HostInfo{Addr: strings.TrimPrefix(other.URL, "http://"), Token: "secret-token"}); err != nil {
		t.Fatal(err)
	}
	if url, found := Probe(dir); found != Unproven || url != "" {
		t.Fatalf("%q, %v", url, found)
	}
	for _, a := range asked {
		if strings.Contains(a, "secret-token") {
			t.Errorf("the token was sent: %s", a)
		}
	}
	// A host started over it takes host.json over, and that one is opened.
	real := httptest.NewServer(state.ProofHandler("new-token"))
	defer real.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url, err := Open(ctx, dir, func() error {
		return state.WriteHost(dir, state.HostInfo{Addr: strings.TrimPrefix(real.URL, "http://"), Token: "new-token"})
	})
	if err != nil || url != real.URL+"/#token=new-token" {
		t.Fatal(url, err)
	}
	// An older host, which holds the lock and cannot prove itself: the new
	// host stops, and Open says to restart it rather than opening the page.
	if err := state.WriteHost(dir, state.HostInfo{Addr: strings.TrimPrefix(other.URL, "http://"), Token: "secret-token"}); err != nil {
		t.Fatal(err)
	}
	short, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	if _, err := Open(short, dir, func() error { return nil }); !errors.Is(err, ErrUnproven) {
		t.Fatalf("got %v", err)
	}
}

// The desktop window marks the page it opens, before the token's fragment.
func TestAppURLMarksThePageForTheWindow(t *testing.T) {
	if got := AppURL("http://127.0.0.1:5/#token=t"); got != "http://127.0.0.1:5/?window=app#token=t" {
		t.Error(got)
	}
}

// A 1.0.x host has no proof path: it answers 404 there and its page carries
// webui's policy. It is opened as before, so that installing over a running
// host does not stop the window. Another program that answers 404 is not,
// even with a policy close to that one.
func TestA1_0HostIsOpenedAndAStrangerIsNot(t *testing.T) {
	legacy := func(policy string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", policy)
			if r.URL.Path != "/" {
				http.NotFound(w, r)
			}
		}))
	}
	for _, c := range []struct {
		name string
		srv  *httptest.Server
		want Found
	}{
		{"1.0.x host", legacy(legacyCSP), ThisHost},
		{"another policy", legacy(legacyCSP + "; upgrade-insecure-requests"), Unproven},
		{"no policy", httptest.NewServer(http.NotFoundHandler()), Unproven},
		{"the policy, but a page for any path", httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", legacyCSP)
		})), Unproven},
	} {
		dir := t.TempDir()
		if err := state.WriteHost(dir, state.HostInfo{Addr: strings.TrimPrefix(c.srv.URL, "http://"), Token: "tok"}); err != nil {
			t.Fatal(err)
		}
		url, found := Probe(dir)
		c.srv.Close()
		if found != c.want || (found == ThisHost) != (url == c.srv.URL+"/#token=tok") {
			t.Errorf("%s: %q, %v", c.name, url, found)
		}
	}
}
