package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestServeServesOnLoopbackUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, w := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, nil, w, io.Discard) }()

	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	url := strings.TrimSpace(strings.TrimPrefix(line, "Flockdeck is at "))
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("printed %q", line)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Errorf("status %d", res.StatusCode)
	}
	client.CloseIdleConnections()
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop")
	}
}

func TestServeRefusesOtherAddresses(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", ":0", "[::]:0", "192.0.2.1:0", "localhost:0", "example.com:80"} {
		if ln, err := listenLoopback(addr); err == nil {
			ln.Close()
			t.Errorf("%s was accepted", addr)
		}
	}
}

func TestHookIsSilentAndSucceeds(t *testing.T) {
	var out, errOut strings.Builder
	if code := run(context.Background(), []string{"hook"}, strings.NewReader(`{"a":1}`), &out, &errOut); code != 0 || out.Len()+errOut.Len() != 0 {
		t.Errorf("exit %d, %q %q", code, out.String(), errOut.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"-x"}, {"-C", "d", "extra"}} {
		if code := run(context.Background(), args, nil, io.Discard, io.Discard); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestSIGHUPStopsTheHost(t *testing.T) {
	if !slices.Contains(stopSignals, os.Signal(syscall.SIGHUP)) {
		t.Error("SIGHUP is not handled")
	}
}

func TestSecondServeDoesNotPrintTheToken(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, w := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, nil, w, io.Discard) }()
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	_, token, ok := strings.Cut(strings.TrimSpace(line), "#token=")
	if !ok {
		t.Fatalf("printed %q", line)
	}
	var errOut strings.Builder
	if code := run(context.Background(), []string{"serve"}, nil, io.Discard, &errOut); code != 1 {
		t.Errorf("exit %d", code)
	}
	if strings.Contains(errOut.String(), token) {
		t.Error("the token was printed")
	}
	cancel()
	<-done
}
