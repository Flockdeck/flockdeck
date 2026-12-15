package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/autostart"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/internal/redact/redacttest"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) {
	// No test changes what starts at sign-in on the computer it runs on: the
	// entry goes in the test's own config folder, as on Linux.
	loginItems = func() (autostart.LoginItems, error) {
		dir, err := os.UserConfigDir()
		return autostart.DesktopEntry(dir), err
	}
	code := testiso.Main(m)
	gittest.RemoveTemplates()
	removeSeeds()
	os.Exit(code)
}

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
	case <-time.After(30 * time.Second):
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

// What serve says on stderr is redacted, as a Linux service keeps it in
// the journal: an address refused is named back without the secret in it.
func TestServeSaysNoSecretOnStderr(t *testing.T) {
	var stderr strings.Builder
	if code := run(context.Background(), []string{"serve", "--addr", "password=hunter2hunter2:0"}, nil, io.Discard, &stderr); code == 0 {
		t.Fatal("serve took the address")
	}
	if !strings.Contains(stderr.String(), "loopback") {
		t.Fatalf("stderr: %q", stderr.String())
	}
	redacttest.Leaked(t, stderr.String())
}

// Only a port that is in use gets the advice to pick another; an address
// refused before listening, or port 0, does not.
func TestATakenPortIsToldApart(t *testing.T) {
	first, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	addr := first.Addr().String()
	ln, err := listenLoopback(addr)
	if err == nil {
		ln.Close()
		t.Skip("this system let a second listener share the port")
	}
	if !taken(err, addr) {
		t.Errorf("taken(%v, %s) = false", err, addr)
	}
	if _, err := listenLoopback("0.0.0.0:8080"); taken(err, "0.0.0.0:8080") {
		t.Errorf("a refused address was read as a taken port: %v", err)
	}
	if taken(err, "127.0.0.1:0") {
		t.Error("port 0 was read as a taken port")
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
	if code := run(context.Background(), []string{"serve"}, nil, io.Discard, &errOut); code != exitHostRunning {
		t.Errorf("exit %d", code)
	}
	if strings.Contains(errOut.String(), token) {
		t.Error("the token was printed")
	}
	cancel()
	<-done
}

// systemd stops at serve's "already running" exit, rather than starting the
// unit again until its start limit marks it failed, when a host started some
// other way holds the lock.
func TestTheSystemdUnitStopsWhenAHostAlreadyRuns(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "build", "linux", "flockdeck.service"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\nRestartPreventExitStatus=" + strconv.Itoa(exitHostRunning) + "\n", "\nSuccessExitStatus=" + strconv.Itoa(exitHostRunning) + "\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the unit lacks %q", strings.TrimSpace(want))
		}
	}
}
