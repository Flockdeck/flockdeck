package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func program() string {
	if runtime.GOOS == "windows" {
		return "flockdeck.exe"
	}
	return "flockdeck"
}

func window() string { return strings.Replace(program(), "flockdeck", "flockdeck-app", 1) }

func archive(t *testing.T, content string) (name string, data []byte) {
	t.Helper()
	var b bytes.Buffer
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
		z := zip.NewWriter(&b)
		for name, body := range map[string]string{program(): content, window(): "new window"} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			w.Write([]byte(body))
		}
		z.Close()
	} else {
		g := gzip.NewWriter(&b)
		w := tar.NewWriter(g)
		for name, body := range map[string]string{program(): content, window(): "new window"} {
			w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
			w.Write([]byte(body))
		}
		w.Close()
		g.Close()
	}
	return fmt.Sprintf("flockdeck_ide-v1.1.0_%s_%s%s", runtime.GOOS, runtime.GOARCH, ext), b.Bytes()
}

// releaseHost serves a list holding one IDE release signed with key, among
// releases that must be passed over.
func releaseHost(t *testing.T, key ed25519.PrivateKey) *httptest.Server {
	t.Helper()
	name, data := archive(t, "new program")
	sums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name))
	files := map[string][]byte{name: data, "checksums.txt": sums, "checksums.txt.sig": selfupdate.Sign(key, sums)}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := files[filepath.Base(r.URL.Path)]; ok {
			w.Write(b)
			return
		}
		if r.URL.Path != "/repos/"+selfupdate.Repo+"/releases" {
			http.NotFound(w, r)
			return
		}
		var assets []map[string]any
		for n, b := range files {
			assets = append(assets, map[string]any{"name": n, "browser_download_url": srv.URL + "/dl/" + n, "size": len(b)})
		}
		json.NewEncoder(w).Encode([]map[string]any{
			{"tag_name": "v9.0.0"}, // the old app's
			{"tag_name": "ide-v2.0.0", "draft": true},
			{"tag_name": "ide-v1.9.0-rc.1", "prerelease": true},
			{"tag_name": "ide-v1.0.0", "prerelease": true}, // every IDE release is marked so
			{"tag_name": "ide-v1.1.0", "assets": assets},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func setup(t *testing.T, signedByTrusted bool) (*Updater, string, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	replyFirst = time.Millisecond
	pub, key, _ := ed25519.GenerateKey(nil)
	t.Cleanup(selfupdate.TrustKeysForTest(pub, nil))
	if !signedByTrusted {
		_, key, _ = ed25519.GenerateKey(nil)
	}
	exe := filepath.Join(t.TempDir(), program())
	if err := os.WriteFile(exe, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	var working, restarts atomic.Int32
	u := New(Options{
		Dir: t.TempDir(), Current: "ide-v1.0.0", Exe: exe, api: releaseHost(t, key).URL, tick: time.Millisecond,
		Sessions: func() (int, int) { return 1, int(working.Load()) },
		Restart:  func() { restarts.Add(1) },
	})
	return u, exe, &working, &restarts
}

func wait(t *testing.T, what func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !what(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out")
		}
	}
}

func TestOnlyIDETagsAreReleases(t *testing.T) {
	u, _, _, _ := setup(t, true)
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := u.State()
	if fmt.Sprint(s.Versions) != "[ide-v1.1.0 ide-v1.0.0]" || s.Latest != "ide-v1.1.0" || !s.Available {
		t.Errorf("%+v", s)
	}
	for _, v := range []string{"v2.0.0", "dev", "ide-v1.0.0-3-gabcdef0", ""} {
		if Newer("ide-v1.1.0", v) {
			t.Errorf("a build %q would be updated", v)
		}
	}
}

func TestABadSignatureChangesNothing(t *testing.T) {
	u, exe, _, restarts := setup(t, false)
	if err := u.Install(context.Background(), "", false); err == nil {
		t.Fatal("installed")
	}
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	s := u.State()
	if string(b) != "old program" || s.Staged != "" || s.Phase != PhaseIdle || s.Error == "" || restarts.Load() != 0 {
		t.Errorf("program %q, state %+v", b, s)
	}
}

func TestInstallWaitsForIdleThenRestartsAndApplies(t *testing.T) {
	u, exe, working, restarts := setup(t, true)
	working.Store(1)
	if err := u.Install(context.Background(), "", true); err != nil {
		t.Fatal(err)
	}
	if s := u.State(); s.Phase != PhaseWaiting || s.Staged != "ide-v1.1.0" {
		t.Fatalf("%+v", s)
	}
	if err := u.Restart(false); err != ErrBusy {
		t.Fatal(err)
	}
	u.Cancel()
	wait(t, func() bool { return u.State().Phase == PhaseIdle })
	if restarts.Load() != 0 {
		t.Fatal("restarted after Cancel")
	}
	if err := u.Restart(true); err != nil {
		t.Fatal(err)
	}
	working.Store(0)
	wait(t, func() bool { return restarts.Load() == 1 })
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new program" {
		t.Errorf("program %q", b)
	}
}

func TestApplyReplacesTheWindowBesideTheHost(t *testing.T) {
	u, exe, _, restarts := setup(t, true)
	app := filepath.Join(filepath.Dir(exe), window())
	if err := os.WriteFile(app, []byte("old window"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := u.Install(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { return restarts.Load() == 1 })
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(app); string(b) != "new window" {
		t.Errorf("window %q", b)
	}
}

// "The newest" is only ever a move forward. A release page that lists nothing
// later than the running build, because the later releases were taken down or
// hidden, must not have an install with no version named put an older one in.
// A version named is a choice and is still installed.
func TestTheNewestIsNotInstalledOverALaterBuild(t *testing.T) {
	u, exe, _, restarts := setup(t, true)
	u.o.Current = "ide-v1.2.0"
	if err := u.Install(context.Background(), "", false); err == nil {
		t.Fatal("installed ide-v1.1.0 over ide-v1.2.0")
	}
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	if s := u.State(); string(b) != "old program" || s.Staged != "" || s.Phase != PhaseIdle || s.Error == "" || restarts.Load() != 0 {
		t.Errorf("program %q, state %+v", b, s)
	}
	if err := u.Install(context.Background(), "ide-v1.1.0", false); err != nil {
		t.Fatal("a version named was refused:", err)
	}
}

// A staged update that something else has overtaken must not put an older
// program back at a later restart.
func TestAStagedUpdateOfAnotherVersionIsDropped(t *testing.T) {
	u, _, _, restarts := setup(t, true)
	if err := u.Install(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { return restarts.Load() == 1 })
	o := u.o
	if s := New(o).State(); s.Staged == "" {
		t.Fatal("dropped by the version that staged it")
	}
	o.Current = "ide-v1.2.0"
	if s := New(o).State(); s.Staged != "" {
		t.Fatal("kept", s.Staged)
	}
}
