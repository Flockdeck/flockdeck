// Command flockdeck-app is the desktop app: a window onto the local host, and
// the tray icon, badge and notifications that say what needs you with the
// window closed. It starts the host when none is running, and the host
// outlives it. It is its own module, so that the host builds without a
// webview toolkit.
package main

import (
	"context"
	_ "embed"
	"io"
	"log"
	"os"
	"runtime"
	"slices"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/relaunch"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/redact"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/internal/selfupdate"

	"github.com/jmwri/flockdeck/internal/guard"
)

// icon is the Flockdeck mark at 256 px. A build without ide/build/winres has no
// icon resource, so the window and taskbar take this one.
//
//go:embed icon.png
var icon []byte

// version is set by the linker.
var version = "dev"

// background is the argument that starts the host and the tray and shows no
// window, which is how Flockdeck starts at sign-in on Windows.
const background = "--background"

// uniqueID names the app to the system, so that starting it again shows the
// window of the one running.
const uniqueID = "ai.flockdeck.app"

// appShell is what the app is made of, wired together: it does what the tray,
// notifications and macOS menu ask (attention.Actions), and answers the page.
type appShell struct {
	app     *application.App
	win     *appWindow
	link    *hostLink
	desk    *attention.Desk
	updater *relaunch.Updater
	// keeper keeps the host, nil with no state directory.
	keeper   *hostKeeper
	notifier systemNotifier
	prefs    keptFile[attention.Prefs]
	// quitting is set once the app is on its way out.
	quitting atomic.Bool
	// unsaved asks before the tray, the menu or closing the window ends the
	// page's unsaved edits.
	unsaved unsavedGuard
}

// quit quits the app.
func (s *appShell) quit() {
	s.quitting.Store(true)
	s.app.Quit()
}

