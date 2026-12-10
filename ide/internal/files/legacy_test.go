package files

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type legacyProject struct {
	Root     string    `json:"root"`
	LastUsed time.Time `json:"lastUsed"`
	Name     string    `json:"name,omitempty"`
	Archived bool      `json:"archived,omitempty"`
}

// importFixture makes the IDE's directory and the previous app's in one temp
// dir, so the real config is never read.
func importFixture(t *testing.T, old []legacyProject) (ide, oldDir string) {
	t.Helper()
	base := t.TempDir()
	ide, oldDir = filepath.Join(base, "flockdeck-ide"), filepath.Join(base, "flockdeck")
	for _, d := range []string{ide, oldDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if old != nil {
		b, _ := json.Marshal(old)
		if err := os.WriteFile(filepath.Join(oldDir, "projects.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return ide, oldDir
}

func TestImportOldProjects(t *testing.T) {
	a, b, c, archived := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	now := time.Now()
	ide, oldDir := importFixture(t, []legacyProject{
		{Root: a, LastUsed: now.Add(-3 * time.Hour)},
		{Root: b, LastUsed: now.Add(-time.Hour), Name: "Mine"},
		{Root: filepath.Join(a, "gone"), LastUsed: now},
		{Root: archived, LastUsed: now, Archived: true},
		{Root: c, LastUsed: now.Add(-2 * time.Hour)},
		{Root: b, LastUsed: now.Add(-5 * time.Hour)},
		{Root: "relative/path", LastUsed: now},
	})
	before, _ := os.ReadFile(filepath.Join(oldDir, "projects.json"))
	p, err := OpenProjects(ide)
	if err != nil {
		t.Fatal(err)
	}
	if n := p.ImportOld(oldDir); n != 3 {
		t.Fatalf("imported %d", n)
	}
	got := p.List()
	if len(got) != 3 || got[0].Root != a || got[1].Root != c || got[2].Root != b || got[2].Name != "Mine" || got[0].Name != filepath.Base(a) {
		t.Fatalf("%+v", got)
	}
	if p.TakeImported() != 3 || p.TakeImported() != 0 {
		t.Fatal("the count is for the first client only")
	}
	after, _ := os.ReadFile(filepath.Join(oldDir, "projects.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("the old file was changed")
	}
	// Saved, and not done again over what is there now.
	p2, err := OpenProjects(ide)
	if err != nil || len(p2.List()) != 3 || p2.ImportOld(oldDir) != 0 {
		t.Fatal("not kept or done twice", err)
	}
}

func TestImportOldProjectsIsCapped(t *testing.T) {
	var old []legacyProject
	for i := range 15 {
		old = append(old, legacyProject{Root: t.TempDir(), LastUsed: time.Now().Add(-time.Duration(i) * time.Hour)})
	}
	ide, oldDir := importFixture(t, old)
	p, _ := OpenProjects(ide)
	if n := p.ImportOld(oldDir); n != maxImported {
		t.Fatal(n)
	}
	// The ones used most recently, oldest of them first.
	if got := p.List(); got[len(got)-1].Root != old[0].Root || got[0].Root != old[maxImported-1].Root {
		t.Fatalf("%+v", got)
	}
}

func TestImportOldProjectsOnlyWhenTheIDEHasNone(t *testing.T) {
	root := t.TempDir()
	old := []legacyProject{{Root: root, LastUsed: time.Now()}}
	// Used the IDE, then closed every project.
	ide, oldDir := importFixture(t, old)
	p, _ := OpenProjects(ide)
	x, err := p.Open(t.TempDir())
	if err != nil || p.Close(x.ID) != nil {
		t.Fatal(err)
	}
	p, _ = OpenProjects(ide)
	if p.ImportOld(oldDir) != 0 || len(p.List()) != 0 {
		t.Fatal("projects came back after the person closed them")
	}
	// A list of its own.
	ide, oldDir = importFixture(t, old)
	p, _ = OpenProjects(ide)
	if _, err := p.Open(t.TempDir()); err != nil || p.ImportOld(oldDir) != 0 || len(p.List()) != 1 {
		t.Fatal("added to the person's own list")
	}
}

func TestImportOldProjectsSkipsWhatIsNotUsable(t *testing.T) {
	for name, content := range map[string]string{"empty": "", "corrupt": `[{"root": `, "an object": `{"root":"x"}`, "none": `[]`} {
		t.Run(name, func(t *testing.T) {
			ide, oldDir := importFixture(t, nil)
			if err := os.WriteFile(filepath.Join(oldDir, "projects.json"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			p, _ := OpenProjects(ide)
			if p.ImportOld(oldDir) != 0 || len(p.List()) != 0 {
				t.Fatal("imported")
			}
			if _, err := os.Stat(filepath.Join(ide, "config.json")); err == nil {
				t.Fatal("wrote a config for nothing")
			}
		})
	}
	ide, oldDir := importFixture(t, nil) // no file
	p, _ := OpenProjects(ide)
	if p.ImportOld(oldDir) != 0 || p.ImportOld("") != 0 {
		t.Fatal("imported")
	}
}

func TestTheCutoverNoticeIsDueUntilDismissed(t *testing.T) {
	root := t.TempDir()
	for name, c := range map[string]struct {
		projects []legacyProject
		remote   bool
		due      bool
	}{
		"projects":               {projects: []legacyProject{{Root: root, LastUsed: time.Now()}}, due: true},
		"an account only":        {remote: true, due: true},
		"projects that are gone": {projects: []legacyProject{{Root: filepath.Join(root, "gone")}}, due: true},
		"no previous app at all": {due: false},
	} {
		t.Run(name, func(t *testing.T) {
			ide, oldDir := importFixture(t, c.projects)
			if c.remote {
				if err := os.WriteFile(filepath.Join(oldDir, "remote.json"), []byte("{}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			open := func() *Projects {
				p, err := OpenProjects(ide)
				if err != nil {
					t.Fatal(err)
				}
				p.ImportOld(oldDir)
				return p
			}
			if p := open(); p.Cutover() != c.due {
				t.Fatalf("first run: due %v", p.Cutover())
			}
			p := open()
			if p.Cutover() != c.due {
				t.Fatalf("not yet dismissed: due %v", p.Cutover())
			}
			if err := p.DismissCutover(); err != nil {
				t.Fatal(err)
			}
			if p.Cutover() || open().Cutover() {
				t.Error("said again after it was dismissed")
			}
		})
	}
}

// A list that could not be filled the first time is still tried again.
func TestTheCutoverNoticeDoesNotStopALaterImport(t *testing.T) {
	root := filepath.Join(t.TempDir(), "drive")
	ide, oldDir := importFixture(t, []legacyProject{{Root: root, LastUsed: time.Now()}})
	for _, want := range []int{0, 1} {
		if want == 1 {
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		p, err := OpenProjects(ide)
		if err != nil {
			t.Fatal(err)
		}
		if n := p.ImportOld(oldDir); n != want || !p.Cutover() {
			t.Fatalf("imported %d, due %v", n, p.Cutover())
		}
	}
}

// A name with a character a screen hides is not carried over; the folder's
// name is used, as for a name that is too long.
func TestImportOldDropsAHiddenName(t *testing.T) {
	a := t.TempDir()
	ide, oldDir := importFixture(t, []legacyProject{{Root: a, LastUsed: time.Now(), Name: "shop\u202egnp.exe"}})
	p, err := OpenProjects(ide)
	if err != nil {
		t.Fatal(err)
	}
	if n := p.ImportOld(oldDir); n != 1 || p.List()[0].Name != filepath.Base(a) {
		t.Fatalf("imported %d: %+v", n, p.List())
	}
	if _, err := p.Rename(p.List()[0].ID, "shop\u202egnp"); err == nil {
		t.Fatal("a rename to a hidden name was let through")
	}
}
