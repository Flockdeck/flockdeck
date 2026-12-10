package claude

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
)

var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
}

func (m *Manager) attachments() string { return filepath.Join(m.o.StateDir, "attachments") }

// projectAttachments is where a project's uploads go, one folder per upload.
// A session is given only its own project's folder. Folders made before there
// was one per project sit straight under attachments(), named by 16 hex
// digits, so the "p-" prefix keeps the two apart.
func (m *Manager) projectAttachments(projectID string) string {
	return filepath.Join(m.attachments(), "p-"+projectID)
}

// imagePath chooses where an upload will be: a new folder of the host's, so a
// client's name for the file can neither escape nor overwrite.
func (m *Manager) imagePath(p proto.AttachImageParams) (string, error) {
	if p.Size <= 0 || p.Size > proto.MaxImageSize {
		return "", api.Errorf(proto.CodeTooLarge, "an image is at most %d MB", proto.MaxImageSize>>20)
	}
	ext := strings.ToLower(filepath.Ext(p.Name))
	if imageTypes[ext] == "" {
		return "", api.Errorf(proto.CodeInvalid, "attach a PNG, JPEG, GIF or WebP image")
	}
	if !validID(p.ProjectID) {
		return "", api.Errorf(proto.CodeInvalid, "that is not a project")
	}
	if _, err := m.o.Projects.Get(p.ProjectID); err != nil {
		return "", err
	}
	base := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, strings.TrimSuffix(p.Name, filepath.Ext(p.Name)))
	base = base[:min(len(base), 40)]
	return filepath.Join(m.projectAttachments(p.ProjectID), id.New(8), "image-"+base+ext), nil
}

// isAttachment says whether path is an upload a session of the project may be
// given: one in the project's folder, or one from before there were folders
// per project.
func (m *Manager) isAttachment(projectID, path string) bool {
	if path != filepath.Clean(path) {
		return false
	}
	ok := false
	if validID(projectID) {
		rel, err := filepath.Rel(m.projectAttachments(projectID), path)
		ok = err == nil && filepath.IsLocal(rel) && len(strings.Split(rel, string(filepath.Separator))) == 2
	}
	if !ok {
		rel, err := filepath.Rel(m.attachments(), path)
		parts := strings.Split(rel, string(filepath.Separator))
		ok = err == nil && filepath.IsLocal(rel) && len(parts) == 2 && !strings.HasPrefix(parts[0], "p-")
	}
	if !ok {
		return false
	}
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular()
}

// keepAttachments is how long an upload is kept.
const keepAttachments = 30 * 24 * time.Hour

// sweepAttachments deletes the upload folders last changed more than
// keepAttachments ago. It runs as the host starts, when no session is running
// to name one. Claude keeps an image in its transcript once it has read it, so
// a resumed conversation does not need the file.
func (m *Manager) sweepAttachments(now time.Time) {
	var uploads []string
	top, _ := os.ReadDir(m.attachments())
	for _, e := range top {
		dir := filepath.Join(m.attachments(), e.Name())
		if !e.IsDir() {
			continue
		}
		if !strings.HasPrefix(e.Name(), "p-") {
			uploads = append(uploads, dir) // from before folders per project
			continue
		}
		inner, _ := os.ReadDir(dir)
		for _, u := range inner {
			if u.IsDir() {
				uploads = append(uploads, filepath.Join(dir, u.Name()))
			}
		}
	}
	for _, dir := range uploads {
		if now.Sub(lastChange(dir)) <= keepAttachments {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			m.o.Log.Printf("claude: removing an old upload: %v", err)
		}
	}
}

// lastChange is the newest time of a folder and the files in it.
func lastChange(dir string) time.Time {
	var t time.Time
	if fi, err := os.Stat(dir); err == nil {
		t = fi.ModTime()
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if fi, err := f.Info(); err == nil && fi.ModTime().After(t) {
			t = fi.ModTime()
		}
	}
	return t
}

func saveImage(r io.Reader, path string, size int64) error {
	data, err := files.Receive(r, size)
	if err != nil {
		return err
	}
	kind := http.DetectContentType(data)
	if kind != imageTypes[filepath.Ext(path)] {
		return api.Errorf(proto.CodeInvalid, "that file is not the image its name says")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
