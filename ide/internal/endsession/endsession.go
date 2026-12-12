// Package endsession tells the host that the user is signing out or the
// computer is shutting down, so that it stops in order before its sessions'
// processes are closed. On macOS and Linux the system sends SIGTERM for that,
// which the host already stops on; Windows tells programs with a window, so
// the host keeps a hidden one.
package endsession

import "time"

// wait is the longest Windows is kept waiting for the host to stop.
const wait = 10 * time.Second

// Watch calls stop when the user's session ends, and holds the end back until
// done is closed, for at most wait. It does nothing where SIGTERM says it.
func Watch(stop func(), done <-chan struct{}) error {
	_, err := watch(stop, done, wait)
	return err
}
