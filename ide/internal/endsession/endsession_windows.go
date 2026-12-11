package endsession

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmDestroy         = 0x0002
	wmClose           = 0x0010
	// shutdownFirst is the highest shutdown level an application may take:
	// Windows asks it to end before programs at the default level, Claude
	// among them.
	shutdownFirst = 0x3ff
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	registerClass    = user32.NewProc("RegisterClassExW")
	createWindow     = user32.NewProc("CreateWindowExW")
	defWindowProc    = user32.NewProc("DefWindowProcW")
	getMessage       = user32.NewProc("GetMessageW")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	postMessage      = user32.NewProc("PostMessageW")
	postQuitMessage  = user32.NewProc("PostQuitMessage")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	shutdownSettings = kernel32.NewProc("SetProcessShutdownParameters")
)

type wndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

type msg struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

// watcher is what one hidden window does at the end of the session.
type watcher struct {
	stop func()
	done <-chan struct{}
	wait time.Duration
}

var (
	classOnce sync.Once
	classErr  error
	className = windows.StringToUTF16Ptr("FlockdeckEndSession")

	mu       sync.Mutex
	watchers = map[uintptr]watcher{}
)

func register() error {
	classOnce.Do(func() {
		c := wndClassEx{wndProc: syscall.NewCallback(windowProc), className: className}
		c.size = uint32(unsafe.Sizeof(c))
		if r, _, err := registerClass.Call(uintptr(unsafe.Pointer(&c))); r == 0 {
			classErr = err
		}
	})
	return classErr
}

func windowProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmQueryEndSession:
		return 1 // the host does not hold the end back
	case wmEndSession:
		mu.Lock()
		w, ok := watchers[hwnd]
		mu.Unlock()
		if ok && wParam != 0 {
			w.stop()
			// Windows ends the process once this returns.
			select {
			case <-w.done:
			case <-time.After(w.wait):
			}
		}
		return 0
	case wmDestroy:
		mu.Lock()
		delete(watchers, hwnd)
		mu.Unlock()
		postQuitMessage.Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

// watch makes a hidden top-level window, which Windows tells of the end of
// the session as it does every program's windows, and returns it. The window
// is closed once done is.
func watch(stop func(), done <-chan struct{}, wait time.Duration) (uintptr, error) {
	// Asked before Claude, so the host stops while its sessions still run.
	shutdownSettings.Call(shutdownFirst, 0)
	type made struct {
		hwnd uintptr
		err  error
	}
	ready := make(chan made, 1)
	go func() {
		// A window's messages come to the thread that made it.
		runtime.LockOSThread()
		if err := register(); err != nil {
			ready <- made{err: err}
			return
		}
		hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
		if hwnd == 0 {
			ready <- made{err: err}
			return
		}
		mu.Lock()
		watchers[hwnd] = watcher{stop: stop, done: done, wait: wait}
		mu.Unlock()
		ready <- made{hwnd: hwnd}
		// The window goes once the host has stopped, and its thread with it.
		go func() {
			<-done
			postMessage.Call(hwnd, wmClose, 0, 0)
		}()
		var m msg
		for {
			r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	m := <-ready
	if m.err != nil {
		return 0, errors.Join(errors.New("endsession: no window to hear the end of the session"), m.err)
	}
	return m.hwnd, nil
}
