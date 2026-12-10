package selfupdate

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

// client bounds the whole of a request, because an update is never urgent: a
// check that hangs must not be able to hold a shutdown open or keep a
// goroutine for the life of the process. What stops one that hangs is
// stallTimeout; this is only the outer bound, which a link slower than about
// 3KB/s is the only thing to meet.
//
// It was five minutes, and it covers reading the body. The Windows archive is
// 9.4MB, so on a link slower than about 31KB/s the download could never
// finish, and the background check threw away up to five minutes of one
// every time it tried.
//
// abandonedWork is measured from it: a longer bound would let sweepWork clear
// a download that is still being written.
var client = &http.Client{Timeout: requestLimit}

// requestLimit is the longest a request, the body of a download included, is
// given.
const requestLimit = time.Hour

// stallTimeout is how long a request may go with nothing arriving -- no
// answer, or no more of its body -- before it is given up on. A variable so a
// test need not wait it out.
var stallTimeout = time.Minute

// stallTimer is what get does with the wait for something to arrive: restart
// it, and stop it.
type stallTimer interface {
	Reset(d time.Duration) bool
	Stop() bool
}

// stallAfter starts that wait, calling f if d passes with nothing arriving. A
// variable so a test can say when time has passed instead of waiting for it:
// a stall decided by real time is decided by how late this machine's
// scheduler is, which is the test's flake and nothing a person downloading
// can be helped by.
var stallAfter = func(d time.Duration, f func()) stallTimer { return time.AfterFunc(d, f) }

func get(ctx context.Context, url string) (*http.Response, error) {
	// The request is cancelled once stallTimeout passes with nothing arriving,
	// and every byte of the body that does arrive starts that wait again.
	ctx, cancel := context.WithCancel(ctx)
	var stalled atomic.Bool
	timer := stallAfter(stallTimeout, func() { stalled.Store(true); cancel() })
	done := func() { timer.Stop(); cancel() }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		done()
		return nil, err
	}
	req.Header.Set("User-Agent", "flockdeck-updater")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		done()
		if stalled.Load() {
			return nil, stallError(req.URL.Host)
		}
		return nil, err
	}
	resp.Body = &stallReader{body: resp.Body, timer: timer, stalled: &stalled, done: done, host: req.URL.Host}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		// GitHub turns away an address that has asked too often with a 403
		// and says when it may ask again. "403 Forbidden" alone reads as
		// though something were wrong with the release or with this machine.
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			when := "later"
			if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
				when = "after " + time.Unix(reset, 0).Format("15:04")
			}
			return nil, fmt.Errorf("GitHub is limiting how often this address may ask for releases; try again %s", when)
		}
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp, nil
}

// stallReader is a response body that starts get's wait for something to
// arrive again with every byte that does, and says in words when that wait ran
// out rather than passing on a cancelled context.
type stallReader struct {
	body    io.ReadCloser
	timer   stallTimer
	stalled *atomic.Bool
	done    func()
	host    string
}

func (r *stallReader) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	if n > 0 {
		r.timer.Reset(stallTimeout)
	}
	if err != nil && err != io.EOF && r.stalled.Load() {
		return n, stallError(r.host)
	}
	return n, err
}

func (r *stallReader) Close() error {
	err := r.body.Close()
	r.done()
	return err
}

// stallError is what a request that went stallTimeout with nothing arriving
// fails with.
func stallError(host string) error {
	return fmt.Errorf("%s stopped sending for %s, so the request was given up on; try again", host, stallTimeout)
}