func main() {
	logTo(os.Stderr)
	start := readArgs(os.Args[1:])
	hidden := start.background
	// The path it started from is where an update puts the new version: the
	// running program may since have been renamed aside.
	self, _ := os.Executable()
	if start.after != 0 {
		waitExit(start.after, replaceWait)
	}
	// What an update moved aside, the program this one replaced among it,
	// can go once nothing runs it.
	selfupdate.Sweep(self)
	// The host's program is replaced by the host's own update; a crash in
	// the middle of it leaves it to this one to finish.
	if err := selfupdate.Finish(desk.HostProgram(self)); err != nil {
		log.Printf("finishing the host's update: %v", err)
	}
	dir, err := state.Dir()
	url := ""
	if err == nil {
		url, err = openHost(dir, 20*time.Second)
	}
	if givesUp(err, hidden, dir != "") {
		log.Fatal(err)
	}
	win := &appWindow{kept: newKeptFile[geometry](dir, "app-window.json", geometry{})}
	if err == nil {
		win.url = desk.AppURL(url)
	} else {
		// keepHost starts it again, once the app runs, where there is a state directory.
		win.html = noHostPage(err, dir != "")
	}

	notes := notifications.New()
	notesService := &optionalService{name: "notifications", inner: notes}
	badge := &dockBadge{d: dock.New()}
	badge.service = &optionalService{name: "badge", inner: badge.d}
	s := &appShell{win: win, link: &hostLink{dir: dir, changed: make(chan struct{}, 1)}, notifier: systemNotifier{notes, notesService}, prefs: newPrefsFile(dir)}
	s.unsaved.ask = s.confirm
	win.losing, win.leave = s.closeLoses, s.mayClose
	s.app = application.New(application.Options{
		Name:        "Flockdeck",
		Description: "Flockdeck " + version,
		Icon:        icon,
		Services:    []application.Service{application.NewService(notesService), application.NewService(badge.service)},
		// Closing the window leaves the app in the tray.
		Mac:   application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		Linux: application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: uniqueID,
			OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
				// Sign-in starting it again while it runs shows nothing.
				if !slices.Contains(d.Args, background) {
					guard.Go("opening the window", win.Open)
				}
			},
		},
		RawMessageHandler: s.onMessage,
	})
	win.app = s.app
	told := newStillRunning(dir, runtime.GOOS, s.notifier, notesService.running)
	// A host quit from the window's menu or Settings takes the app with it.
	win.closed = func() { told.closed(s.quitting.Load() || (dir != "" && desk.Quit(dir))) }
	win.opened = badge.again

	tray := newTrayIcon(s.app, win.Open)
	s.desk = attention.New(tray, badge, s.notifier, win, s)
	s.link.desk = s.desk
	s.updater = relaunch.New(version, start.updated, win, s.desk, selfRestart{self: self, quit: s.quit})
	s.link.updater = s.updater
	s.desk.SetPrefs(s.prefs.load())
	if dir != "" {
		restartHost := func(question string) bool { return s.confirm("Restart Flockdeck?", question, "Restart") }
		s.keeper = newHostKeeper(dir, win, s.notifier.Notify, s.desk.SetHung, restartHost, s.quit)
	}
	notes.OnNotificationResponse(func(r notifications.NotificationResult) {
		// It may come on the GUI thread, which opening the window waits on.
		if n, ok := clicked(r); ok {
			guard.Go("opening what a notification names", func() { s.desk.Clicked(n) })
		}
	})
	if runtime.GOOS == "darwin" {
		s.app.Menu.Set(macMenu(nil, s))
		// The dock icon, clicked with the window closed, opens it.
		s.app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
			if !win.IsOpen() {
				guard.Go("opening the window", win.Open)
			}
		})
	}
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		// ide/build/appsmoke waits for this line in CI.
		log.Print("flockdeck-app: started in the tray")
		badge.start()
		// A window made before the app ran was placed before the screens
		// were known.
		guard.Go("placing the window", win.fit)
		if runtime.GOOS == "darwin" && notesService.running() {
			go func() {
				defer guard.Recover("asking to show notifications")
				if _, err := notes.RequestNotificationAuthorization(); err != nil {
					log.Printf("notifications: %v", err)
				}
			}()
		}
		if dir != "" {
			guard.Go("following Flockdeck", func() { s.link.run(context.Background()) })
			guard.Go("keeping Flockdeck running", s.keepHost)
			guard.Go("following updates", s.followUpdate)
		}
	})
	if !hidden {
		win.start()
	}
	if err := s.app.Run(); err != nil {
		log.Fatal(err)
	}
}

// givesUp reports whether the app ends at once for err, the host not
// opening as it starts. A window says why and stays. Started with no window,
// at sign-in, when the machine is often slow to start the host, the app
// stays in the tray where it keeps the host (keeping, with a state
// directory): it starts the host again, says so if that fails, and the
// window shows Flockdeck once it runs. With nothing to keep, nothing is
// left to show.
func givesUp(err error, hidden, keeping bool) bool { return err != nil && hidden && !keeping }

// logTo sends the app's log to w, redacted: a desktop session may keep an
// app's stderr in a file (~/.xsession-errors), and the host's address and
// token go through the app.
func logTo(w io.Writer) { log.SetOutput(redact.Writer(w)) }

// keepHost keeps the host running and the window on its page (hostKeeper).
func (s *appShell) keepHost() { s.keeper.run(s.link, time.Now, time.After) }

// confirm asks question in a dialog with Restart and Cancel, and reports
// whether Restart was chosen. Closing the dialog cancels.
func (s *appShell) confirm(title, question, yes string) bool {
	answer := make(chan bool, 2)
	d := s.app.Dialog.Question().SetTitle(title).SetMessage(question)
	d.AddButton(yes).OnClick(func() { answer <- true })
	no := d.AddButton("Cancel").OnClick(func() { answer <- false })
	d.SetDefaultButton(no).SetCancelButton(no)
	d.Show()
	select {
	case ok := <-answer:
		return ok
	case <-time.After(10 * time.Minute):
		return false
	}
}

