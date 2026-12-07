package tunnel

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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
