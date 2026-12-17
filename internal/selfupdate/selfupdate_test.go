package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/testiso"
	"github.com/jmwri/flockdeck/internal/testiso/depth"
)

// runningOld makes this test binary stand in for a program still running: set,
// it sleeps rather than running the tests.
const runningOld = "SELFUPDATE_TEST_RUNNING_OLD"

func TestMain(m *testing.M) {
	depth.Guard()
	if os.Getenv(runningOld) != "" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(testiso.Main(m))
}

// A second update put in place before a restart finds the first one's .old
// still running (the instance started before either update is running from
// it), and Windows will neither delete that file nor rename anything over it.
// The update has to go in all the same, not send the user off to an
// administrator shell.
func TestApplyWhileTheLastReplacedProgramIsStillRunning(t *testing.T) {
	dir, install := t.TempDir(), t.TempDir()
	exe := filepath.Join(install, binaryName)

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := copyFile(self, exe+".old"); err != nil {
		t.Fatal(err)
	}
	old := exec.Command(exe + ".old")
	old.Env = append(os.Environ(), runningOld+"=1")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { old.Process.Kill(); old.Wait() })

	if err := os.WriteFile(exe, []byte("the version the first update put in"), 0o755); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(dir, "staging", binaryName)
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("the new program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := recordAt(dir, &Pending{Version: "v9.9.9", Binary: staged}); err != nil {
		t.Fatal(err)
	}

	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "the new program" {
		t.Errorf("installed binary = %q, want the new program", got)
	}
}

// buildArchive makes a release archive of the shape cmd/release produces, in
// the format this platform's release uses, holding body as the binary.
func buildArchive(t *testing.T, body string) (name string, data []byte) {
	t.Helper()
	return buildArchiveOf(t, map[string]string{binaryName: body})
}

// buildArchiveOf is buildArchive holding each named file with its body.
func buildArchiveOf(t *testing.T, files map[string]string) (name string, data []byte) {
	t.Helper()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)

	if runtime.GOOS == "windows" {
		bw := &byteWriter{}
		zw := zip.NewWriter(bw)
		for _, n := range names {
			h := &zip.FileHeader{Name: n, Method: zip.Deflate}
			h.SetMode(0o755)
			w, err := zw.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(files[n])); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return "flockdeck_v9.9.9_" + runtime.GOOS + "_" + runtime.GOARCH + ".zip", bw.b
	}

	bw := &byteWriter{}
	gz := gzip.NewWriter(bw)
	tw := tar.NewWriter(gz)
	for _, n := range names {
		if err := tw.WriteHeader(&tar.Header{
			Name: n, Mode: 0o755, Size: int64(len(files[n])), Format: tar.FormatPAX,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(files[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return "flockdeck_v9.9.9_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz", bw.b
}

type byteWriter struct{ b []byte }

func (w *byteWriter) Write(p []byte) (int, error) { w.b = append(w.b, p...); return len(p), nil }

// testKey signs the checksums.txt of the releases these tests serve as
// GitHub, which carries the release key's signature of every release's.
var testKey = func() ed25519.PrivateKey {
	_, k, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err)
	}
	return k
}()

// signedByTestKey is checksums.txt.sig for sums, signed by testKey, which the
// updater trusts in place of the release key until the test ends.
func signedByTestKey(t *testing.T, sums []byte) []byte {
	t.Helper()
	old := trustedKey
	trustedKey = testKey.Public().(ed25519.PublicKey)
	t.Cleanup(func() { trustedKey = old })
	return Sign(testKey, sums)
}

// releaseServer stands in for GitHub, serving one release, its checksums.txt
// signed as the release workflow signs it, whose checksums file can be made to
// disagree with the archive so the checking path can be tested.
func releaseServer(t *testing.T, archiveName string, archive []byte, sum string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server

	sums := []byte(fmt.Sprintf("%s  %s\n", sum, archiveName))
	sig := signedByTestKey(t, sums)
	mux.HandleFunc("/archive", func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) { w.Write(sums) })
	mux.HandleFunc("/checksums.txt.sig", func(w http.ResponseWriter, r *http.Request) { w.Write(sig) })
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Release{
			Version: "v9.9.9",
			Notes:   "notes",
			URL:     "https://example.invalid/rel",
			Assets: []Asset{
				{Name: archiveName, URL: srv.URL + "/archive"},
				{Name: "checksums.txt", URL: srv.URL + "/checksums.txt"},
				{Name: "checksums.txt.sig", URL: srv.URL + "/checksums.txt.sig"},
			},
		})
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func fetchRelease(t *testing.T, url string) *Release {
	t.Helper()
	resp, err := get(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var rel Release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		t.Fatal(err)
	}
	return &rel
}

func TestStageUnpacksTheBinaryAndRecordsIt(t *testing.T) {
	const body = "the new program"
	name, archive := buildArchive(t, body)
	h := sha256.Sum256(archive)
	srv := releaseServer(t, name, archive, hex.EncodeToString(h[:]))

	dir := t.TempDir()
	p, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if p.Version != "v9.9.9" {
		t.Errorf("version = %q, want v9.9.9", p.Version)
	}
	got, err := os.ReadFile(p.Binary)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Errorf("staged binary = %q, want %q", got, body)
	}

	loaded, ok := Load(dir)
	if !ok || loaded.Version != "v9.9.9" {
		t.Errorf("Load = %+v, %v; want the staged update", loaded, ok)
	}
}

