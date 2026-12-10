package tunnel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPushCallSendsOnlyTheEndpoint(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.Path+" "+r.URL.RawQuery+string(b))
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"vapidPublicKey":"k"}`)
			return
		}
		_, _ = io.WriteString(w, `{"gone":true}`)
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL + "/api/ide/v1/")
	r := &Remote{host: &Host{base: base, client: srv.Client()}}
	key, err := r.PushKey(context.Background())
	if err != nil || key != "k" {
		t.Fatal(key, err)
	}
	gone, err := r.Push(context.Background(), "https://push.example/e")
	if err != nil || !gone {
		t.Fatal(gone, err)
	}
	want := []string{"GET /api/ide/v1/host/push ", `POST /api/ide/v1/host/push {"endpoint":"https://push.example/e"}`}
	if len(sent) != 2 || sent[0] != want[0] || sent[1] != want[1] {
		t.Fatalf("%q", sent)
	}
	if _, err := (&Remote{}).Push(context.Background(), "x"); err != ErrDisabled {
		t.Fatal(err)
	}
}

// The client asks for the key whenever Notification settings are open, and
// remote access is off unless turned on, so that is not an error to log.
func TestWithRemoteAccessOffThereIsNoKeyAndNoError(t *testing.T) {
	if key, err := (&Remote{}).PushKey(context.Background()); key != "" || err != nil {
		t.Errorf("%q, %v", key, err)
	}
}

func TestARefusedPushSaysWhyInPlainWords(t *testing.T) {
	for _, c := range []struct {
		status int
		code   string
		want   string
		later  bool // worth sending again
	}{
		{http.StatusBadRequest, "bad_request", "does not send to this browser's push service", false},
		{http.StatusForbidden, "plan", "plan", false},
		{http.StatusBadGateway, "push_failed", "push service did not take", true},
		{http.StatusTooManyRequests, "", "could not send", true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, `{"error":{"code":"`+c.code+`"}}`)
		}))
		base, _ := url.Parse(srv.URL + "/api/ide/v1/")
		r := &Remote{host: &Host{base: base, client: srv.Client()}}
		_, err := r.Push(context.Background(), "https://push.example/e")
		srv.Close()
		if err == nil {
			t.Fatalf("%d: no error", c.status)
		}
		msg := err.Error()
		if strings.Contains(msg, "tunnel:") || strings.Contains(msg, "host/push") || strings.Contains(msg, "POST") {
			t.Errorf("%d: internal wording in %q", c.status, msg)
		}
		if !strings.Contains(msg, c.want) {
			t.Errorf("%d: %q does not say %q", c.status, msg, c.want)
		}
		var temp interface{ Temporary() bool }
		if got := errors.As(err, &temp) && temp.Temporary(); got != c.later {
			t.Errorf("%d: temporary %v", c.status, got)
		}
	}
}
