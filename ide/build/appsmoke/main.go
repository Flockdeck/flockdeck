// Command appsmoke runs the built host and desktop app together, as CI does
// on each system, against a state directory of their own. It checks that the
// app connects to the host and starts its tray, that flockdeck doctor --json
// answers with a report, and that quitting the host quits the app. It
// prints the host's and the app's logs when a check fails.
//
//	go run ./ide/build/appsmoke -host ./flockdeck -app ./flockdeck-app
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"
)

func main() {
	host := flag.String("host", "", "`path` of the built host")
	app := flag.String("app", "", "`path` of the built desktop app")
	limit := flag.Duration("timeout", 90*time.Second, "how long the whole run may take")
	flag.Parse()
	if *host == "" || *app == "" {
		flag.Usage()
		os.Exit(2)
	}
	base, err := os.MkdirTemp("", "appsmoke-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "appsmoke:", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *limit)
	defer cancel()
	r := newRun(execLauncher{}, runtime.GOOS, *host, *app, base)
	if err := r.smoke(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "appsmoke:", err)
		r.dump(os.Stderr)
		os.Exit(1)
	}
	fmt.Println("appsmoke: the desktop app connected, started its tray and quit with the host; flockdeck doctor --json answered")
}
