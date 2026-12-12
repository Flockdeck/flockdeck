package attention

import "sync"

// fakes records what a Desk shows and does.
type fakes struct {
	mu       sync.Mutex
	menus    []Menu
	badge    int
	notices  []Notice
	focused  bool
	opened   int
	sessions []string
	paired   int
	signIn   []bool
	restarts int
	quit     int
}

func (f *fakes) Show(m Menu)              { f.mu.Lock(); f.menus = append(f.menus, m); f.mu.Unlock() }
func (f *fakes) SetCount(n int)           { f.badge = n }
func (f *fakes) Notify(n Notice)          { f.notices = append(f.notices, n) }
func (f *fakes) Focused() bool            { return f.focused }
func (f *fakes) Open()                    { f.opened++ }
func (f *fakes) OpenSession(id string)    { f.sessions = append(f.sessions, id) }
func (f *fakes) Pair()                    { f.paired++ }
func (f *fakes) SetStartAtSignIn(on bool) { f.signIn = append(f.signIn, on) }
func (f *fakes) RestartToUpdate()         { f.restarts++ }
func (f *fakes) Quit()                    { f.quit++ }

func (f *fakes) menu() Menu { return f.menus[len(f.menus)-1] }

func newDesk() (*Desk, *fakes) {
	f := &fakes{}
	return New(f, f, f, f, f), f
}
