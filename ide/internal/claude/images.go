package claude

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/attach"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/proto"
)

// home is the project's own checkout, where an image attached before a
// session starts goes.
func (m *Manager) home(projectID string) (string, error) {
	if !validID(projectID) {
		return "", api.Errorf(proto.CodeInvalid, "that is not a project")
	}
	if _, err := m.o.Projects.Get(projectID); err != nil {
		return "", err
	}
	return m.o.Projects.Checkout(proto.CheckoutParams{ProjectID: projectID})
}

// uploadCheckout is the checkout an upload goes in: the session's, or before
// it starts the project's own.
func (m *Manager) uploadCheckout(p proto.AttachImageParams) (string, error) {
	home, err := m.home(p.ProjectID)
	if err != nil || p.SessionID == "" {
		return home, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(p.SessionID)
	if err != nil {
		return "", err
	}
	if s.ProjectID != p.ProjectID {
		return "", api.Errorf(proto.CodeInvalid, "that session is in another project")
	}
	return s.Checkout, nil
}

// imagePath chooses where an upload will be and in which checkout. Old
// uploads of that checkout are deleted first.
func (m *Manager) imagePath(p proto.AttachImageParams) (checkout, path string, err error) {
	if err := attach.Check(p.Name, p.Size); err != nil {
		return "", "", err
	}
	if checkout, err = m.uploadCheckout(p); err != nil {
		return "", "", err
	}
	m.sweep(context.Background(), checkout, m.clock())
	path, err = attach.Path(checkout, p.Name, p.Size)
	return checkout, path, err
}

// isAttachment says whether path is an upload a session started in target
// may be given: one of target's or of the project's own checkout.
func (m *Manager) isAttachment(projectID, target, path string) bool {
	home, err := m.home(projectID)
	return err == nil && (attach.Is(home, path) || attach.Is(target, path))
}

func (m *Manager) sweep(ctx context.Context, checkout string, now time.Time) {
	if err := attach.Sweep(ctx, checkout, now, vcs.TrackedUnder, m.uploadsSeen(checkout)); err != nil && ctx.Err() == nil {
		m.o.Log.Printf("claude: removing an old upload: %v", err)
	}
}

// SweepUploads deletes old uploads in the checkouts of the saved sessions,
// soon after the host starts, until ctx ends. A checkout holding an old upload
// costs a git command, a tenth of a second on Windows, so the host runs this
// once a window has read its first screen. Uploads went in the state directory
// before they went in checkouts, one folder per project; those go as they
// reach the same age, and the folders once empty.
func (m *Manager) SweepUploads(ctx context.Context) {
	now := m.clock()
	old := filepath.Join(m.o.StateDir, "attachments")
	projects, _ := filepath.Glob(filepath.Join(old, "p-*"))
	for _, dir := range append(projects, old) {
		if err := attach.SweepFolder(dir, now, m.uploadsSeen(dir)); err != nil {
			m.o.Log.Printf("claude: removing an old upload: %v", err)
		}
	}
	for _, checkout := range m.checkouts() {
		if ctx.Err() != nil {
			return
		}
		m.sweep(ctx, checkout, now)
	}
	m.forgetUploadsSeen(now)
}

// forgetUploadsSeen deletes what earlier sweeps found of checkouts no sweep
// has looked at for as long as an upload is kept: one removed, as a helper's
// worktree is, is never swept again. A sweep writes its file each time it
// finds an old upload, so one still in use is not old; were it deleted, its
// uploads would only take expiry.Confirm longer to go.
func (m *Manager) forgetUploadsSeen(now time.Time) {
	dir := filepath.Dir(m.uploadsSeen("."))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < attach.KeepFor {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			m.o.Log.Printf("claude: removing what a sweep found: %v", err)
		}
	}
}

// uploadsSeen is the file in the state directory that keeps which uploads in
// dir earlier sweeps found old, one for each folder of uploads.
func (m *Manager) uploadsSeen(dir string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(dir)))
	return filepath.Join(m.o.StateDir, "uploads-seen", hex.EncodeToString(sum[:8])+".json")
}

// checkouts lists the checkouts of the sessions, each once.
func (m *Manager) checkouts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, s := range m.sessions {
		if s.Checkout != "" && !slices.Contains(out, s.Checkout) {
			out = append(out, s.Checkout)
		}
	}
	return out
}

func saveImage(r io.Reader, checkout, path string, size int64) error {
	data, err := files.Receive(r, size)
	if err != nil {
		return err
	}
	return attach.Save(checkout, path, data)
}