// Two downloads can be under way at once (`flockdeck update` while the
// application's own check is downloading), and each began by clearing the one
// work directory there was, the other's half-written archive with it.
func TestTwoStagingsAtOnceBothFinish(t *testing.T) {
	const body = "the new program"
	name, archive := buildArchive(t, body)
	h := sha256.Sum256(archive)

	// The first download stays under way, its file open and half written,
	// until the second has finished.
	started, hold := make(chan struct{}), make(chan struct{})
	var downloads atomic.Int32
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/archive", func(w http.ResponseWriter, r *http.Request) {
		if downloads.Add(1) > 1 {
			w.Write(archive)
			return
		}
		w.Write(archive[:len(archive)/2])
		w.(http.Flusher).Flush()
		close(started)
		<-hold
		w.Write(archive[len(archive)/2:])
	})
	sums := []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(h[:]), name))
	sig := signedByTestKey(t, sums)
	mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) { w.Write(sums) })
	mux.HandleFunc("/checksums.txt.sig", func(w http.ResponseWriter, r *http.Request) { w.Write(sig) })
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Release{Version: "v9.9.9", Assets: []Asset{
			{Name: name, URL: srv.URL + "/archive"},
			{Name: "checksums.txt", URL: srv.URL + "/checksums.txt"},
			{Name: "checksums.txt.sig", URL: srv.URL + "/checksums.txt.sig"},
		}})
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	letGo := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(letGo) // before the server closes, which waits for the handler

	dir := t.TempDir()
	first := make(chan error, 1)
	go func() {
		_, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir)
		first <- err
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the first download never started")
	}
	if _, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir); err != nil {
		t.Errorf("staging while another download was under way: %v", err)
	}
	letGo()
	if err := <-first; err != nil {
		t.Errorf("the download that was under way, once the other had finished: %v", err)
	}
	p, ok := Load(dir)
	if !ok {
		t.Fatal("nothing is staged")
	}
	if got, err := os.ReadFile(p.Binary); err != nil || string(got) != body {
		t.Errorf("staged binary = %q, %v; want %q", got, err, body)
	}
}

// What an interrupted download left is cleared once it is old enough that
// nothing can still be writing it, and not before: a young one may be another
// download's, under way.
func TestStageClearsWhatAnInterruptedDownloadLeft(t *testing.T) {
	name, archive := buildArchive(t, "the new program")
	h := sha256.Sum256(archive)
	srv := releaseServer(t, name, archive, hex.EncodeToString(h[:]))

	dir := t.TempDir()
	old, young := filepath.Join(dir, "staging.new"), filepath.Join(dir, "staging.new-123")
	for _, d := range []string{old, young} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-2 * abandonedWork)
	if err := os.Chtimes(old, long, long); err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the work directory of a download interrupted long ago is still there")
	}
	if _, err := os.Stat(young); err != nil {
		t.Errorf("a work directory another download may be writing was cleared: %v", err)
	}
}

