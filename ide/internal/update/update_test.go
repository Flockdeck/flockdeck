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
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) {
	// No test may ask the real download site. The ones about the site serve one.
	selfupdate.SetSiteForTest("http://127.0.0.1:1")
	os.Exit(testiso.Main(m))
}

// feedTag is the tag of the release the fake feed signs and serves.
var feedTag = "v1.1.0"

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
	return fmt.Sprintf("flockdeck_%s_%s_%s%s", feedTag, runtime.GOOS, runtime.GOARCH, ext), b.Bytes()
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
			{"tag_name": "v0.9.4"}, // the old app's
			{"tag_name": "v0.10.0"},
			{"tag_name": "v2.0.0", "draft": true},
			{"tag_name": "ide-v1.9.0"}, // the IDE before v1.0.0
			{"tag_name": "v1.9.0-rc.1", "prerelease": true},
			{"tag_name": "v1.0.0"},
			{"tag_name": feedTag, "assets": assets},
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
		Dir: t.TempDir(), Current: "v1.0.0", Exe: exe, api: releaseHost(t, key).URL, tick: time.Millisecond,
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
	if fmt.Sprint(s.Versions) != "[v1.1.0 v1.0.0]" || s.Latest != "v1.1.0" || !s.Available {
		t.Errorf("%+v", s)
	}
}

