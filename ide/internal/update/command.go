package update

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// ErrNotReleased is the answer of a build that does not update itself.
var ErrNotReleased = errors.New("this build is not from a release, so it does not update itself")

// Command is "flockdeck update": it says what there is and, unless check is
// set, puts the release named by tag, or the latest later one, in place of
// o.Exe at once. The caller makes sure no host is running from it.
func Command(ctx context.Context, o Options, check bool, tag string, out io.Writer) error {
	restart := make(chan struct{})
	o.Sessions = func() (int, int) { return 0, 0 }
	// Nothing is running to be restarted: this only says staging is done.
	o.Restart = func() { close(restart) }
	u := New(o)
	if !u.Released() {
		return ErrNotReleased
	}
	if check || tag == "" {
		if err := u.Check(ctx); err != nil {
			return err
		}
		s := u.State()
		if !s.Available {
			fmt.Fprintf(out, "Flockdeck %s is up to date.\n", o.Current)
			return nil
		}
		if check {
			fmt.Fprintf(out, "Flockdeck %s is available. This is %s.\n", s.Latest, o.Current)
			return nil
		}
	}
	if err := u.Install(ctx, tag, false); err != nil {
		return err
	}
	select {
	case <-restart:
	case <-ctx.Done():
		u.Cancel()
		return ctx.Err()
	}
	staged := u.State().Staged
	if err := u.Apply(); err != nil {
		return err
	}
	fmt.Fprintf(out, "Updated to Flockdeck %s.\n", staged)
	return nil
}
