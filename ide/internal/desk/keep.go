package desk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// quitFile is in the state directory while the host was quit on purpose
// (host.quit). The window then does not start it again by itself.
const quitFile = "quit"

// MarkQuit records that the host is being quit on purpose.
func MarkQuit(dir string) error {
	return os.WriteFile(filepath.Join(dir, quitFile), nil, 0o600)
}

// ClearQuit is called as the host starts: from then on, its end is not one
// that was asked for.
func ClearQuit(dir string) error {
	err := os.Remove(filepath.Join(dir, quitFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Quit reports whether the host was quit on purpose.
func Quit(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, quitFile))
	return err == nil
}

// Keeper decides when the window starts the host again: once it has not
// answered for Down, and then at most once every Every, unless it was quit on
// purpose. Each start that does not bring it back doubles the wait, up to
// Most, so a host that fails as it starts is not started every few seconds
// for ever; a host that stays up for Steady starts the count afresh.
type Keeper struct {
	Dir                       string
	Down, Every, Most, Steady time.Duration

	downSince, upSince, tried time.Time
	wait                      time.Duration
}

// Restart is told whether the host answers now, and reports whether to start
// it.
func (k *Keeper) Restart(now time.Time, up bool) bool {
	if up {
		k.downSince = time.Time{}
		if k.upSince.IsZero() {
			k.upSince = now
		}
		if now.Sub(k.upSince) >= k.Steady {
			k.wait = 0
		}
		return false
	}
	k.upSince = time.Time{}
	if k.downSince.IsZero() {
		k.downSince = now
	}
	if now.Sub(k.downSince) < k.Down || !k.tried.IsZero() && now.Sub(k.tried) < k.wait || Quit(k.Dir) {
		return false
	}
	// A start since which the host has not stayed up for Steady did not
	// bring it back.
	if k.wait == 0 {
		k.wait = k.Every
	} else {
		k.wait = min(2*k.wait, max(k.Most, k.Every))
	}
	k.tried = now
	return true
}

// Quit reports whether the host was quit on purpose.
func (k *Keeper) Quit() bool { return Quit(k.Dir) }

// Waiting is how long after this start the next may come, while the host
// stays away.
func (k *Keeper) Waiting() time.Duration { return k.wait }
