package main

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"slices"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/proctree"
)

// newRemote makes the tunnel's side of the running host. It is nil until the
// tunnel is wired in, and the commands that need it then say so.
var newRemote func(dir string, store *trust.Store, srv *api.Server, logger *log.Logger) trust.Remote

// serveRemote adds the device list to the running host: the devices methods and
// the endpoint of the remote commands. The store is closed by the caller.
func serveRemote(dir string, store *trust.Store, srv *api.Server, mux *http.ServeMux, terms *term.Manager, logger *log.Logger) {
	store.OnChange(func() { srv.Broadcast("device.changed", proto.Device{SafetyCode: []string{}}) })
	identity := func() (*secure.Identity, error) { return secure.LoadHostIdentity(dir) }
	trust.Register(srv, store, func() secure.PublicKeys {
		id, err := identity()
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				logger.Print(err)
			}
			return secure.PublicKeys{}
		}
		return id.Public()
	})
	control := &trust.Control{
		Store: store, Identity: identity,
		InTerminal: func(pid int) bool { return descends(pid, terms.PIDs(), proctree.Parents()) },
	}
	if newRemote != nil {
		control.Remote = newRemote(dir, store, srv, logger)
	}
	mux.Handle(trust.ControlPath, control.Handler(srv.Token()))
	for _, n := range store.Notices() {
		if !n.Seen {
			logger.Printf("notice: %s (flockdeck remote notices --seen to acknowledge)", noticeText(n, nil))
		}
	}
}

// descends reports whether pid is one of roots or a descendant of one.
func descends(pid int, roots []int, parents map[int]int) bool {
	for hops := 0; pid > 1 && hops < 64; hops++ {
		if slices.Contains(roots, pid) {
			return true
		}
		pid = parents[pid]
	}
	return false
}
