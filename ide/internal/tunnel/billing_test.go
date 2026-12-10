package tunnel

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/account"
)

func TestBillingLinkFromALocalRelay(t *testing.T) {
	status, answer := http.StatusOK, `{"url":"https://billing.example/start?t=fdl1.secret","expiresAt":"2026-12-10T06:10:00Z"}`
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "POST /api/v1/host/billing/link" || r.Header.Get("Authorization") != "Bearer cred" {
			t.Errorf("asked %s %s with %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	defer relay.Close()
	var logged bytes.Buffer
	r := &Remote{set: settings{Relay: relay.URL, Credential: "cred"}, cfg: Config{Log: log.New(&logged, "", 0)}}
	ctx := context.Background()

	link, expires, err := r.BillingLink(ctx)
	if err != nil || link != "https://billing.example/start?t=fdl1.secret" || !expires.Equal(time.Date(2026, 12, 10, 6, 10, 0, 0, time.UTC)) {
		t.Fatal(link, expires, err)
	}

	// The page navigates to what it is given.
	answer = `{"url":"javascript:alert(1)//fdl1.secret"}`
	if link, _, err := r.BillingLink(ctx); err == nil || link != "" || strings.Contains(err.Error(), "secret") {
		t.Errorf("link %q, error %v", link, err)
	}

	answer = `{"error":"wait a moment and try again"}`
	for _, status = range []int{http.StatusConflict, http.StatusTooManyRequests} {
		if _, _, err := r.BillingLink(ctx); err == nil || err.Error() != "the relay said: wait a moment and try again" {
			t.Errorf("%d: %v", status, err)
		}
	}
	for _, status = range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		if _, _, err := r.BillingLink(ctx); !errors.Is(err, account.ErrBillingUnsupported) {
			t.Errorf("%d: %v", status, err)
		}
	}
	status = http.StatusUnauthorized
	if _, _, err := r.BillingLink(ctx); !errors.Is(err, ErrCredential) {
		t.Error(err)
	}
	if strings.Contains(logged.String(), "secret") {
		t.Errorf("the link was logged: %s", logged.String())
	}
}
