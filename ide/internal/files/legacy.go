package files

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/store"
)

// maxImported is how many of the previous app's projects are carried over: the
// ones used most recently. The rest stay in its file.
const maxImported = 10

// oldProject is the part of the previous app's projects.json that is read. The
// file is a list of these, newest first.
type oldProject struct {
	Root     string    `json:"root"`
	LastUsed time.Time `json:"lastUsed"`
	Name     string    `json:"name"`
	Archived bool      `json:"archived"`
}

// cutoverFile is beside config.json from the first run on a machine that had
// the previous app: "due" until the notice about it is dismissed. It is a file
// of its own so that config.json is still written only once there is something
// to keep in it.
const (
	cutoverFile = "cutover-notice"
	cutoverDue  = "due"
	cutoverRead = "read"
)

func (p *Projects) cutoverPath() string { return filepath.Join(filepath.Dir(p.path), cutoverFile) }

// noteOldApp keeps that there is something to tell, if the previous app left
// anything in oldDir.
func (p *Projects) noteOldApp(oldDir string) {
	if _, err := os.Stat(p.cutoverPath()); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	for _, name := range []string{"projects.json", "remote.json"} {
		if _, err := os.Stat(filepath.Join(oldDir, name)); err == nil {
			// A notice that cannot be kept is one that is not shown.
			_ = store.WriteAtomic(p.cutoverPath(), []byte(cutoverDue))
			return
		}
	}
}

// Cutover reports whether the notice about the previous app is still due.
func (p *Projects) Cutover() bool {
	b, err := os.ReadFile(p.cutoverPath())
	return err == nil && string(b) == cutoverDue
}

// DismissCutover records that the notice has been read.
func (p *Projects) DismissCutover() error {
	if !p.Cutover() {
		return nil
	}
	return store.WriteAtomic(p.cutoverPath(), []byte(cutoverRead))
}

// ImportOld adds the projects the previous version of the app remembered, once.
// oldDir is that app's state directory. It does nothing unless this list has
// never been saved, so a person who has used the IDE, or closed every project
// in it, is not given them back. Folders that are gone, protected or archived
// are left out, the old file is only read, and a file that is missing, empty or
// damaged imports nothing. It returns how many were added.
func (p *Projects) ImportOld(oldDir string) int {
	if oldDir == "" {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.all["projects"]; ok {
		return 0
	}
	if _, ok := p.all["closedProjects"]; ok {
		return 0
	}
	p.noteOldApp(oldDir)
	b, err := os.ReadFile(filepath.Join(oldDir, "projects.json"))
	if err != nil {
		return 0
	}
	var old []oldProject
	if json.Unmarshal(b, &old) != nil {
		return 0
	}
	slices.SortStableFunc(old, func(a, b oldProject) int { return b.LastUsed.Compare(a.LastUsed) })
	var list []proto.Project
	for _, o := range old {
		if len(list) == maxImported {
			break
		}
		root := filepath.Clean(strings.TrimSpace(o.Root))
		if o.Archived || root == "." || !filepath.IsAbs(root) || Protected(root) {
			continue
		}
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			continue
		}
		if slices.ContainsFunc(list, func(x proto.Project) bool { return sameDir(x.Root, root) }) {
			continue
		}
		var id [8]byte
		if _, err := rand.Read(id[:]); err != nil {
			return 0
		}
		name := strings.TrimSpace(o.Name)
		if name == "" || len(name) > maxProjectName || strings.ContainsAny(name, "\r\n\t") {
			name = filepath.Base(root)
		}
		opened := o.LastUsed
		if opened.IsZero() {
			opened = time.Now()
		}
		list = append(list, proto.Project{ID: hex.EncodeToString(id[:]), Name: name, Root: root, OpenedAt: opened.UTC().Format(time.RFC3339)})
	}
	if len(list) == 0 {
		return 0
	}
	// The list is in the order the projects were first opened.
	slices.Reverse(list)
	if err := p.save(list); err != nil {
		return 0
	}
	p.imported = len(list)
	return len(list)
}

// TakeImported returns how many projects ImportOld added, once: the person is
// told when the first client asks and not again.
func (p *Projects) TakeImported() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := p.imported
	p.imported = 0
	return n
}
