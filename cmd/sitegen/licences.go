package main

import (
	"bytes"
	"fmt"
	"html"
	"html/template"

	"github.com/jmwri/flockdeck/internal/brand"
	"github.com/jmwri/flockdeck/internal/siteout"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// licences is what the licences page shows.
type licences struct {
	// Own is Flockdeck's LICENSE.
	Own string
	// Desktop and Relay are the THIRD-PARTY-NOTICES.md of the IDE (this
	// repository's program) and of the relay, rendered.
	Desktop, Relay template.HTML
	// Fonts are the licences of this website's two typefaces.
	Fonts []fontLicence
}

type fontLicence struct{ Name, File, Text string }

// licenceSections are the licences page's contents.
var licenceSections = []heading{
	{"flockdeck", "Flockdeck's licence"},
	{"desktop", "The Flockdeck IDE"},
	{"relay", "The relay"},
	{"website", "This website"},
	{"agents", "Agents"},
}

func loadLicences() (*licences, error) {
	read := func(name string) ([]byte, error) {
		b, err := assets.ReadFile("assets/" + name)
		return siteout.LF(b), err
	}
	own, err := read("licences/LICENSE")
	if err != nil {
		return nil, err
	}
	l := &licences{Own: string(own)}
	// Each notices file's own licence is the section of the page that says
	// what it is: Flockdeck's is the PolyForm Noncommercial licence at the
	// top, and the relay's is proprietary, as its section says.
	for _, n := range []struct {
		file, licence string
		into          *template.HTML
	}{
		{"licences/flockdeck.md", "#flockdeck", &l.Desktop},
		{"licences/flockdeck-relay.md", "#relay", &l.Relay},
	} {
		src, err := read(n.file)
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err := noticesMD(n.licence).Convert(src, &b); err != nil {
			return nil, fmt.Errorf("render %s: %w", n.file, err)
		}
		*n.into = template.HTML(b.String())
	}
	for _, f := range []struct{ name, file string }{
		{"IBM Plex Sans", "OFL-IBMPlexSans.txt"},
		{"JetBrains Mono", "OFL-JetBrainsMono.txt"},
	} {
		body, err := brand.File("fonts/" + f.file)
		if err != nil {
			return nil, err
		}
		body = siteout.LF(body)
		l.Fonts = append(l.Fonts, fontLicence{Name: f.name, File: "fonts/" + f.file, Text: string(body)})
	}
	return l, nil
}

// noticesMD renders a notices file into the licences page, where licence is
// the page's anchor for the file's own licence.
//
// Each file is written to stand on its own, so its title gives way to the
// page's heading for it and the rest steps down a level beneath that. Each
// licence text is folded away under its component, which keeps the page a
// list of names and holders that can be read down, rather than twenty-odd
// screens of legal text with the names lost between them.
func noticesMD(licence string) goldmark.Markdown {
	return goldmark.New(
		goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(noticesShape{licence}, 100))),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(foldedText{}, 100))),
	)
}

// noticesShape fits a notices file under the page's heading for it. Its
// links to its own repository's LICENSE go to licence instead, the section of
// the page that says what that licence is: the file on its own sits beside
// that LICENSE, and on the page it does not. Only Flockdeck's is the
// PolyForm Noncommercial licence at the top, so the relay's, which is
// proprietary, must not be sent there.
type noticesShape struct{ licence string }

func (s noticesShape) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	var title ast.Node
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Heading:
			if n.Level == 1 && title == nil {
				title = n
			} else if n.Level < 6 {
				n.Level++
			}
		case *ast.Link:
			if string(n.Destination) == "LICENSE" {
				n.Destination = []byte(s.licence)
			}
		}
		return ast.WalkContinue, nil
	})
	if title != nil {
		title.Parent().RemoveChild(title.Parent(), title)
	}
}

// foldedText draws a licence text, which is what every code block in a
// notices file is, folded under a summary that opens it.
type foldedText struct{}

func (foldedText) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		_, _ = w.WriteString(`<details class="licence-text"><summary>Full licence text</summary><pre><code>`)
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			_, _ = w.WriteString(html.EscapeString(string(seg.Value(src))))
		}
		_, _ = w.WriteString("</code></pre></details>\n")
		return ast.WalkSkipChildren, nil
	})
}
