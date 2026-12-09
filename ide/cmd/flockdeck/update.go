package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/update"
)

// updateCommand is "flockdeck update", which the install scripts end with.
func updateCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "only say whether a later release exists")
	tag := fs.String("version", "", "install this release instead of the latest")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "flockdeck: update takes no argument %q\n", fs.Arg(0))
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}
	if !update.New(update.Options{Current: version}).Released() {
		return fail(update.ErrNotReleased)
	}
	dir, err := state.Dir()
	if err != nil {
		return fail(err)
	}
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	o := update.Options{Dir: filepath.Join(dir, "update"), Current: version, Exe: self}
	if !*check {
		// Held while the program is replaced. A running host has its own
		// updater, which waits for its sessions; this one would not.
		release, err := state.LockHost(dir)
		if errors.Is(err, state.ErrHostRunning) {
			return fail(errors.New("Flockdeck is running. Update it in Settings, or quit it and run this again"))
		}
		if err != nil {
			return fail(err)
		}
		defer release()
	} else {
		// Looking must not discard what a running host has staged.
		o.Dir = filepath.Join(dir, "update-check")
	}
	if err := update.Command(ctx, o, *check, *tag, stdout); err != nil {
		return fail(err)
	}
	return 0
}
