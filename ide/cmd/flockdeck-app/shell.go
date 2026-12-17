package main

import (
	_ "embed"
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/internal/guard"
)

// waitingIcon is the mark with its waiting slot, as the page's notifications
// and favicon show it, for the tray while a session waits.
//
//go:embed icon-waiting.png
var waitingIcon []byte

// trayIcon is the Tray: the icon in the Windows notification area, the macOS
// menu bar, or a Linux desktop's StatusNotifier tray.
type trayIcon struct {
	t *application.SystemTray

	mu      sync.Mutex
	waiting bool
}

func newTrayIcon(app *application.App, open func()) *trayIcon {
	t := app.SystemTray.New()
	t.SetIcon(icon)
	t.SetTooltip("Flockdeck")
	// A click opens the window, and the menu is on the right button. On a Mac
	// the menu bar's icon opens its menu, as every one there does.
	// The click comes on the GUI thread, which opening the window waits on.
	if runtime.GOOS != "darwin" {
		t.OnClick(func() { go open() })
	}
	return &trayIcon{t: t}
}

func (ti *trayIcon) Show(m attention.Menu) {
	ti.mu.Lock()
	defer ti.mu.Unlock()
	if waiting := m.Waiting > 0; waiting != ti.waiting {
		ti.waiting = waiting
		if waiting {
			ti.t.SetIcon(waitingIcon)
		} else {
			ti.t.SetIcon(icon)
		}
	}
	ti.t.SetTooltip(m.Tooltip)
	if runtime.GOOS == "darwin" {
		label := ""
		if m.Waiting > 0 {
			label = strconv.Itoa(m.Waiting)
		}
		ti.t.SetLabel(label)
	}
	ti.t.SetMenu(trayMenu(m.Items))
}

// trayMenu is the Wails menu for the items. Choosing one runs off the menu's
// thread, as what it does may wait on the host or open a window.
func trayMenu(items []attention.Item) *application.Menu {
	menu := application.NewMenu()
	for _, it := range items {
		choose := it.Choose
		label := menuText(runtime.GOOS, it.Label)
		switch it.Kind {
		case attention.Separator:
			menu.AddSeparator()
		case attention.Heading:
			menu.Add(label).SetEnabled(false)
		case attention.Check:
			menu.AddCheckbox(label, it.Checked).OnClick(func(*application.Context) { guard.Go("doing what a tray item says", choose) })
		default:
			menu.Add(label).OnClick(func(*application.Context) { guard.Go("doing what a tray item says", choose) })
		}
	}
	return menu
}

// menuText is label as the system's menu shows it as written. A Windows menu
// takes "&" to underline the letter after it, and a Linux tray's takes "_",
// so a session named "R&D" or "fix_login" would lose the mark; doubled, it
// shows once.
func menuText(goos, label string) string {
	switch goos {
	case "windows":
		return strings.ReplaceAll(label, "&", "&&")
	case "linux":
		return strings.ReplaceAll(label, "_", "__")
	}
	return label
}

// dockBadge is the Badge: the count on the macOS dock icon, or the overlay on
// the Windows taskbar button. Linux desktops have no common badge, and show
// none.
type dockBadge struct {
	d       *dock.DockService
	service *optionalService

	mu sync.Mutex
	n  int
	// live is set once the app runs: the dock service waits on its main
	// thread, which does not run before.
	live bool
}

func (b *dockBadge) SetCount(n int) {
	b.mu.Lock()
	b.n = n
	live := b.live
	b.mu.Unlock()
	if live {
		b.apply(n)
	}
}

// start shows the count kept until the app ran.
func (b *dockBadge) start() {
	b.mu.Lock()
	b.live = true
	b.mu.Unlock()
	b.again()
}

// again puts the count on a window just made: on Windows the overlay belongs
// to a window, and a new one has none.
func (b *dockBadge) again() {
	b.mu.Lock()
	n, live := b.n, b.live
	b.mu.Unlock()
	if live {
		b.apply(n)
	}
}

func (b *dockBadge) apply(n int) {
	if !b.service.running() {
		return
	}
	var err error
	if n == 0 {
		err = b.d.RemoveBadge()
	} else {
		err = b.d.SetBadge(strconv.Itoa(n))
	}
	if err != nil {
		log.Printf("badge: %v", err)
	}
}

// systemNotifier is the Notifier: the system's own notifications, where
// they started.
type systemNotifier struct {
	ns      *notifications.NotificationService
	service *optionalService
}

// noticeID is every notice's: a later one replaces the one before, as the
// page's do.
const noticeID = "flockdeck-waiting"

func (s systemNotifier) Notify(n attention.Notice) {
	if !s.service.running() {
		return
	}
	err := s.ns.SendNotification(notifications.NotificationOptions{
		ID: noticeID, Title: n.Title, Body: n.Body,
		Data: map[string]any{"session": n.SessionID, "updates": n.Updates},
	})
	if err != nil {
		log.Printf("notification: %v", err)
	}
}

// Withdraw takes the notice back where the system lets an app do so; on
// Windows the service has no way to, and it stays until dismissed.
func (s systemNotifier) Withdraw() {
	if !s.service.running() {
		return
	}
	if err := s.ns.RemoveDeliveredNotification(noticeID); err != nil {
		log.Printf("notification: %v", err)
	}
}

// clicked is the notice a click on a notification was about.
func clicked(r notifications.NotificationResult) (attention.Notice, bool) {
	if r.Error != nil {
		return attention.Notice{}, false
	}
	id, _ := r.Response.UserInfo["session"].(string)
	updates, _ := r.Response.UserInfo["updates"].(bool)
	return attention.Notice{SessionID: id, Updates: updates}, true
}
