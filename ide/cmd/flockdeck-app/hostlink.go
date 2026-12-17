package main

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/relaunch"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// hostLink keeps the app connected to the host for the tray, the badge and
// the notifications, with the window open or closed.
type hostLink struct {
	dir     string
	desk    *attention.Desk
	updater *relaunch.Updater

	mu sync.Mutex
	c  *desk.Client
	// changed has a mark when c is set or cleared.
	changed chan struct{}
}

// retry is how long the link waits before it looks for the host again.
const retry = 2 * time.Second

// autostartEvery is how often the link reads the sign-in setting again,
// which the window's Settings can change and no event announces.
const autostartEvery = 30 * time.Second

// run connects whenever the host answers, follows its sessions until the
// connection ends, and starts again, until ctx is done.
func (h *hostLink) run(ctx context.Context) {
	for ctx.Err() == nil {
		if page, ok := desk.URL(h.dir); ok {
			h.follow(ctx, page)
		}
		select {
		case <-ctx.Done():
		case <-time.After(retry):
		}
	}
}

func (h *hostLink) follow(ctx context.Context, page string) {
	c, err := desk.Dial(ctx, page, "flockdeck-app "+version)
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	defer c.Close()
	// ide/build/appsmoke waits for this line in CI.
	log.Print("tray: connected to the host")
	h.set(c)
	defer h.set(nil)
	h.desk.Connected()
	h.updater.HostVersion(c.HostVersion())
	defer h.desk.Disconnected()
	guard.Go("following start at sign-in", func() { h.followAutostart(ctx, c) })
	// What the host says of updates from now on, then what it has found.
	c.OnUpdate(h.desk.SetUpdate)
	guard.Go("reading the updates", func() {
		var u proto.UpdateStatus
		if err := c.Call(ctx, "host.updateStatus", proto.Empty{}, &u); err == nil {
			h.desk.SetUpdate(u)
		}
	})
	changed := make(chan struct{}, 1)
	changed <- struct{}{}
	c.OnDevicesChanged(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	guard.Go("following the paired devices", func() { h.followDevices(ctx, c, changed) })
	if err := c.Sessions(ctx, h.desk.Sessions); err != nil && ctx.Err() == nil {
		log.Printf("tray: %v", err)
	}
}

func (h *hostLink) set(c *desk.Client) {
	h.mu.Lock()
	h.c = c
	h.mu.Unlock()
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

func (h *hostLink) linked() bool             { return h.client() != nil }
func (h *hostLink) changes() <-chan struct{} { return h.changed }

func (h *hostLink) client() *desk.Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.c
}

func (h *hostLink) followAutostart(ctx context.Context, c *desk.Client) {
	tick := time.NewTicker(autostartEvery)
	defer tick.Stop()
	for {
		var a proto.Autostart
		if err := c.Call(ctx, "host.autostart", proto.Empty{}, &a); err == nil {
			h.desk.SetStartAtSignIn(a.On)
		}
		select {
		case <-ctx.Done():
			return
		case <-c.Done():
			return
		case <-tick.C:
		}
	}
}

// followDevices reads the device notices each time changed has a mark, the
// first at once, until the connection ends. A host without remote access has
// no list, and shows nothing.
func (h *hostLink) followDevices(ctx context.Context, c *desk.Client, changed <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.Done():
			return
		case <-changed:
		}
		var l proto.DeviceList
		if err := c.Call(ctx, "devices.list", proto.Empty{}, &l); err == nil {
			h.desk.DeviceNotices(l.Notices)
		}
	}
}

// setAutostart turns starting at sign-in on or off, as the tray's check item
// asks.
func (h *hostLink) setAutostart(on bool) {
	c := h.client()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var a proto.Autostart
	if err := c.Call(ctx, "host.setAutostart", proto.AutostartParams{On: on}, &a); err != nil {
		log.Printf("tray: %v", err)
		return
	}
	h.desk.SetStartAtSignIn(a.On)
}

// connected reports whether the link has the host now.
func (h *hostLink) connected() bool { return h.client() != nil }
