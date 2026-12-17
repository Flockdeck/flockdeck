package gitx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A remote that answers and then stalls is given up on at the low-speed
// limit, with a plain message, rather than held for all of networkTimeout.
// A limit of the user's own wins. Not parallel: it shortens the limits.
func TestARemoteThatStallsIsGivenUpOnSoon(t *testing.T) {
	gone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-gone:
		}
	}))
	defer srv.Close()
	defer close(gone)
	limit, seconds, deadline := lowSpeedLimit, lowSpeedTime, networkTimeout
	t.Cleanup(func() { lowSpeedLimit, lowSpeedTime, networkTimeout = limit, seconds, deadline })
	lowSpeedLimit, lowSpeedTime, networkTimeout = "1000", "1", 20*time.Second

	repo := newRepo(t)
	gitRun(t, repo, "config", "credential.helper", "")
	gitRun(t, repo, "remote", "add", "origin", srv.URL+"/x.git")
	start := time.Now()
	_, err := Fetch(repo)
	if err == nil || !strings.Contains(err.Error(), "stopped sending") || time.Since(start) > 15*time.Second {
		t.Errorf("after %s: err = %v, want the stall said plainly, soon", time.Since(start), err)
	}

	// The user's own, longer, limit is kept: the fetch runs to its deadline.
	gitRun(t, repo, "config", "http.lowSpeedLimit", "1000")
	gitRun(t, repo, "config", "http.lowSpeedTime", "600")
	networkTimeout = 4 * time.Second
	if _, err := Fetch(repo); err == nil || !strings.Contains(err.Error(), "gave up after") {
		t.Errorf("with the user's limit: err = %v, want the deadline", err)
	}
}
