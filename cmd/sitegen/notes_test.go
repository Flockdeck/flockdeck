package main

import (
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// testNotes are the notes of two releases, as loadNotes makes them.
func testNotes() []published {
	var out []published
	for _, n := range []struct{ version, day, src string }{
		{"v9.9.9", "2026-12-11", "# Flockdeck v9.9.9\n\nSearch the docs.\n\n## Editor\n\n- Refactor This.\n"},
		{"v9.9.8", "2026-12-01", "# Flockdeck v9.9.8\n\nFaster over the relay.\n"},
	} {
		body, summary, err := renderNotes([]byte(n.src))
		if err != nil {
			panic(err)
		}
		at, _ := time.Parse("2006-01-02", n.day)
		out = append(out, published{Version: n.version, Date: at, Summary: summary, Body: body})
	}
	return out
}

// fakeDates dates each release by a map, and fails for one it has no date for.
type fakeDates map[string]string

func (f fakeDates) Tagged(v string) (time.Time, error) {
	day, ok := f[v]
	if !ok {
		return time.Time{}, errors.New("no tag " + v)
	}
	return time.Parse("2006-01-02", day)
}

func writeNotes(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The notes of every stable release up to the one the site is for are
// listed, newest first by version rather than by name, each dated by its tag,
// without the title the release's heading replaces, and with their own
// headings one level down. A pre-release lists the releases before it.
func TestLoadNotesListsTheReleasesOut(t *testing.T) {
	t.Parallel()
	note := func(v string) string {
		return "# Flockdeck " + v + "\n\nAbout `" + v + "`.\n\n## What changed\n\n- A fix.\n"
	}
	dir := writeNotes(t, map[string]string{
		"v1.0.0.md": note("v1.0.0"), "v1.0.1.md": note("v1.0.1"), "v1.0.2.md": note("v1.0.2"),
		"v1.0.10.md": note("v1.0.10"), "v1.1.0.md": note("v1.1.0"),
		"v1.0.0-rc.1.md": note("rc"), "README.md": "# Notes\n", "notes.txt": "x",
	})
	dates := fakeDates{"v1.0.0": "2026-12-09", "v1.0.1": "2026-12-09", "v1.0.2": "2026-12-10", "v1.0.10": "2026-12-11", "v1.1.0": "2027-01-05"}

	versions := func(ns []published) string {
		var vs []string
		for _, n := range ns {
			vs = append(vs, n.Version)
		}
		return strings.Join(vs, " ")
	}
	got, err := loadNotes(dir, "v1.0.10", dates)
	if err != nil {
		t.Fatal(err)
	}
	if want := "v1.0.10 v1.0.2 v1.0.1 v1.0.0"; versions(got) != want {
		t.Errorf("v1.0.10's site lists %s, want %s", versions(got), want)
	}
	first := got[0]
	if first.Day() != "11 December 2026" || first.ISODay() != "2026-12-11" || first.ID() != "v1-0-10" {
		t.Errorf("v1.0.10 is dated %q (%s) at #%s", first.Day(), first.ISODay(), first.ID())
	}
	if first.Summary != "About v1.0.10." {
		t.Errorf("summary = %q", first.Summary)
	}
	body := string(first.Body)
	if strings.Contains(body, "<h1") || strings.Contains(body, "Flockdeck v1.0.10") {
		t.Errorf("the notes keep their title:\n%s", body)
	}
	if !strings.Contains(body, "<h3>What changed</h3>") || strings.Contains(body, " id=") {
		t.Errorf("the notes' headings are not one level down, without ids:\n%s", body)
	}

	if got, err := loadNotes(dir, "v1.1.0-rc.1", dates); err != nil || versions(got) != "v1.0.10 v1.0.2 v1.0.1 v1.0.0" {
		t.Errorf("a v1.1.0 candidate lists %s (%v), want the releases before it", versions(got), err)
	}
	if _, err := loadNotes(dir, "v1.0.11", dates); err == nil || !strings.Contains(err.Error(), "write v1.0.11.md") {
		t.Errorf("a release with no notes: %v", err)
	}
	delete(dates, "v1.0.1")
	if _, err := loadNotes(dir, "v1.0.10", dates); err == nil {
		t.Error("a release with no tag to date it: no error")
	}
}

// A release is dated by its tag's commit in the repository the notes are in.
func TestGitTagsDateEachRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git := func(env []string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(nil, "init", "-q")
	git([]string{"GIT_COMMITTER_DATE=2026-12-09T14:30:00+01:00", "GIT_AUTHOR_DATE=2026-12-01T00:00:00Z"}, "commit", "-q", "--allow-empty", "-m", "release")
	git(nil, "tag", "v1.0.0")
	at, err := gitTags{dir: dir}.Tagged("v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 9, 13, 30, 0, 0, time.UTC); !at.Equal(want) || at.Location() != time.UTC {
		t.Errorf("v1.0.0 is dated %v, want its commit's %v in UTC", at, want)
	}
	if _, err := (gitTags{dir: dir}).Tagged("v1.0.1"); err == nil || !strings.Contains(err.Error(), "git fetch --tags") {
		t.Errorf("a missing tag: %v", err)
	}
}

// The Releases page lists each release under a heading that links to itself,
// newest first, with its date, its notes and a link to its files, and the
// page, the footer of every page and the install section link it.
func TestReleasesPageListsEachRelease(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	page := pages["releases.html"]
	at := func(s string) int {
		t.Helper()
		i := strings.Index(page, s)
		if i < 0 {
			t.Fatalf("the Releases page has no %s", s)
		}
		return i
	}
	newer, older := at(`<h2 id="v9-9-9"><a class="self" href="#v9-9-9">Flockdeck v9.9.9</a></h2>`), at(`<h2 id="v9-9-8"><a class="self" href="#v9-9-8">Flockdeck v9.9.8</a></h2>`)
	if newer > older {
		t.Error("the older release is listed first")
	}
	at(`<time datetime="2026-12-11">11 December 2026</time>`)
	at(`href="` + defaultRepo + `/releases/tag/v9.9.9"`)
	at(`<h3>Editor</h3>`)
	at(`<a href="#v9-9-8">v9.9.8</a>`)
	at(`<a href="releases.atom">releases feed</a>`)
	if !strings.Contains(page, `<a href="releases.html" aria-current="page">Releases</a>`) {
		t.Error("the footer does not mark the Releases page as the one open")
	}
	for name, p := range pages {
		if !strings.Contains(p, `<link rel="alternate" type="application/atom+xml" title="Flockdeck releases" href="releases.atom">`) {
			t.Errorf("%s does not name the releases feed", name)
		}
	}
	section := installSection(t, pages["index.html"])
	if strings.Count(section, `href="releases.html"`) != 2 {
		t.Error("the install section does not link the Releases page beside the current release and beside every release's files")
	}
}

// The feed is Atom: one entry for each release, newest first, each with its
// notes in full and its place on the Releases page, and the feed is as new as
// the newest release.
func TestReleasesFeed(t *testing.T) {
	t.Parallel()
	dir, _ := generate(t)
	body, err := os.ReadFile(filepath.Join(dir, "releases.atom"))
	if err != nil {
		t.Fatal(err)
	}
	var feed atomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		t.Fatalf("the feed is not XML: %v\n%s", err, body)
	}
	if feed.XMLName.Space != "http://www.w3.org/2005/Atom" || feed.ID != defaultURL+"/releases.html" || feed.Updated != "2026-12-11T00:00:00Z" {
		t.Errorf("feed = %s %q updated %q", feed.XMLName.Space, feed.ID, feed.Updated)
	}
	if len(feed.Links) != 2 || feed.Links[0].Href != defaultURL+"/releases.atom" || feed.Links[0].Rel != "self" {
		t.Errorf("links = %+v", feed.Links)
	}
	if len(feed.Entries) != 2 {
		t.Fatalf("the feed has %d entries, want 2", len(feed.Entries))
	}
	e := feed.Entries[0]
	if e.Title != "Flockdeck v9.9.9" || e.ID != defaultURL+"/releases.html#v9-9-9" || e.Link.Href != e.ID || e.Published != "2026-12-11T00:00:00Z" {
		t.Errorf("the first entry is %+v", e)
	}
	if e.Content.Type != "html" || !strings.Contains(e.Content.Body, "<h3>Editor</h3>") || e.Summary != "Search the docs." {
		t.Errorf("the first entry's notes: %+v", e)
	}
	if !regexp.MustCompile(`&lt;h3&gt;Editor&lt;/h3&gt;`).Match(body) {
		t.Error("the notes are not escaped into the feed as HTML text")
	}
	again, err := releasesFeed(defaultURL, testNotes())
	if err != nil || string(again) != string(body) {
		t.Error("the same notes made a different feed")
	}
}

// Notes with a section of caveats, or a word about what came before 1.0,
// stop the build, and a measurement such as 0.5 s does not.
func TestNotesThatAreNotFitToPublishStopTheBuild(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"# Flockdeck v1.0.0\n\nNew.\n\n## Not tested\n\nInstalls on macOS.\n",
		"# Flockdeck v1.0.0\n\nNew.\n\n### Known issues\n\n- One.\n",
		"# Flockdeck v1.0.0\n\nAn update from v0.9.\n",
		"# Flockdeck v1.0.0\n\nAn update from 0.9.2.\n",
		"# Flockdeck v1.0.0\n\nAn update from Flockdeck 0.9.\n",
		"# Flockdeck v1.0.0\n\nAs the earlier Flockdeck did.\n",
		"# Flockdeck v1.0.0\n\nThe old app's folder is read.\n",
		"# Flockdeck v1.0.0\n\nSupport for the app before Flockdeck 1.0 is gone.\n",
	} {
		dir := writeNotes(t, map[string]string{"v1.0.0.md": bad})
		if _, err := loadNotes(dir, "v1.0.0", fakeDates{"v1.0.0": "2026-12-09"}); err == nil {
			t.Errorf("these notes were published:\n%s", bad)
		}
	}
	good := "# Flockdeck v1.0.0\n\nChanges show 0.5 s after opening instead of 2.2 s. Settings says what was tested.\n"
	if err := fitToPublish([]byte(good)); err != nil {
		t.Errorf("a measurement stopped the build: %v", err)
	}
}

// Every release's notes in docs/releases are fit for the Releases page.
func TestReleaseNotesAreFitToPublish(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "docs", "releases")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if !notesFile.MatchString(e.Name()) {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := fitToPublish(src); err != nil {
			t.Errorf("%s: %v", e.Name(), err)
		}
		n++
	}
	if n == 0 {
		t.Error("no release notes were checked")
	}
}

// A version with a tag but no notes, as v1.0.4 was, is left out, and the
// releases either side of it are listed.
func TestATagWithNoNotesIsNotListed(t *testing.T) {
	t.Parallel()
	dir := writeNotes(t, map[string]string{
		"v1.0.3.md": "# Flockdeck v1.0.3\n\nBilling.\n",
		"v1.0.5.md": "# Flockdeck v1.0.5\n\nEditing.\n",
	})
	dates := fakeDates{"v1.0.3": "2026-12-10", "v1.0.4": "2026-12-10", "v1.0.5": "2026-12-10"}
	got, err := loadNotes(dir, "v1.0.5", dates)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Version != "v1.0.5" || got[1].Version != "v1.0.3" {
		t.Errorf("listed %+v, want v1.0.5 then v1.0.3", got)
	}
}
