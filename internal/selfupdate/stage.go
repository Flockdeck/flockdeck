package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/internal/store"
)

// commitMu keeps two stagings in this process from swapping the staging
// folder at once: each moves the one there aside before putting its own in.
// Downloads still run side by side, and the later swap wins, whole.
var commitMu sync.Mutex

// Stage downloads the release, checks it and unpacks the binary under dir,
// with the Companion beside it when the release has one. Nothing installed
// changes until Apply.
//
// A release read from the site is downloaded from there, and from GitHub when
// that fails for any reason, the reason logged. Either way the archive has to
// match the SHA-256 the release's signed manifest gave for it.
func Stage(ctx context.Context, rel *Release, dir string) (*Pending, error) {
	p, err := stage(ctx, rel, dir)
	if err == nil || rel.mirror == nil || ctx.Err() != nil || errors.Is(err, ErrNoAsset) {
		return p, err
	}
	fellBack("could not download "+rel.Version+" from "+siteHost(), err)
	return stage(ctx, rel.mirror, dir)
}

// stage is Stage from the one place rel says.
//
// The download is hashed as it is written rather than read back afterwards, so
// a file that does not match is never on disk in a state anything could mistake
// for finished, and a truncated transfer fails here rather than at the swap.
func stage(ctx context.Context, rel *Release, dir string) (*Pending, error) {
	asset, ok := rel.assetFor(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return nil, ErrNoAsset
	}
	sumsAsset, ok := rel.checksums()
	if !ok {
		return nil, errors.New("release has no checksums.txt to check the download against")
	}

	want, err := rel.fetchSum(ctx, sumsAsset.URL, asset.Name)
	if err != nil {
		return nil, err
	}

	// The release is fetched beside whatever is staged already, not over it.
	// There is one when a newer release comes out before the last was
	// applied, and clearing it first meant a download that failed, or did
	// not match, left nothing to apply while the top bar went on offering
	// it.
	//
	// Each download has a work directory of its own. Two can be under way at
	// once (`flockdeck update` run while the application's own check is
	// downloading), and with one fixed name each began by clearing it: the
	// other's half-written archive went, and that one then failed to unpack
	// it, or on Windows the clearing itself failed on the file held open. What
	// an interrupted attempt left is cleared once nothing can still be writing
	// it.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	sweepWork(dir)
	work, err := os.MkdirTemp(dir, "staging.new-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work) // nothing left once it has become the staging

	archive := filepath.Join(work, asset.Name)
	if err := download(ctx, asset.URL, archive, want, asset.Size); err != nil {
		return nil, err
	}
	files, err := unpackRelease(archive, work)
	if err != nil {
		return nil, err
	}
	// The archive is taken out so it does not travel into the staging folder
	// with the binary. It has been checked and unpacked already, so a failure
	// here (on Windows, a virus scanner still holding the file) must not undo
	// that; at worst the archive is staged beside the binary and goes with it
	// the next time the staging is replaced or discarded.
	_ = os.Remove(archive)

	// The record goes in the download's own folder, so the one rename that
	// puts the download in place puts it there too. Written after that
	// rename, a host stopped between the two, killed or by a power cut, left
	// the record before naming this download's program: the next exit
	// installed one release while the top bar had offered another, a
	// rollback one way or an update the other.
	staging := filepath.Join(dir, "staging")
	p := &Pending{
		Version: rel.Version,
		Binary:  filepath.Join(staging, files.binary),
		Notes:   rel.Notes,
		URL:     rel.URL,
		Staged:  time.Now().UTC(),
	}
	if files.companion != "" {
		p.Companion = filepath.Join(staging, files.companion)
	}
	if files.bundle != "" {
		p.Bundle = filepath.Join(staging, files.bundle)
	}
	if err := save(work, p); err != nil {
		return nil, err
	}

	commitMu.Lock()
	defer commitMu.Unlock()
	if err := swapStaging(dir, work, staging); err != nil {
		return nil, err
	}
	return p, nil
}

// unpacked is where unpackRelease put each part of a release, relative to
// the folder it was given: the binary, the Companion ("" for none) and an app
// bundle's Contents ("" for none).
type unpacked struct{ binary, companion, bundle string }

// unpackRelease unpacks what an update needs from the archive into work. A
// macOS release holds an app bundle, whose whole Contents folder is unpacked,
// and the binary and Companion are the ones inside it, for an installation
// with the programs in a folder of their own. Any other release holds the
// programs at its top.
func unpackRelease(archive, work string) (unpacked, error) {
	var missing notInArchive
	switch err := unpackContents(archive, filepath.Join(work, "Contents")); {
	case err == nil:
		return bundled(work)
	case !errors.As(err, &missing):
		return unpacked{}, err
	}
	u := unpacked{binary: binaryName}
	if err := unpack(archive, filepath.Join(work, binaryName), binaryName); err != nil {
		return unpacked{}, err
	}
	if Companion != "" {
		switch err := unpack(archive, filepath.Join(work, Companion), Companion); {
		case err == nil:
			u.companion = Companion
		case !errors.As(err, &missing):
			return unpacked{}, err
		}
	}
	return u, nil
}

// bundled is unpacked for a bundle whose Contents is under work.
func bundled(work string) (unpacked, error) {
	macOS := filepath.Join("Contents", "MacOS")
	u := unpacked{binary: filepath.Join(macOS, binaryName), bundle: "Contents"}
	if _, err := os.Stat(filepath.Join(work, u.binary)); err != nil {
		return unpacked{}, notInArchive{binaryName}
	}
	if Companion != "" {
		if _, err := os.Stat(filepath.Join(work, macOS, Companion)); err == nil {
			u.companion = filepath.Join(macOS, Companion)
		}
	}
	return u, nil
}

// rename is how the updater renames what it stages and what it puts in place:
// through store.RenameWithRetry, which on Windows waits out a moment's hold on
// the file (most often a virus scanner opening a program just written). A
// variable so a test can have a rename fail, or be held.
var rename = store.RenameWithRetry

// swapStaging puts work, a finished download, at staging in place of whatever
// is staged there already.
//
// What is staged is moved aside rather than removed first, and put back if the
// new download cannot be put in its place. Removing it first meant a rename
// that then failed (on Windows, a virus scanner still holding the new program
// it had just been shown) left nothing staged while the top bar went on
// offering the update, and the restart it asked for found nothing to apply.
// The renames are retried for as long as store.RenameWithRetry waits out such
// a hold, which is gone in moments.
//
// The previous download goes into a directory of its own, made now, so that
// sweepWork, which clears those by age, never takes one that is still to be
// put back.
func swapStaging(dir, work, staging string) error {
	if _, err := os.Lstat(staging); errors.Is(err, os.ErrNotExist) {
		return rename(work, staging)
	}
	aside, err := os.MkdirTemp(dir, "staging.old-")
	if err != nil {
		return err
	}
	previous := filepath.Join(aside, "staging")
	if err := rename(staging, previous); err != nil {
		os.RemoveAll(aside)
		return fmt.Errorf("move the update staged before aside: %w", err)
	}
	if err := rename(work, staging); err != nil {
		if rerr := rename(previous, staging); rerr != nil {
			// The previous download is left where it is, for sweepWork:
			// removing it would take the last copy of it.
			return fmt.Errorf("put the download in place: %w; the update staged before could not be put back either: %v", err, rerr)
		}
		os.RemoveAll(aside)
		return fmt.Errorf("put the download in place: %w", err)
	}
	os.RemoveAll(aside)
	return nil
}

// abandonedWork is how old a download's work directory has to be before it is
// taken for one an interrupted attempt left behind. The archive is created
// once the answer arrives, and its download is given up on requestLimit after
// it was asked for; the unpacking that follows writes into the directory again
// within seconds. So nothing older than requestLimit and a minute more is
// still being written, and sweepWork, which clears what is older, never takes
// the work of a download under way, including another process's.
const abandonedWork = requestLimit + time.Minute

// sweepWork clears the work directories interrupted downloads left in dir: the
// one name every download used before each had its own, and the ones since,
// and the previous downloads swapStaging moved aside and could not remove.
func sweepWork(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "staging.new") && !strings.HasPrefix(e.Name(), "staging.old-") {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > abandonedWork {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// fetchSum reads checksums.txt and returns the hash recorded for one file.
//
// For a release from the site, checksums.txt has to carry the release key's
// signature, and the hash it gives has to be the one the signed manifest
// gave; from GitHub's mirror of that release, only the second. A release read
// from GitHub's API has no manifest, so its checksums.txt has to carry the
// release key's signature, checksums.txt.sig, published beside it on GitHub.
//
// That release used to be taken as it was. Latest goes to GitHub whenever the
// site fails, which anybody between a copy and the site can arrange, so the
// release key vouched for nothing against whoever could also publish on
// GitHub. Only a build without a release key, which trusts nothing from the
// site either, still takes GitHub's checksums.txt as it is. Every release it
// could move to is newer than the build itself, and is published by the
// workflow that uploads the signature to GitHub too, so nothing is lost by
// requiring it of every release rather than only of the later ones.
func (r *Release) fetchSum(ctx context.Context, url, name string) (string, error) {
	sigURL, from := r.sumsSig, siteHost()
	keys := TrustedKeys()
	if sigURL == "" && r.sums == nil && len(keys) > 0 {
		from = "GitHub"
		a, ok := r.asset(sumsName + sigExt)
		if !ok {
			return "", signatureError{sumsName, from, fmt.Errorf("release %s carries no %s", r.Version, sumsName+sigExt)}
		}
		// The signature covers checksums.txt alone, which names each archive
		// with its version (assetFor gives the contract). An archive of
		// another version would let an older signed release, one with a
		// known flaw, be republished under a newer tag and installed as an
		// update to the release that fixed it.
		if !strings.HasPrefix(name, "flockdeck_"+r.Version+"_") {
			return "", mismatchError{fmt.Sprintf("GitHub's release %s carries %s, which is not an archive of %s", r.Version, name, r.Version)}
		}
		sigURL = a.URL
	}
	body, err := fetchSmall(ctx, url, 1<<20)
	if err != nil {
		return "", err
	}
	if sigURL != "" {
		sig, err := fetchSmall(ctx, sigURL, 1<<10)
		if err != nil {
			return "", err
		}
		if err := VerifyAny(keys, body, sig); err != nil {
			return "", signatureError{sumsName, from, err}
		}
	}
	sum, err := sumIn(body, name)
	if err != nil {
		return "", err
	}
	if signed, ok := r.sums[name]; ok && signed != sum {
		return "", mismatchError{fmt.Sprintf("checksums.txt gives %s a SHA-256 other than the signed manifest does", name)}
	}
	return sum, nil
}

// sumIn returns the hash checksums.txt records for one file.
func sumIn(body []byte, name string) (string, error) {
	for _, line := range strings.Split(string(body), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[1] == name {
			// Anything but a SHA-256 can only fail the comparison, and failing
			// it used to panic on the way to saying so: the message quotes a
			// prefix of each hash. That was in the background watcher, where a
			// panic takes the application and every agent in it down.
			sum := strings.ToLower(f[0])
			if _, err := hex.DecodeString(sum); err != nil || len(sum) != 2*sha256.Size {
				return "", fmt.Errorf("checksums.txt lists %s without a SHA-256", name)
			}
			return sum, nil
		}
	}
	return "", fmt.Errorf("checksums.txt does not list %s", name)
}

// download writes url to dest and checks it against want, the SHA-256 it has
// to have, and size, the bytes the release gives for it, or 0 for a release
// that does not say.
//
// Nothing past size is read. The hash can only be checked once the body has
// ended, so a body that never ended (from a CDN serving something other than
// the release) was written to disk for as long as requestLimit allowed, on
// every check. The size is signed in the site's manifest, so one byte more is
// already enough to know the download is not the release.
func download(ctx context.Context, url, dest, want string, size int64) error {
	resp, err := get(ctx, url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	var body io.Reader = resp.Body
	if size > 0 {
		body = io.LimitReader(resp.Body, size+1)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dest)
		return err
	}
	if size > 0 && n > size {
		os.Remove(dest)
		return mismatchError{fmt.Sprintf("download is larger than the %d bytes published for it", size)}
	}

	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(dest)
		return mismatchError{fmt.Sprintf("download does not match its published checksum (got %s, want %s)", got[:12], want[:12])}
	}
	return nil
}

// pendingPath is the record of what is staged in the update directory dir. It
// is inside the staging folder, which it describes, so the two are put in
// place, and taken away, together.
func pendingPath(dir string) string { return recordIn(filepath.Join(dir, "staging")) }

// recordIn is the record a download's folder holds of itself.
func recordIn(folder string) string { return filepath.Join(folder, "pending.json") }

// save records in folder, a download's own, what it holds.
func save(folder string, p *Pending) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(recordIn(folder), data)
}

// Load returns the update waiting to be applied, if there is one.
//
// A record whose binary has gone is not an update: the file can be cleared out
// from under us by anything that tidies temporary directories, and reporting an
// update that could not possibly be applied would put a badge in the interface
// that a restart would never clear.
func Load(dir string) (*Pending, bool) {
	data, err := os.ReadFile(pendingPath(dir))
	if err != nil {
		return nil, false
	}
	var p Pending
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, false
	}
	if p.Version == "" || p.Binary == "" {
		return nil, false
	}
	if _, err := os.Stat(p.Binary); err != nil {
		return nil, false
	}
	return &p, true
}

// Discard forgets a staged update and removes what it downloaded.
func Discard(dir string) {
	os.Remove(pendingPath(dir))
	os.RemoveAll(filepath.Join(dir, "staging"))
}
