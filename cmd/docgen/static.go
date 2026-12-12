package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/internal/brand"
	"github.com/jmwri/flockdeck/internal/siteout"
)

// static is every file of the docs site but its pages, by the name each is
// written under, and the fingerprinted name of each asset a page links, by its
// plain name.
//
// The stylesheet and the fonts are served under fingerprinted names
// (siteout.Fingerprint), which the docs' nginx keeps for a year; everything
// asked for by a fixed name, the icons and the font licences, keeps it.
type static struct {
	text, binary map[string][]byte
	names        map[string]string
}

// scriptSources are the files docs.js is made of, in order.
var scriptSources = []string{"search.js", "copy.js"}

// staticFiles gathers the stylesheet, the icons, the fonts, and the script
// with the search's index. The fonts are
// named first, because the stylesheet names them and its own fingerprint has
// to cover the names it gives.
func staticFiles(index []byte) (static, error) {
	st := static{text: map[string][]byte{}, binary: map[string][]byte{}, names: map[string]string{}}
	branded, err := brand.Assets()
	if err != nil {
		return st, err
	}
	for _, a := range branded {
		switch {
		case a.Text:
			st.text[a.Name] = a.Body
		case path.Ext(a.Name) == ".woff2":
			hashed := siteout.Fingerprint(a.Name, a.Body)
			st.names[a.Name] = hashed
			st.binary[hashed] = a.Body
		default:
			st.binary[a.Name] = a.Body
		}
	}

	css, err := assets.ReadFile("assets/docs.css")
	if err != nil {
		return st, err
	}
	if css, err = brand.WithTokens(siteout.LF(css)); err != nil {
		return st, fmt.Errorf("docs.css: %w", err)
	}
	for plain, hashed := range st.names {
		css = bytes.ReplaceAll(css, []byte(`"/`+plain+`"`), []byte(`"/`+hashed+`"`))
	}
	st.names["docs.css"] = siteout.Fingerprint("docs.css", css)
	st.text[st.names["docs.css"]] = css

	// The pages' script, the search and the code blocks' Copy buttons, is one
	// file of the docs' own, never inline, so the content policy allows script
	// from the docs' own host and nothing else. It is written as one file from
	// a source for each, so a page asks for one. Both it and the index change
	// with every release that changes them, and are kept for a year under
	// names that change with them.
	var js []byte
	for _, src := range scriptSources {
		b, err := assets.ReadFile("assets/" + src)
		if err != nil {
			return st, err
		}
		js = append(js, siteout.LF(b)...)
	}
	for name, body := range map[string][]byte{"docs.js": js, "search.json": index} {
		st.names[name] = siteout.Fingerprint(name, body)
		st.text[st.names[name]] = body
	}
	return st, nil
}

// asset is the address a page links the asset name by, for the layout's
// "asset" function. Asking for one with no fingerprinted name fails the
// build, rather than linking a file that is not there.
func (st static) asset(name string) (string, error) {
	if hashed, ok := st.names[name]; ok {
		return "/" + hashed, nil
	}
	return "", fmt.Errorf("%s has no fingerprinted name: it is not one of the docs' assets", name)
}

// retiredAssets are assets the docs no longer serve under any name, whose
// copies a run removes as well: the search script is now part of docs.js.
var retiredAssets = []string{"search.js"}

// removeStaleAssets deletes the copies of each fingerprinted asset that this
// run did not write: the plain name it had before it was fingerprinted, and
// a fingerprinted name whose content has since changed. Every copy of a
// retired asset goes too. Nothing else is touched.
//
// The copies the last generation linked are not kept for a deploy in
// progress, as the site's sitegen keeps them. The docs repository's CI
// regenerates the committed tree and compares, so what a run writes and
// removes has to depend only on what it generates, not on what it finds.
func (st static) removeStaleAssets(out string) error {
	keep := map[string]string{}
	for _, plain := range retiredAssets {
		keep[plain] = ""
	}
	for plain, hashed := range st.names {
		keep[plain] = hashed
	}
	for plain, hashed := range keep {
		dir, file := path.Split(plain)
		ext := path.Ext(file)
		stem := strings.TrimSuffix(file, ext)
		entries, err := os.ReadDir(filepath.Join(out, filepath.FromSlash(dir)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", dir, err)
		}
		for _, e := range entries {
			name := dir + e.Name()
			if e.IsDir() || name == hashed {
				continue
			}
			if name != plain && !fingerprintOf(e.Name(), stem, ext) {
				continue
			}
			if err := os.Remove(filepath.Join(out, filepath.FromSlash(name))); err != nil {
				return fmt.Errorf("remove the stale %s: %w", name, err)
			}
		}
	}
	return nil
}

// fingerprintOf says file is stem.ext with a fingerprint, as
// siteout.Fingerprint names it: docs.3f9c2a1b7e.css for docs and .css.
func fingerprintOf(file, stem, ext string) bool {
	return len(file) == len(stem)+len(".0123456789")+len(ext) &&
		strings.HasPrefix(file, stem+".") && siteout.HashedName.MatchString(file) && strings.HasSuffix(file, ext)
}
