package main

import (
	"errors"
	"strings"
	"testing"
)

// The page says why the host did not start, safely, and whether the window
// will show Flockdeck by itself once it does: only where the app keeps
// trying, which it does with a state directory.
func TestTheNoHostPageSaysWhyAndWhetherItKeepsTrying(t *testing.T) {
	err := errors.New(`the Flockdeck host did not start; run "flockdeck serve" in a terminal to see why <b>`)
	page := noHostPage(err, true)
	for _, want := range []string{"Flockdeck's host did not start", `run &#34;flockdeck serve&#34; in a terminal to see why &lt;b&gt;`, "shows Flockdeck as soon as it does", "background:#17181b"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	if page := noHostPage(err, false); strings.Contains(page, "keeps trying") || !strings.Contains(page, "Start Flockdeck again") {
		t.Errorf("with nothing trying again: %s", page)
	}
}
