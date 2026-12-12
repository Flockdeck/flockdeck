package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/update"
)

const updateUsage = `usage: flockdeck update [--check] [--version <tag>]

Installs the latest release of Flockdeck in place of this one. While
Flockdeck is running, update it in Settings instead: it waits for your
sessions.
`

// updateCommand is "flockdeck update", which the install scripts end with.
func updateCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flags("update", updateUsage, stderr)
	check := fs.Bool("check", false, "say whether there is a later release, and install nothing")
	tag := fs.String("version", "", "install the release with this `tag`, such as v1.0.14, instead of the latest")
	if help(args, stdout, fs, updateUsage) {
		return exitOK
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		return usageError(stderr, "update", fmt.Sprintf("update takes no argument %q; to pick a release, use --version <tag>", fs.Arg(0)))
	}
	fail := func(err error) int {
		sayError(stderr, err)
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
			return fail(errors.New("Flockdeck is running, so it cannot be replaced from here. Update it in Settings, or quit it and run this again"))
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