// Apply moves aside the file a link leads to, and the sweep looked beside the
// link: started through one, as macOS reports a program, the old program was
// never cleared away.
func TestSweepFindsWhatApplyMovedAsideThroughALink(t *testing.T) {
	dir := t.TempDir()
	realDir, linkDir := filepath.Join(dir, "real"), filepath.Join(dir, "bin")
	for _, d := range []string{realDir, linkDir} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(realDir, binaryName)
	if err := os.WriteFile(program, []byte("the program"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(linkDir, binaryName)
	if err := os.Symlink(program, link); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}
	if err := os.WriteFile(program+".old", []byte("the old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	Sweep(link)
	if _, err := os.Stat(program + ".old"); err == nil {
		t.Error("the program an update moved aside is still there, beside the file the link leads to")
	}
	if _, err := os.Stat(program); err != nil {
		t.Errorf("the program itself went: %v", err)
	}
}

// A download that keeps arriving is not cut off for being slow, and one that
// stops arriving is given up on. The client's deadline covered reading the
// whole body, so below about 31KB/s the Windows archive could never finish.
//
// Time here is the test's to give out, not the clock's. The stall is a gap
// between two bytes longer than stallTimeout, and a gap of real time is
// however late this machine's scheduler is: a Windows runner under load went
// 300ms between bytes and then more than a second, and gave up on a download
// that was still arriving, however long the allowance was made. So the wait
// is a timer the test advances, each byte is let through only once the client
// has read the one before, and what passes between two bytes is exactly what
// the test says.
func TestASlowDownloadIsKeptAndAStalledOneIsNot(t *testing.T) {
	oldTimeout, oldAfter := stallTimeout, stallAfter
	stallTimeout = time.Second
	clock := &fakeStall{resets: make(chan struct{}, 1024)}
	stallAfter = clock.after
	t.Cleanup(func() { stallTimeout, stallAfter = oldTimeout, oldAfter })

	body := bytes.Repeat([]byte("x"), 60)
	sent := make(chan struct{})  // a byte has gone out
	next := make(chan struct{})  // the test is ready for another
	stuck := make(chan struct{}) // the server has stopped sending
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := range body {
			if r.URL.Path == "/stalls" && i == len(body)/2 {
				close(stuck)
				select {
				case <-hold:
				case <-r.Context().Done():
				}
				return
			}
			w.Write(body[i : i+1])
			w.(http.Flusher).Flush()
			select {
			case sent <- struct{}{}:
			case <-r.Context().Done():
				return
			}
			select {
			case <-next:
			case <-r.Context().Done():
				return
			}
		}
	}))
	// A handler waits for the test to release the next byte, and a client that
	// never got to read one is not going to hang up: srv.Close would wait for
	// the handler as long as the test binary's timeout. The connections are cut
	// first, so a failure here is a failure and not twenty minutes of nothing.
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})
	t.Cleanup(sync.OnceFunc(func() { close(hold) }))

	h := sha256.Sum256(body)
	want := hex.EncodeToString(h[:])
	fetch := func(path string) chan error {
		done := make(chan error, 1)
		go func() {
			done <- download(context.Background(), srv.URL+path, filepath.Join(t.TempDir(), "got"), want, int64(len(body)))
		}()
		return done
	}
	// pace lets bytes through one at a time, a little under the allowance
	// between each, so the download takes far longer than that in all.
	pace := func(bytes int) {
		t.Helper()
		clock.forgetResets()
		for i := 0; i < bytes; i++ {
			select {
			case <-sent:
			case <-time.After(30 * time.Second):
				t.Fatal("the server never sent a byte")
			}
			clock.afterNextReset(t)
			clock.advance(stallTimeout * 6 / 10)
			select {
			case next <- struct{}{}:
			case <-time.After(30 * time.Second):
				t.Fatal("the server was not waiting for the next byte")
			}
		}
	}

	slow := fetch("/slow")
	pace(len(body))
	select {
	case err := <-slow:
		if err != nil {
			t.Errorf("a download that kept arriving, slowly: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the slow download never finished")
	}

	stalls := fetch("/stalls")
	pace(len(body) / 2)
	select {
	case <-stuck:
	case <-time.After(30 * time.Second):
		t.Fatal("the server never stopped sending")
	}
	clock.advance(stallTimeout + time.Millisecond)
	select {
	case err := <-stalls:
		if err == nil || !strings.Contains(err.Error(), "stopped sending") {
			t.Errorf("a download that stopped arriving = %v, want it given up on as having stopped", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("a stalled download was not given up on")
	}
}

// fakeStall is a timer whose time passes only when advance says. It serves as
// stallAfter: the wait runs out once advance has carried time past the moment
// it was last started or restarted.
type fakeStall struct {
	mu     sync.Mutex
	now    time.Duration
	fireAt time.Duration
	armed  bool
	f      func()
	resets chan struct{} // one for each Reset, so a test can tell the client has read a byte
	total  int           // every Reset there has been, for saying what happened when one is missing
}

func (c *fakeStall) after(d time.Duration, f func()) stallTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.f, c.fireAt, c.armed = f, c.now+d, true
	return c
}

func (c *fakeStall) Reset(d time.Duration) bool {
	c.mu.Lock()
	was := c.armed
	c.fireAt, c.armed = c.now+d, true
	c.total++
	c.mu.Unlock()
	select {
	case c.resets <- struct{}{}:
	default:
	}
	return was
}

func (c *fakeStall) Stop() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	was := c.armed
	c.armed = false
	return was
}

// afterNextReset waits for the client to read what has just been sent, which
// restarts the wait.
func (c *fakeStall) afterNextReset(t *testing.T) {
	t.Helper()
	select {
	case <-c.resets:
	case <-time.After(30 * time.Second):
		c.mu.Lock()
		defer c.mu.Unlock()
		t.Fatalf("the client never read the byte it was sent: %d resets in all, timer armed %v, now %v, fires at %v", c.total, c.armed, c.now, c.fireAt)
	}
	c.forgetResets()
}

// forgetResets drops the Resets already counted, so that the next one waited
// for is the next byte's and not one left over.
func (c *fakeStall) forgetResets() {
	for {
		select {
		case <-c.resets:
		default:
			return
		}
	}
}