// The IDE is released under plain tags from v1.0.0. The old app's v0.x tags
// and the IDE's ide-v tags from before v1.0.0 are never offered.
func TestPlainTagsFromV1AreReleases(t *testing.T) {
	for _, c := range []struct {
		tag, current string
		newer        bool
	}{
		{"v1.0.0", "v0.9.4", false}, // the old app, not a build to update
		{"v1.0.1", "v1.0.0", true},
		{"v1.0.0", "v1.0.0", false},
		{"v1.0.0", "v1.0.1", false},
		{"v1.10.0", "v1.9.0", true},
		{"v1.0.0-rc.1", "v0.9.4", false},
		{"ide-v1.0.1", "v1.0.0", false},
		{"v1.0.1", "ide-v1.0.0", false},
		{"v1.0.0", "dev", false},
		{"v1.0.0", "v1.0.0-3-gabcdef0", false},
		{"v1.0.0", "", false},
	} {
		if got := Newer(c.tag, c.current); got != c.newer {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.tag, c.current, got, c.newer)
		}
	}
	u, _, _, _ := setup(t, true)
	u.o.Current = "ide-v0.1.3"
	if u.Released() {
		t.Error("ide-v0.1.3 is a release")
	}
	u.o.Current = "v1.0.0"
	if !u.Released() {
		t.Error("v1.0.0 is a release")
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
	if s := u.State(); s.Phase != PhaseWaiting || s.Staged != "v1.1.0" {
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

// Apply replaces the host's program and the window beside it.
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
	if b, _ := os.ReadFile(exe); string(b) != "new program" {
		t.Errorf("program %q", b)
	}
}

// "The newest" is only ever a move forward. A release page that lists nothing
// later than the running build, because the later releases were taken down or
// hidden, must not have an install with no version named put an older one in.
// A version named is a choice and is still installed.
func TestTheNewestIsNotInstalledOverALaterBuild(t *testing.T) {
	u, exe, _, restarts := setup(t, true)
	u.o.Current = "v1.2.0"
	if err := u.Install(context.Background(), "", false); err == nil {
		t.Fatal("installed v1.1.0 over v1.2.0")
	}
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	if s := u.State(); string(b) != "old program" || s.Staged != "" || s.Phase != PhaseIdle || s.Error == "" || restarts.Load() != 0 {
		t.Errorf("program %q, state %+v", b, s)
	}
	if err := u.Install(context.Background(), "v1.1.0", false); err != nil {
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
	o.Current = "v1.2.0"
	if s := New(o).State(); s.Staged != "" {
		t.Fatal("kept", s.Staged)
	}
}

func TestTheUpdateCommand(t *testing.T) {
	u, exe, _, _ := setup(t, true)
	o := Options{Dir: t.TempDir(), Current: "v1.0.0", Exe: exe, api: u.o.api}
	content := func() string { b, _ := os.ReadFile(exe); return string(b) }

	var out strings.Builder
	if err := Command(context.Background(), o, true, "", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "v1.1.0 is available") || content() != "old program" {
		t.Errorf("check: %q, program %q", out.String(), content())
	}
	out.Reset()
	if err := Command(context.Background(), o, false, "", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Updated to Flockdeck v1.1.0") || content() != "new program" {
		t.Errorf("update: %q, program %q", out.String(), content())
	}
	out.Reset()
	o.Current = "v1.1.0"
	if err := Command(context.Background(), o, false, "", &out); err != nil || !strings.Contains(out.String(), "is up to date") {
		t.Errorf("a second run: %v %q", err, out.String())
	}
	o.Current = "dev"
	if err := Command(context.Background(), o, false, "", &out); err != ErrNotReleased {
		t.Errorf("a dev build: %v", err)
	}
}

func TestInstallSaysWhyTheProgramCannotBeReplaced(t *testing.T) {
	u, _, _, _ := setup(t, true)
	u.o.Exe = filepath.Join(t.TempDir(), "gone", program())
	err := u.Install(context.Background(), "", false)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "cannot be replaced") {
		t.Fatal(err)
	}
}

// Installing a single-program release into Flockdeck.app is refused as it is
// asked for, with what to do instead, rather than as the host ends, where
// no one would read it. Nothing stays staged and the host does not restart.
func TestInstallRefusesASingleProgramForTheBundle(t *testing.T) {
	u, _, _, restarts := setup(t, true)
	u.o.Exe = filepath.Join(t.TempDir(), "Flockdeck.app", "Contents", "MacOS", program())
	if err := os.MkdirAll(filepath.Dir(u.o.Exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(u.o.Exe, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := u.Install(context.Background(), "", false); !errors.Is(err, selfupdate.ErrNotABundle) {
		t.Fatalf("Install: %v", err)
	}
	if _, ok := selfupdate.Load(u.o.Dir); ok || u.State().Staged != "" {
		t.Error("the release is staged")
	}
	time.Sleep(10 * replyFirst)
	if restarts.Load() != 0 {
		t.Error("the host restarted")
	}
}

// denyNewFiles stops anyone making a file in dir itself, leaving the folders
// already inside it as they were, until the test ends. It skips the test
// where that cannot be done.
func denyNewFiles(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		// Not inherited, so the folders inside keep their rights.
		if out, err := exec.Command("icacls", dir, "/deny", "*S-1-1-0:(WD,AD)").CombinedOutput(); err != nil {
			t.Skipf("cannot deny writing: %v %s", err, out)
		}
		t.Cleanup(func() { _ = exec.Command("icacls", dir, "/remove:d", "*S-1-1-0").Run() })
	} else {
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Skipf("cannot deny writing: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}
	if writable(dir) == nil {
		t.Skip("this account can write the folder all the same")
	}
}

// An update of Flockdeck.app replaces its whole Contents, writing beside it
// in the bundle folder. A bundle folder that cannot be written is said as the
// update is asked for, though the program's own folder can be, rather than
// failing at every restart where no one reads it.
func TestInstallChecksTheBundleFolderCanBeWritten(t *testing.T) {
	u, _, _, restarts := setup(t, true)
	app := filepath.Join(t.TempDir(), "Flockdeck.app")
	u.o.Exe = filepath.Join(app, "Contents", "MacOS", program())
	if err := os.MkdirAll(filepath.Dir(u.o.Exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(u.o.Exe, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	denyNewFiles(t, app)
	if err := writable(filepath.Dir(u.o.Exe)); err != nil {
		t.Skipf("the program's own folder cannot be written either here: %v", err)
	}

	err := u.Install(context.Background(), "", false)
	if err == nil || !strings.Contains(err.Error(), "cannot be replaced") {
		t.Fatalf("Install: %v, want it refused as a copy that cannot be replaced", err)
	}
	if _, ok := selfupdate.Load(u.o.Dir); ok {
		t.Error("the release was staged")
	}
	if restarts.Load() != 0 {
		t.Error("the host restarted")
	}
}
