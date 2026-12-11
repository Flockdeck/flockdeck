package claude

import (
	"context"
	"io"
	"path/filepath"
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
	m.sweep(checkout, time.Now())
	path, err = attach.Path(checkout, p.Name, p.Size)
	return checkout, path, err
}

// isAttachment says whether path is an upload a session started in target
// may be given: one of target's or of the project's own checkout.
func (m *Manager) isAttachment(projectID, target, path string) bool {
	home, err := m.home(projectID)
	return err == nil && (attach.Is(home, path) || attach.Is(target, path))
}

func (m *Manager) sweep(checkout string, now time.Time) {
	if err := attach.Sweep(context.Background(), checkout, now, vcs.TrackedUnder); err != nil {
		m.o.Log.Printf("claude: removing an old upload: %v", err)
	}
}

// sweepAttachments deletes old uploads in the checkouts of the sessions as
// the host starts. Uploads went in the state directory before they went in
// checkouts, one folder per project; those go as they reach the same age, and
// the folders once empty.
func (m *Manager) sweepAttachments(now time.Time) {
	old := filepath.Join(m.o.StateDir, "attachments")
	projects, _ := filepath.Glob(filepath.Join(old, "p-*"))
	for _, dir := range append(projects, old) {
		if err := attach.SweepFolder(dir, now); err != nil {
			m.o.Log.Printf("claude: removing an old upload: %v", err)
		}
	}
	seen := map[string]bool{}
	for _, s := range m.sessions {
		if !seen[s.Checkout] && s.Checkout != "" {
			seen[s.Checkout] = true
			m.sweep(s.Checkout, now)
		}
	}
}

func saveImage(r io.Reader, checkout, path string, size int64) error {
	data, err := files.Receive(r, size)
	if err != nil {
		return err
	}
	return attach.Save(checkout, path, data)
}