func (c *fakeStall) advance(d time.Duration) {
	c.mu.Lock()
	c.now += d
	fire := c.armed && c.now >= c.fireAt
	f := c.f
	if fire {
		c.armed = false
	}
	c.mu.Unlock()
	if fire {
		f()
	}
}

// A download that goes on past the size its release gives is given up on as
// soon as it does. The size is signed in the site's manifest, and a body that
// never ended used to be written to disk until requestLimit, an hour, ran out,
// on every check, since the hash can only be checked at the end.
func TestADownloadLargerThanItsSizeIsCutOff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := bytes.Repeat([]byte("x"), 32<<10)
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)

	// Long enough for a download that is cut off, and far short of what an
	// endless one read to the end would take.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dest := filepath.Join(t.TempDir(), "archive")
	err := download(ctx, srv.URL, dest, sha([]byte("the release")), 1<<20)
	var mismatch mismatchError
	if !errors.As(err, &mismatch) || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("download of a body that never ends = %v, want it refused as larger than its size", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Errorf("what was downloaded is still on disk: %v", err)
	}
}

func TestStageRefusesAnArchiveThatDoesNotMatchItsChecksum(t *testing.T) {
	name, archive := buildArchive(t, "the new program")
	// A hash of something else entirely: what a corrupted or swapped download
	// looks like from here.
	wrong := sha256.Sum256([]byte("not what was served"))
	srv := releaseServer(t, name, archive, hex.EncodeToString(wrong[:]))

	dir := t.TempDir()
	if _, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir); err == nil {
		t.Fatal("Stage accepted an archive that did not match its published checksum")
	}
	if _, ok := Load(dir); ok {
		t.Error("a rejected download was still recorded as staged")
	}
}

// A newer release that fails to download must not cost the update already
// staged: the top bar is still offering it, and a restart has to apply it.
func TestStageKeepsTheStagedUpdateWhenANewerOneFails(t *testing.T) {
	name, archive := buildArchive(t, "the new program")
	h := sha256.Sum256(archive)
	good := releaseServer(t, name, archive, hex.EncodeToString(h[:]))
	dir := t.TempDir()
	if _, err := Stage(context.Background(), fetchRelease(t, good.URL+"/release"), dir); err != nil {
		t.Fatalf("Stage: %v", err)
	}

	wrong := sha256.Sum256([]byte("not what was served"))
	bad := releaseServer(t, name, archive, hex.EncodeToString(wrong[:]))
	newer := fetchRelease(t, bad.URL+"/release")
	newer.Version = "v9.9.10"
	if _, err := Stage(context.Background(), newer, dir); err == nil {
		t.Fatal("Stage accepted an archive that did not match its published checksum")
	}

	p, ok := Load(dir)
	if !ok || p.Version != "v9.9.9" {
		t.Fatalf("Load = %+v, %v; want v9.9.9 still staged", p, ok)
	}
	if got, err := os.ReadFile(p.Binary); err != nil || string(got) != "the new program" {
		t.Errorf("staged binary = %q, %v; want it untouched", got, err)
	}
}

// A download that cannot be put where the staged update is must not cost that
// update. The staged one was removed first, so a rename that then failed (on
// Windows, a virus scanner holding the new program) left nothing to apply
// while the top bar went on offering it.
func TestStageKeepsTheStagedUpdateWhenItsReplacementCannotBePutInPlace(t *testing.T) {
	name, archive := buildArchive(t, "the new program")
	h := sha256.Sum256(archive)
	good := releaseServer(t, name, archive, hex.EncodeToString(h[:]))
	dir := t.TempDir()
	if _, err := Stage(context.Background(), fetchRelease(t, good.URL+"/release"), dir); err != nil {
		t.Fatalf("Stage: %v", err)
	}

	staging := filepath.Join(dir, "staging")
	old := rename
	rename = func(src, dst string) error {
		if dst == staging && strings.HasPrefix(filepath.Base(src), "staging.new-") {
			return &os.LinkError{Op: "rename", Old: src, New: dst, Err: errors.New("held by a virus scanner")}
		}
		return old(src, dst)
	}
	t.Cleanup(func() { rename = old })

	name, archive = buildArchive(t, "another program")
	h = sha256.Sum256(archive)
	other := releaseServer(t, name, archive, hex.EncodeToString(h[:]))
	if _, err := Stage(context.Background(), fetchRelease(t, other.URL+"/release"), dir); err == nil {
		t.Fatal("Stage reported a download it could not put in place as staged")
	}

	p, ok := Load(dir)
	if !ok {
		t.Fatal("the update staged before is gone")
	}
	if got, err := os.ReadFile(p.Binary); err != nil || string(got) != "the new program" {
		t.Errorf("staged binary = %q, %v; want the update staged before", got, err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "staging.old-") {
			t.Errorf("%s was left behind with the update put back", e.Name())
		}
	}
}

