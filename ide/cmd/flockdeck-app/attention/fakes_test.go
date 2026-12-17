package attention

import (
	"sync"
	"time"
)

// fakes records what a Desk shows and does.
type fakes struct {
	mu           sync.Mutex
	menus        []Menu
	badge        int
	notices      []Notice
	focused      bool
	opened       int
	sessions     []string
	paired       int
	signIn       []bool
	restarts     int
	hostRestarts int
	updates      int
	quit         int
	// withdrawn counts notifications taken back.
	withdrawn int
}

func (f *fakes) Show(m Menu)              { f.mu.Lock(); f.menus = append(f.menus, m); f.mu.Unlock() }
func (f *fakes) SetCount(n int)           { f.badge = n }
func (f *fakes) Notify(n Notice)          { f.notices = append(f.notices, n) }
func (f *fakes) Withdraw()                { f.withdrawn++ }
func (f *fakes) Focused() bool            { return f.focused }
func (f *fakes) Open()                    { f.opened++ }
func (f *fakes) OpenSession(id string)    { f.sessions = append(f.sessions, id) }
func (f *fakes) Pair()                    { f.paired++ }
func (f *fakes) SetStartAtSignIn(on bool) { f.signIn = append(f.signIn, on) }
func (f *fakes) RestartToUpdate()         { f.restarts++ }
func (f *fakes) RestartHost()             { f.hostRestarts++ }
func (f *fakes) OpenUpdates()             { f.updates++ }
func (f *fakes) Quit()                    { f.quit++ }

func (f *fakes) menu() Menu { return f.menus[len(f.menus)-1] }

// newDesk is connected to the host. Its clock moves a minute each time it is
// read, so that changes a test makes one after another are as far apart as
// they would be in use; a test of what happens close together sets its own.
func newDesk() (*Desk, *fakes) {
	f := &fakes{}
	d := New(f, f, f, f, f)
	d.Connected()
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	d.now = func() time.Time { at = at.Add(time.Minute); return at }
	return d, f
}
