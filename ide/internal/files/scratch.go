package files

// Scratch files: a project's notes and snippets, kept by the host in its own
// data directory rather than in a checkout, so that they survive restarts and
// never show up in git.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// scratchFolder is the folder of the state directory that holds each
// project's scratch files, in a folder named by the project's id.
const scratchFolder = "scratch"

// scratchDir is where project id's scratch files are, or false for an id
// that could name another folder.
func (p *Projects) scratchDir(id string) (string, bool) {
	if id == "" || !filepath.IsLocal(id) || strings.ContainsAny(id, `/\.:`) {
		return "", false
	}
	return filepath.Join(filepath.Dir(p.path), scratchFolder, id), true
}

// Folder is the directory a client's CheckoutParams name for its files: one
// Checkout allows, or with proto.ScratchCheckout the project's scratch
// folder, made when first asked for. Paths in it are checked as in a
// checkout.
func (p *Projects) Folder(c proto.CheckoutParams) (string, error) {
	if c.Checkout != proto.ScratchCheckout {
		return p.Checkout(c)
	}
	if c.Repo != "" {
		return "", api.Errorf(proto.CodeInvalid, "scratch files belong to the project, not a repository")
	}
	if _, err := p.Get(c.ProjectID); err != nil {
		return "", err
	}
	dir, ok := p.scratchDir(c.ProjectID)
	if !ok {
		return "", api.Errorf(proto.CodeInvalid, "that is not a project id")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", api.Errorf(proto.CodeUnavailable, "the scratch folder cannot be made: %v", err)
	}
	return dir, nil
}

// errScratchWatch refuses a Watch device the scratch files, which are an
// Owner's notes.
var errScratchWatch = api.Errorf(proto.CodeForbidden, "this device can only watch, and cannot read scratch files")

// MayOpen refuses a Watch device the scratch checkout, for the methods that
// take one without reading a file through MayRead.
func MayOpen(c *api.Conn, q proto.CheckoutParams) error {
	if q.Checkout == proto.ScratchCheckout && c.Role() != proto.RoleOwner {
		return errScratchWatch
	}
	return nil
}

// folderFor is Folder for a request from c, which MayOpen allows.
func (p *Projects) folderFor(c *api.Conn, q proto.CheckoutParams) (string, error) {
	if err := MayOpen(c, q); err != nil {
		return "", err
	}
	return p.Folder(q)
}

// inScratch reports whether path is the state directory's scratch folder or
// inside it, however it is reached. A project rooted above the state
// directory holds the folder as plain files.
func inScratch(path string) bool {
	scratch, ok := scratchFolderInfo()
	if !ok {
		return false
	}
	at, ok := resolve(path)
	return !ok || under(at, scratch)
}

// scratchFolderInfo is the state directory's scratch folder, if it has one.
func scratchFolderInfo() (os.FileInfo, bool) {
	dir := protected.Load()
	if dir == nil {
		return nil, false
	}
	fi, err := os.Stat(filepath.Join(*dir, scratchFolder))
	return fi, err == nil
}

// dropScratch removes the scratch files of a project that is no longer kept.
func (p *Projects) dropScratch(id string) {
	if dir, ok := p.scratchDir(id); ok {
		_ = os.RemoveAll(dir)
	}
}