// Replacing what is staged waits out a moment's hold on it, as the state
// files' saves do. Windows will not rename a directory while anything has a
// file in it open, and a virus scanner opens every program written.
func TestStageWaitsOutAMomentsHoldOnTheStagedUpdate(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses to rename a directory holding a file that is open")
	}
	name, archive := buildArchive(t, "the new program")
	h := sha256.Sum256(archive)
	srv := releaseServer(t, name, archive, hex.EncodeToString(h[:]))
	dir := t.TempDir()
	first, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}

	// The staged program is opened just before the swap, as a scanner would
	// open it, and let go of a tenth of a second later.
	old := rename
	var hold sync.Once
	rename = func(src, dst string) error {
		hold.Do(func() {
			f, err := os.Open(first.Binary)
			if err != nil {
				t.Errorf("hold the staged program: %v", err)
				return
			}
			time.AfterFunc(100*time.Millisecond, func() { f.Close() })
		})
		return old(src, dst)
	}
	t.Cleanup(func() { rename = old })
	rel := fetchRelease(t, srv.URL+"/release")

	if _, err := Stage(context.Background(), rel, dir); err != nil {
		t.Fatalf("Stage with the staged program held open for a moment: %v", err)
	}
	if p, ok := Load(dir); !ok || staged(t, p) != "the new program" {
		t.Errorf("Load = %+v, %v; want the new download staged", p, ok)
	}
}

// A host stopped at any step of staging a release over another, killed or by
// a power cut, leaves a record that names the program staged beside it, or
// none. One written after the swap named the release before over the new
// one's program, and the next exit installed a release the top bar had not
// offered: an older one, when the new download was a rollback.
func TestARecordAlwaysNamesTheProgramStagedBesideIt(t *testing.T) {
	nameA, archA := buildArchive(t, "program A")
	hA := sha256.Sum256(archA)
	srvA := releaseServer(t, nameA, archA, hex.EncodeToString(hA[:]))
	nameB, archB := buildArchive(t, "program B")
	hB := sha256.Sum256(archB)
	srvB := releaseServer(t, nameB, archB, hex.EncodeToString(hB[:]))
	dir := t.TempDir()
	relA, relB := fetchRelease(t, srvA.URL+"/release"), fetchRelease(t, srvB.URL+"/release")
	relA.Notes, relB.Notes = "A", "B"
	if _, err := Stage(context.Background(), relA, dir); err != nil {
		t.Fatal(err)
	}
	checkEachRename(t, func(step string) {
		p, ok := Load(dir)
		if !ok {
			return
		}
		if got, err := os.ReadFile(p.Binary); err != nil || string(got) != "program "+p.Notes {
			t.Errorf("%s: the record names release %s beside %q (%v)", step, p.Notes, got, err)
		}
	})
	if _, err := Stage(context.Background(), relB, dir); err != nil {
		t.Fatal(err)
	}
	if p, ok := Load(dir); !ok || p.Notes != "B" {
		t.Errorf("Load = %+v, %v; want B staged", p, ok)
	}
}

// A checksums file whose entry is not a SHA-256 at all has to be refused, not
// compared. Comparing it panicked, in the background watcher, which ends the
// whole application.
func TestStageRefusesAChecksumThatIsNotASHA256(t *testing.T) {
	name, archive := buildArchive(t, "the new program")
	srv := releaseServer(t, name, archive, "abc123")

	dir := t.TempDir()
	if _, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir); err == nil {
		t.Fatal("Stage accepted a checksum that is not a SHA-256")
	}
	if _, ok := Load(dir); ok {
		t.Error("a download with no usable checksum was recorded as staged")
	}
}

func TestStageRefusesAReleaseWithNothingForThisPlatform(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Release{
			Version: "v9.9.9",
			Assets:  []Asset{{Name: "flockdeck_v9.9.9_plan9_mips.tar.gz"}, {Name: "checksums.txt"}},
		})
	}))
	defer srv.Close()

	if _, err := Stage(context.Background(), fetchRelease(t, srv.URL), t.TempDir()); err != ErrNoAsset {
		t.Errorf("err = %v, want ErrNoAsset", err)
	}
}

func TestApplySwapsTheBinaryAndMovesTheOldOneAside(t *testing.T) {
	dir := t.TempDir()
	install := t.TempDir()

	exe := filepath.Join(install, binaryName)
	if err := os.WriteFile(exe, []byte("the old program"), 0o755); err != nil {
		t.Fatal(err)
	}

	staging := filepath.Join(dir, "staging")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(staging, binaryName)
	if err := os.WriteFile(staged, []byte("the new program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := recordAt(dir, &Pending{Version: "v9.9.9", Binary: staged}); err != nil {
		t.Fatal(err)
	}

	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "the new program" {
		t.Errorf("installed binary = %q, want the new program", got)
	}
	if _, err := os.Stat(exe + ".old"); err != nil {
		t.Error("the replaced program was not moved aside for the next start to sweep")
	}
	if _, ok := Load(dir); ok {
		t.Error("the update was still recorded as pending after being applied")
	}

	Sweep(exe)
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Error("Sweep left the moved-aside program behind")
	}
}

