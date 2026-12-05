package desk

import (
	"context"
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
	srv := httptest.NewServer(http.NotFoundHandler())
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
