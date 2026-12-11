package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jmwri/flockdeck/internal/brand"
	"github.com/jmwri/flockdeck/internal/siteout"
)

// staticFiles are every file of the site but its pages: the text files, the
// binary ones, and the fingerprinted name each asset is served under, by its
// plain name.
func staticFiles(rel release) (files, binary map[string][]byte, names map[string]string, err error) {
	files = map[string][]byte{}
	css, err := assets.ReadFile("assets/site.css")
	if err != nil {
		return nil, nil, nil, err
	}
	if css, err = brand.WithTokens(siteout.LF(css)); err != nil {
		return nil, nil, nil, fmt.Errorf("site.css: %w", err)
	}
	for name, suffix := range map[string]string{"install.sh": ".tar.gz", "install.ps1": ".zip"} {
		body, err := assets.ReadFile("assets/" + name)
		if err != nil {
			return nil, nil, nil, err
		}
		if files[name], err = bake(name, body, rel, suffix); err != nil {
			return nil, nil, nil, err
		}
	}
	// The images and fonts go with the binary files: every text file is
	// written with LF below, which takes every CR out of an image along with
	// it. A PNG's signature holds one.
	binary = map[string][]byte{}
	branded, err := brand.Assets()
	if err != nil {
		return nil, nil, nil, err
	}
	for _, a := range branded {
		if a.Text {
			files[a.Name] = a.Body
		} else {
			binary[a.Name] = a.Body
		}
	}
	// Every text file is written with LF whatever the working tree had. A
	// Windows checkout hands the assets over with CRLF, which sh takes as part
	// of every command in install.sh; and the site should be the same bytes
	// whichever machine generates it, or regenerating it from another checkout
	// rewrites every line of the site's repository.
	for name, body := range files {
		files[name] = siteout.LF(body)
	}
	// The pictures are served beside the page, not from a folder of their own.
	shots, err := assets.ReadDir("assets/shots")
	if err != nil {
		return nil, nil, nil, err
	}
	for _, e := range shots {
		if binary[e.Name()], err = assets.ReadFile("assets/shots/" + e.Name()); err != nil {
			return nil, nil, nil, err
		}
	}

	// The fingerprinted names. The fonts come first, because the stylesheet
	// names them, and its own fingerprint has to cover the names it gives.
	names = map[string]string{}
	for name, body := range binary {
		if !servedByName[name] {
			names[name] = fingerprint(name, body)
		}
	}
	for name, hashed := range names {
		if strings.HasPrefix(name, "fonts/") {
			css = bytes.ReplaceAll(css, []byte(`"`+name+`"`), []byte(`"`+hashed+`"`))
		}
	}
	names["site.css"] = fingerprint("site.css", css)
	files["site.css"] = css
	// The home page's scripts are a file, not inline, so the site's content
	// policy allows script from its own host alone, with no hashes.
	js, err := assets.ReadFile("assets/site.js")
	if err != nil {
		return nil, nil, nil, err
	}
	js = siteout.LF(js)
	names["site.js"] = fingerprint("site.js", js)
	files["site.js"] = js
	return files, binary, names, nil
}

// servedByName are the binary files asked for by a name of their own rather
// than one a page gives: browsers, feed readers and bookmark tools ask for
// /favicon.ico whether or not a page names it, and iOS for
// /apple-touch-icon.png. Every other stylesheet, font and image is served
// under a fingerprinted name. (favicon.svg is a text file, and keeps its name
// too: the site's CI asks for it by name.)
//
// og.png is the picture a link to the site shows in Slack, Discord or X, and
// the pages name it by its plain address, which nginx serves no-cache. Those
// services keep the address a link gave them and fetch the picture from it
// again when their copy expires. A fingerprinted address would be taken out
// two regenerations after the picture next changed, and every link shared
// before that would lose its picture.
var servedByName = map[string]bool{
	"favicon.ico":          true,
	"apple-touch-icon.png": true,
	"og.png":               true,
}