// followUpdate restarts the app into an update's version at a quiet moment,
// looking every few seconds while one is due and not at all while none is.
func (s *appShell) followUpdate() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		<-s.updater.Pending()
		s.updater.Tick(<-t.C)
	}
}

// onMessage answers the page's messages that are not Wails' own. Only the
// host's page the window shows may send them.
func (s *appShell) onMessage(w application.Window, message string, from *application.OriginInfo) {
	if from == nil || !fromPage(from.Origin, s.win.page()) {
		return
	}
	m, ok := readMessage(message)
	if !ok {
		return
	}
	switch m.kind {
	case chooseFolder:
		chooseFolderFor(s.app, w)
	case readyMessage:
		s.win.Ready(w)
	case notifyMessage:
		s.desk.SetPrefs(m.prefs)
		if err := s.prefs.save(m.prefs); err != nil {
			log.Printf("notification settings: %v", err)
		}
	case notifyTestMessage:
		s.notifier.Notify(attention.Sample)
	case menuMessage:
		if runtime.GOOS == "darwin" {
			// AppKit builds the menu on its own thread only.
			application.InvokeSync(func() { s.app.Menu.Set(macMenu(m.menu, s)) })
		}
	case openMessage:
		if err := s.app.Browser.OpenURL(m.url); err != nil {
			log.Printf("open a link: %v", err)
		}
	case unsavedMessage:
		s.unsaved.set(m.on)
		s.updater.Unsaved(m.on)
	}
}

// Open, OpenSession, Pair, OpenUpdates, SetStartAtSignIn, RestartToUpdate,
// RestartHost and Quit are attention.Actions.

func (s *appShell) Open()                 { s.win.Open() }
func (s *appShell) OpenSession(id string) { s.win.Do(command{Kind: "session", ID: id}) }
func (s *appShell) Pair()                 { s.win.Do(command{Kind: "pair"}) }
func (s *appShell) OpenUpdates()          { s.win.Do(command{Kind: "updates"}) }
func (s *appShell) SetStartAtSignIn(on bool) {
	s.link.setAutostart(on)
}

// RestartToUpdate restarts the app into the update at once, as the tray asks,
// once the person has said to if the page has unsaved edits.
func (s *appShell) RestartToUpdate() {
	if s.unsaved.mayLeave("Restart Flockdeck to update?", "Restart") {
		s.updater.RestartNow()
	}
}

// RestartHost asks, then ends the host that stopped answering and starts it
// again. The tray calls it on the GUI thread, which the dialog needs free.
func (s *appShell) RestartHost() {
	if s.keeper != nil {
		guard.Go("restarting Flockdeck", s.keeper.restart)
	}
}

// closeLoses reports whether closing the window now would lose the page's
// unsaved edits: quitting asked already, where there were any.
func (s *appShell) closeLoses() bool { return !s.quitting.Load() && s.unsaved.pending() }

// mayClose asks whether to close the window and lose the page's unsaved edits.
func (s *appShell) mayClose() bool { return s.unsaved.mayLeave("Close the window?", "Close") }

// Quit asks the page's Quit question, which says what quitting stops, the
// page's unsaved edits among it, when the host is there to quit; without one,
// only the app is left to quit, once the person has said to if the page has
// unsaved edits.
func (s *appShell) Quit() {
	if s.link.connected() {
		s.win.Do(command{Kind: "quit"})
		return
	}
	if s.unsaved.mayLeave("Quit Flockdeck?", "Quit") {
		s.quit()
	}
}

// openHost is the running host's page, starting the host first when there is
// none and waiting for it for at most wait.
func openHost(dir string, wait time.Duration) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	return desk.Open(ctx, dir, func() error { return desk.Serve(desk.HostProgram(self)) })
}