// withCompanion has the updater carry a Companion for the test.
func withCompanion(t *testing.T) string {
	t.Helper()
	old := Companion
	Companion = "flockdeck-app"
	t.Cleanup(func() { Companion = old })
	return Companion
}

// The release carries the window beside the program, and it is staged with
// it. A release without one stages the program alone.
func TestStageUnpacksTheCompanion(t *testing.T) {
	companion := withCompanion(t)
	for _, withIt := range []bool{true, false} {
		files := map[string]string{binaryName: "the new program"}
		if withIt {
			files[companion] = "the new window"
		}
		name, archive := buildArchiveOf(t, files)
		h := sha256.Sum256(archive)
		srv := releaseServer(t, name, archive, hex.EncodeToString(h[:]))

		dir := t.TempDir()
		p, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir)
		if err != nil {
			t.Fatalf("with the companion %v: Stage: %v", withIt, err)
		}
		if !withIt {
			if p.Companion != "" {
				t.Errorf("a release without the companion staged one: %q", p.Companion)
			}
			continue
		}
		if got, err := os.ReadFile(p.Companion); err != nil || string(got) != "the new window" {
			t.Errorf("staged companion = %q, %v; want the new window", got, err)
		}
		if loaded, ok := Load(dir); !ok || loaded.Companion != p.Companion {
			t.Errorf("Load = %+v, %v; want the staged companion recorded", loaded, ok)
		}
	}
}

