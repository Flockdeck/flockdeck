package help

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Flockdeck does not use Node and does not install agents, so an agent that
// cannot start is only ever described as unavailable. No text a person can read
// says otherwise in a help page.

// helpNode matches Node as a whole word in prose, and an npm install line.
// \b counts an underscore as part of a word, so node_modules, NodePort and
// nodes do not match, while "node modules", "node-fetch" and "Node." do. A page
// may still name npm as a command the reader runs themselves.
var helpNode = regexp.MustCompile(`(?i)\bnode(\.?js)?\b|\bnpm (i|install)\b`)

// agentInstall matches the ways the text about an agent that cannot start used
// to tell somebody to go and get it. It is applied to the files that write that
// text, in full, comments included.
var agentInstall = regexp.MustCompile(`(?i)not installed|\binstall (it|the agent|node)\b|where to get|how to get it|, see https?://|\bnpm (i|install)\b`)

func TestTheGuardPatternsMatchWhatTheyShould(t *testing.T) {
	for in, want := range map[string]bool{
		"Install Node 20 or newer": true, "needs Node.js": true, "node was not found": true, "see nodejs.org": true,
		"npm install -g x": true, "the node.": true, "node modules": true,
		"node_modules": false, "NodePort": false, "nodes": false, "the graph nodes": false, "tree-node": true,
	} {
		if got := helpNode.MatchString(in); got != want {
			t.Errorf("helpNode(%q) = %v, want %v", in, got, want)
		}
	}
	for in, want := range map[string]bool{
		"Codex (not installed, see https://x)": true, "install it from the vendor": true, "where to get it": true,
		"Codex (unavailable)": false, "Flockdeck does not install agents": false,
	} {
		if got := agentInstall.MatchString(in); got != want {
			t.Errorf("agentInstall(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestNoHelpPageMentionsNode(t *testing.T) {
	pages, err := Pages()
	if err != nil {
		t.Fatalf("Pages: %v", err)
	}
	for _, p := range pages {
		for _, text := range []string{p.Title, p.Summary, p.Text} {
			if m := helpNode.FindString(text); m != "" {
				i := strings.Index(text, m)
				t.Errorf("%s: mentions %q: ...%s...", p.Slug, m, text[max(0, i-40):min(len(text), i+40)])
			}
		}
	}
}

// The pages that write about agents that cannot start do not send the reader
// off to install one.
func TestAgentHelpPagesDoNotTellYouToInstall(t *testing.T) {
	for _, name := range []string{"agents.md", "troubleshooting.md"} {
		b, err := os.ReadFile(filepath.Join("pages", name))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if m := agentInstall.FindString(line); m != "" {
				t.Errorf("%s:%d: says %q", name, i+1, m)
			}
		}
	}
}
