package claude

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
}

func (m *Manager) attachments() string { return filepath.Join(m.o.StateDir, "attachments") }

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
	base := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, strings.TrimSuffix(p.Name, filepath.Ext(p.Name)))
	base = base[:min(len(base), 40)]
	return filepath.Join(m.attachments(), randomHex(8), "image-"+base+ext), nil
}

func (m *Manager) isAttachment(path string) bool {
	rel, err := filepath.Rel(m.attachments(), path)
	if err != nil || !filepath.IsLocal(rel) || path != filepath.Clean(path) {
		return false
	}
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular()
}

func saveImage(r io.Reader, path string, size int64) error {
	data, err := files.Receive(r, size)
	if err != nil {
		return err
	}
	kind := http.DetectContentType(data)
	if kind != imageTypes[filepath.Ext(path)] || !slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp"}, kind) {
		return api.Errorf(proto.CodeInvalid, "that file is not the image its name says")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