// stageWithCompanion stages the new program and window under dir, as Stage
// leaves them.
func stageWithCompanion(t *testing.T, dir, companion string) {
	t.Helper()
	staging := filepath.Join(dir, "staging")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{binaryName: "the new program", companion: "the new window"} {
		if err := os.WriteFile(filepath.Join(staging, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p := &Pending{Version: "v9.9.9", Binary: filepath.Join(staging, binaryName), Companion: filepath.Join(staging, companion)}
	if err := recordAt(dir, p); err != nil {
		t.Fatal(err)
	}
}

// The window goes in with the program where it is installed, and what it
// replaced is swept like the program's. Where it is not installed, it is not
// put there.
func TestApplyPutsTheCompanionInPlaceToo(t *testing.T) {
	companion := withCompanion(t)
	for _, hadIt := range []bool{true, false} {
		dir, install := t.TempDir(), t.TempDir()
		exe, window := filepath.Join(install, binaryName), filepath.Join(install, companion)
		if err := os.WriteFile(exe, []byte("the old program"), 0o755); err != nil {
			t.Fatal(err)
		}
		if hadIt {
			if err := os.WriteFile(window, []byte("the old window"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		stageWithCompanion(t, dir, companion)

		if err := Apply(dir, exe); err != nil {
			t.Fatalf("had the window %v: Apply: %v", hadIt, err)
		}
		if got, _ := os.ReadFile(exe); string(got) != "the new program" {
			t.Errorf("had the window %v: program = %q", hadIt, got)
		}
		got, err := os.ReadFile(window)
		switch {
		case hadIt && string(got) != "the new window":
			t.Errorf("window = %q, %v; want the new one", got, err)
		case !hadIt && err == nil:
			t.Errorf("a window the installation never had was put in: %q", got)
		}
		Sweep(exe)
		if _, err := os.Stat(window + ".old"); !os.IsNotExist(err) {
			t.Errorf("had the window %v: Sweep left the replaced window behind", hadIt)
		}
	}
}

// The program and the window go in together or not at all: a program that
// cannot be put in place takes the window that went in before it back out, and
// the update stays staged for the next attempt.
func TestApplyNeverLeavesAHalfUpdatedPair(t *testing.T) {
	companion := withCompanion(t)
	t.Run("moving the old one aside", func(t *testing.T) { halfUpdatedPair(t, companion) })
	t.Run("renaming over the old one", func(t *testing.T) {
		overRunning(t)
		halfUpdatedPair(t, companion)
	})
}

func halfUpdatedPair(t *testing.T, companion string) {
	dir, install := t.TempDir(), t.TempDir()
	exe, window := filepath.Join(install, binaryName), filepath.Join(install, companion)
	for path, body := range map[string]string{exe: "the old program", window: "the old window"} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stageWithCompanion(t, dir, companion)
	// Where the program's copy would land is taken, so only the program
	// fails to go in.
	if err := os.Mkdir(exe+".new", 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Apply(dir, exe); err == nil {
		t.Fatal("Apply succeeded with the program unable to go in")
	}
	if got, _ := os.ReadFile(exe); string(got) != "the old program" {
		t.Errorf("program = %q, want the old one", got)
	}
	if got, err := os.ReadFile(window); string(got) != "the old window" {
		t.Errorf("window = %q, %v; want the old one put back", got, err)
	}
	if _, ok := Load(dir); !ok {
		t.Error("the update is no longer staged for the next attempt")
	}
}

// holdWhileRenamed has the first file match picks out, among those renamed,
// held open for a tenth of a second from just before its rename, as a virus
// scanner holds a program it has just been shown. It reports whether that
// hold was taken, so a rename that went around it cannot pass unnoticed.
func holdWhileRenamed(t *testing.T, match func(src string) bool) *atomic.Bool {
	t.Helper()
	var took atomic.Bool
	old := rename
	rename = func(src, dst string) error {
		if match(src) && took.CompareAndSwap(false, true) {
			f, err := os.Open(src)
			if err != nil {
				return err
			}
			time.AfterFunc(100*time.Millisecond, func() { f.Close() })
		}
		return old(src, dst)
	}
	t.Cleanup(func() { rename = old })
	return &took
}

// The new program is landed beside the old one and then renamed into place,
// and a scanner holding it at that moment made the rename fail: the update
// was rolled back, with advice to try from an administrator shell that would
// have changed nothing. The rename waits the hold out.
func TestApplyWaitsOutAMomentsHoldOnTheNewProgram(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses to rename a file that is open")
	}
	// Apply resolves the program's path before landing the new one beside it,
	// and on Windows that spells out a temporary directory given by its short
	// name, as CI's runners give theirs. The hold is looked for under the name
	// Apply will use, or it is never taken there.
	install, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exe := filepath.Join(install, binaryName)
	if err := os.WriteFile(exe, []byte("the old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(dir, "staging", binaryName)
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("the new program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := recordAt(dir, &Pending{Version: "v9.9.9", Binary: staged}); err != nil {
		t.Fatal(err)
	}

	// The hold is taken in the hook itself, before the rename it wraps runs,
	// so it is always in place when the rename comes.
	took := holdWhileRenamed(t, func(src string) bool { return src == exe+".new" })
	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply with the new program held open for a moment: %v", err)
	}
	if !took.Load() {
		t.Fatal("the new program was never renamed into place")
	}
	if got, _ := os.ReadFile(exe); string(got) != "the new program" {
		t.Errorf("installed binary = %q, want the new program", got)
	}
}

func TestApplyLeavesTheProgramInPlaceWhenNothingIsStaged(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, binaryName)
	if err := os.WriteFile(exe, []byte("the old program"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Apply(t.TempDir(), exe); err == nil {
		t.Fatal("Apply reported success with nothing staged")
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "the old program" {
		t.Errorf("installed binary = %q; a failed Apply must not disturb it", got)
	}
}

func TestLoadIgnoresARecordWhoseDownloadHasGone(t *testing.T) {
	dir := t.TempDir()
	if err := recordAt(dir, &Pending{Version: "v9.9.9", Binary: filepath.Join(dir, "staging", binaryName)}); err != nil {
		t.Fatal(err)
	}
	if _, ok := Load(dir); ok {
		t.Error("an update whose binary is missing was reported as ready to apply")
	}
}

// A rate limit is GitHub saying "not now", and the message has to say that
// rather than a bare 403 that reads as a broken release.
func TestGetExplainsARateLimit(t *testing.T) {
	reset := time.Now().Add(20 * time.Minute)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(reset.Unix()))
		http.Error(w, "rate limit exceeded", http.StatusForbidden)
	}))
	defer srv.Close()

	_, err := get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("get succeeded against a rate limit")
	}
	if msg := err.Error(); !strings.Contains(msg, "try again after "+reset.Format("15:04")) || strings.Contains(msg, "403") {
		t.Errorf("err = %q, want it to say when to try again rather than quote the status", msg)
	}
}

func TestNewerIgnoresAnUntaggedLocalBuild(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Release{Version: "v9.9.9"})
	}))
	defer srv.Close()

	rel := fetchRelease(t, srv.URL)
	if Newer(rel.Version, "dev") {
		t.Error("a published release was treated as newer than an untagged local build")
	}
}

// Two releases staged at once leave a record that names the release whose
// binary is in the staging folder, not one release's record over the other's
// binary.
func TestConcurrentStagesLeaveARecordThatMatchesTheBinary(t *testing.T) {
	nameA, archA := buildArchive(t, "program A")
	hA := sha256.Sum256(archA)
	srvA := releaseServer(t, nameA, archA, hex.EncodeToString(hA[:]))
	nameB, archB := buildArchive(t, "program B")
	hB := sha256.Sum256(archB)
	srvB := releaseServer(t, nameB, archB, hex.EncodeToString(hB[:]))

	dir := t.TempDir()
	for i := 0; i < 10; i++ {
		relA := fetchRelease(t, srvA.URL+"/release")
		relB := fetchRelease(t, srvB.URL+"/release")
		relA.Notes, relB.Notes = "A", "B"
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := Stage(context.Background(), relA, dir); err != nil {
				t.Errorf("Stage: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := Stage(context.Background(), relB, dir); err != nil {
				t.Errorf("Stage: %v", err)
			}
		}()
		wg.Wait()

		p, ok := Load(dir)
		if !ok {
			t.Fatal("nothing staged")
		}
		got, err := os.ReadFile(p.Binary)
		if err != nil {
			t.Fatal(err)
		}
		// The notes say whose record it is, and so whose binary it must be
		// beside.
		if (p.Notes == "A") != (string(got) == "program A") {
			t.Fatalf("record has notes %q but the staged binary is %q", p.Notes, got)
		}
	}
}