// fingerprint is name with the start of its content's SHA-256 put before the
// extension: site.css becomes site.3f9c2a1b7e.css.
//
// A changed file gets a new name, so a browser holding the old one can never
// show it in place of the new: the site's nginx serves these names as
// immutable, for a year, and the pages that name them as no-cache, so a visit
// after a deploy asks for the new pages and, through them, the new files.
// Nobody has to clear a cache to see an update.
func fingerprint(name string, body []byte) string {
	sum := sha256.Sum256(body)
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:])[:10] + ext
}

// hashedName matches a name fingerprint gives.
var hashedName = regexp.MustCompile(`\.[0-9a-f]{10}\.[a-z0-9]+$`)

// hashedFiles are the fingerprinted files in out, by the names a page links
// them by.
func hashedFiles(out string) ([]string, error) {
	var found []string
	for _, dir := range []string{"", "fonts"} {
		entries, err := os.ReadDir(filepath.Join(out, dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if name := path.Join(dir, e.Name()); !e.IsDir() && hashedName.MatchString(name) {
				found = append(found, name)
			}
		}
	}
	return found, nil
}

// linked is every fingerprinted file in out that the pages already there
// link, or that the pages as out's repository last committed them link, and
// that the stylesheet they link asks for in turn: the generation of the site
// before this one, and the generation being served.
//
// prune leaves these for one more run. A page that was open before a deploy
// goes on asking for its own generation's files after it: a lazy screenshot
// scrolled to, or another srcset candidate once the window is resized. And
// while a deploy rolls, a page served by a server still on the old image can
// send its requests for its files to one already on the new. Were the old
// files gone, each of those would be a 404 on a page that works.
//
// The committed pages count as well as the ones on disk because the site is
// deployed from its commits, not from the working tree. Two regenerations
// before a commit, a release tried twice say, would otherwise take each
// other's pages as the generation before, and the second would take out the
// files the site being served still links.
func linked(out string) (map[string]bool, error) {
	hashed, err := hashedFiles(out)
	if err != nil {
		return nil, err
	}
	var texts [][]byte
	for _, p := range pages {
		name := p.Path
		if name == "" {
			name = "index.html"
		}
		if body, ok := committed(out, name); ok {
			texts = append(texts, body)
		}
		body, err := os.ReadFile(filepath.Join(out, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read the %s being replaced: %w", name, err)
		}
		texts = append(texts, body)
	}
	keep := map[string]bool{}
	mark := func() {
		for _, name := range hashed {
			for _, text := range texts {
				if bytes.Contains(text, []byte(name)) {
					keep[name] = true
					break
				}
			}
		}
	}
	mark()
	// The fonts are named by the stylesheet, not by the pages.
	for name := range keep {
		if path.Ext(name) != ".css" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil {
			return nil, fmt.Errorf("read the %s being replaced: %w", name, err)
		}
		texts = append(texts, body)
	}
	mark()
	return keep, nil
}

// committed is the file name in out as out's repository last committed it,
// and false where out is not a repository, git is not installed, or the last
// commit has no such file: then there is no committed generation to keep.
// "HEAD:./" names the file relative to out, which need not be the top of its
// repository.
func committed(out, name string) ([]byte, bool) {
	body, err := exec.Command("git", "-C", out, "show", "HEAD:./"+name).Output()
	return body, err == nil
}

// prune takes out of out what a run before this one wrote and this one did
// not: a fingerprinted file whose content has changed since, and the plain
// name an asset had before it was fingerprinted. out is the site's own
// repository, and a file left there is served for as long as it stays.
//
// A fingerprinted file the pages this run replaced still linked, previous, is
// the exception (see linked): it stays for this run, and goes on the next,
// when nothing links it any more.
func prune(out string, names map[string]string, written, previous map[string]bool) error {
	for plain := range names {
		if err := os.Remove(filepath.Join(out, filepath.FromSlash(plain))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove the old %s: %w", plain, err)
		}
	}
	hashed, err := hashedFiles(out)
	if err != nil {
		return err
	}
	for _, name := range hashed {
		if written[name] || previous[name] {
			continue
		}
		if err := os.Remove(filepath.Join(out, filepath.FromSlash(name))); err != nil {
			return fmt.Errorf("remove the stale %s: %w", name, err)
		}
	}
	return nil
}
