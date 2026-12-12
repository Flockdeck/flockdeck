package tunnel

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/statefile"
)

// Saved reads remote.json in dir: whether remote access is on, and the relay.
// A missing file is remote access never turned on.
func Saved(dir string) (enabled bool, relay string, err error) {
	var set settings
	if _, err := statefile.Load(filepath.Join(dir, remoteFile), &set); err != nil {
		return false, "", err
	}
	relay = set.Relay
	if relay == "" {
		relay = DefaultRelay
	}
	return set.Enabled, relay, nil
}

// pingTimeout bounds a ping, so a relay that does not answer is reported.
const pingTimeout = 10 * time.Second

// Ping asks the relay's health address, with no credential. took is how long
// the answer took, and skew how far the relay's clock, from its Date header,
// is ahead of this one's at the middle of the request.
func Ping(ctx context.Context, relay string, now func() time.Time) (took, skew time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	start := now()
	resp, err := send(ctx, noRedirect, http.MethodGet, strings.TrimSuffix(relay, "/")+"/healthz", "", nil)
	if err != nil {
		return 0, 0, err
	}
	resp.Body.Close()
	end := now()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("it answered %s", resp.Status)
	}
	took = end.Sub(start)
	date, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return took, 0, fmt.Errorf("it sent no time: %w", err)
	}
	// The Date header is whole seconds, so up to a second of skew is not seen.
	return took, date.Sub(start.Add(took / 2)), nil
}