// overRunning has the updater rename straight over a running program, as it
// does everywhere but Windows, for the test.
func overRunning(t *testing.T) {
	t.Helper()
	old := renamesOverRunning
	renamesOverRunning = true
	t.Cleanup(func() { renamesOverRunning = old })
}

// checkEachRename runs check before and after every rename the updater makes.
func checkEachRename(t *testing.T, check func(step string)) {
	t.Helper()
	old := rename
	rename = func(src, dst string) error {
		check("before renaming " + filepath.Base(src))
		err := old(src, dst)
		check("after renaming " + filepath.Base(src))
		return err
	}
	t.Cleanup(func() { rename = old })
}

// Where a rename can replace a running program, the program's name and the
// window's always hold one whole program: a crash or a power cut at any
// moment of an update leaves the old one or the new one, never nothing to
// start.
func TestApplyNeverLeavesTheProgramsNameEmpty(t *testing.T) {
	companion := withCompanion(t)
	overRunning(t)
	dir, install := t.TempDir(), t.TempDir()
	exe, window := filepath.Join(install, binaryName), filepath.Join(install, companion)
	for path, body := range map[string]string{exe: "the old program", window: "the old window"} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stageWithCompanion(t, dir, companion)
	checkEachRename(t, func(step string) {
		for _, p := range []string{exe, window} {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s was not there %s", filepath.Base(p), step)
			}
		}
	})

	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for path, want := range map[string]string{exe: "the new program", window: "the new window"} {
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("%s = %q, want %q", filepath.Base(path), got, want)
		}
	}
	Sweep(exe)
	if left, _ := filepath.Glob(filepath.Join(install, "*.old*")); len(left) > 0 {
		t.Errorf("Sweep left %v", left)
	}
}

// An update stopped by a crash between moving the old program aside and the
// new one in, as only Windows does it, leaves nothing under the program's
// name. The next start of the other program, the host for the app or the
// app for the host, puts the new one in place rather than sweeping it away.
func TestAReplaceStoppedBetweenItsRenamesIsFinished(t *testing.T) {
	oldRenames, oldCompanion, oldBetween := renamesOverRunning, Companion, betweenRenames
	renamesOverRunning, Companion = false, "flockdeck-app"
	t.Cleanup(func() { renamesOverRunning, Companion, betweenRenames = oldRenames, oldCompanion, oldBetween })
	type crash struct{}
	for _, c := range []struct {
		name string
		gone func(dir string) string // the program the crash leaves missing
		fix  func(dir string)        // the next start, which finishes it
	}{
		{"the companion, which the host's next start finishes", func(dir string) string { return filepath.Join(dir, "flockdeck-app") },
			func(dir string) { Sweep(filepath.Join(dir, binaryName)) }},
		{"the host, which the app's next start finishes", func(dir string) string { return filepath.Join(dir, binaryName) },
			func(dir string) {
				if err := Finish(filepath.Join(dir, binaryName)); err != nil {
					t.Fatal(err)
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			target := c.gone(dir)
			if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}
			src := filepath.Join(t.TempDir(), "new")
			if err := os.WriteFile(src, []byte("new"), 0o755); err != nil {
				t.Fatal(err)
			}
			betweenRenames = func() { panic(crash{}) }
			func() {
				defer func() {
					if _, ok := recover().(crash); !ok {
						t.Fatal("the replace did not reach the point between its renames")
					}
				}()
				_, _ = replace(src, target)
			}()
			betweenRenames = func() {}
			if _, err := os.Lstat(target); err == nil {
				t.Fatal("the crash left the program in place: nothing to finish")
			}
			c.fix(dir)
			if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
				t.Errorf("after the next start the program holds %q, %v", got, err)
			}
			if _, err := os.Lstat(target + ".new"); err == nil {
				t.Error("the new program is still beside the name, not in it")
			}
		})
	}
	// With no new one beside it, the old one goes back.
	dir := t.TempDir()
	target := filepath.Join(dir, binaryName)
	if err := os.WriteFile(target+".old", []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Finish(target); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Errorf("with only the old one beside it, the program holds %q", got)
	}
}

// recordAt records p as staged in the update directory dir, as Stage leaves
// it.
func recordAt(dir string, p *Pending) error {
	folder := filepath.Dir(pendingPath(dir))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	return save(folder, p)
}
