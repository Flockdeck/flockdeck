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
// purpose.
type Keeper struct {
	Dir         string
	Down, Every time.Duration

	downSince, tried time.Time
}

// Restart is told whether the host answers now, and reports whether to start
// it.
func (k *Keeper) Restart(now time.Time, up bool) bool {
	if up {
		k.downSince = time.Time{}
		return false
	}
	if k.downSince.IsZero() {
		k.downSince = now
	}
	if now.Sub(k.downSince) < k.Down || !k.tried.IsZero() && now.Sub(k.tried) < k.Every || Quit(k.Dir) {
		return false
	}
	k.tried = now
	return true
}
