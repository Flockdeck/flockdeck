// Command fakeserver stands in for a local model server in the localserver
// package's tests: it answers GET /ping on the loopback port in its one
// argument, or prints FAKE_SERVER_EXIT and exits when that is set.
//
// It never starts a process, and it refuses to run unless the test that built
// it asked for it (FLOCKDECK_FAKE_SERVER=1) and fewer than maxStarts copies
// have started in the folder FAKE_SERVER_STARTS.
package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

const maxStarts = 50

func main() {
	if os.Getenv("FLOCKDECK_FAKE_SERVER") != "1" {
		fmt.Fprintln(os.Stderr, "fakeserver: not started by its test")
		os.Exit(3)
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "fakeserver: give the port")
		os.Exit(2)
	}
	if !countStart(os.Getenv("FAKE_SERVER_STARTS")) {
		fmt.Fprintln(os.Stderr, "fakeserver: started too many times")
		os.Exit(4)
	}
	if last := os.Getenv("FAKE_SERVER_EXIT"); last != "" {
		fmt.Fprintln(os.Stderr, "starting")
		fmt.Fprintln(os.Stderr, last)
		os.Exit(1)
	}
	http.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("pong")) })
	if err := http.ListenAndServe("127.0.0.1:"+os.Args[1], nil); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// countStart claims the next free start file in dir, and reports false once
// maxStarts are taken.
func countStart(dir string) bool {
	for i := 0; i < maxStarts; i++ {
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("start-%d", i)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return true
		}
	}
	return false
}
