package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// downloadSite serves tag as the latest release, laid out as dl.flockdeck.ai
// is, with its manifest signed by key.
func downloadSite(t *testing.T, tag string, key ed25519.PrivateKey) {
	t.Helper()
	was := feedTag
	feedTag = tag
	name, data := archive(t, "new program")
	feedTag = was
	sums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name))
	files := map[string][]byte{name: data, "checksums.txt": sums, "checksums.txt.sig": selfupdate.Sign(key, sums)}
	served := map[string][]byte{"/latest.json": []byte(`{"version":"` + tag + `"}`)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := served[r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	m := selfupdate.Manifest{Version: tag}
	for n, b := range files {
		served["/"+tag+"/"+n] = b
		m.Files = append(m.Files, selfupdate.ManifestFile{Name: n, URL: srv.URL + "/" + tag + "/" + n, SHA256: fmt.Sprintf("%x", sha256.Sum256(b)), Size: int64(len(b))})
	}
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	served["/"+tag+"/manifest.json"] = manifest
	served["/"+tag+"/manifest.json.sig"] = selfupdate.Sign(key, manifest)
	t.Cleanup(selfupdate.SetSiteForTest(srv.URL))
}

// siteSetup is setup with a download site that names v1.2.0, later than
// anything the GitHub list holds.
func siteSetup(t *testing.T, signedByTrusted bool) (*Updater, string) {
	t.Helper()
	u, exe, _, _ := setup(t, true)
	pub, key, _ := ed25519.GenerateKey(nil)
	t.Cleanup(selfupdate.TrustKeysForTest(pub, nil))
	if !signedByTrusted {
		_, key, _ = ed25519.GenerateKey(nil)
	}
	downloadSite(t, "v1.2.0", key)
	return u, exe
}

func TestTheDownloadSiteIsAskedBeforeGitHub(t *testing.T) {
	u, exe := siteSetup(t, true)
	u.o.api = "http://127.0.0.1:1"
	if err := u.CheckLatest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := u.State(); s.Latest != "v1.2.0" || !s.Available {
		t.Fatalf("%+v", s)
	}
	if err := u.Install(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { return u.State().Phase == PhaseRestarting })
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new program" {
		t.Errorf("program %q", b)
	}
}

// A manifest the release key did not sign is not believed: GitHub answers, and
// what the site named is not offered.
func TestAnUnsignedSiteIsNotBelieved(t *testing.T) {
	u, _ := siteSetup(t, false)
	_, key, _ := ed25519.GenerateKey(nil)
	u.o.api = releaseHost(t, key).URL
	if err := u.CheckLatest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := u.State(); s.Latest != "ide-v1.1.0" {
		t.Errorf("%+v", s)
	}
}
