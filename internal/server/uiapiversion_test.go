package server

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The page says in its clientHello which version it was written for, and a
// major that differs from the server's puts an apiMismatch notice on every
// desktop window. The two constants are in different languages, so only this
// test holds them together.
func TestUIAPIMajorMatchesServer(t *testing.T) {
	src, err := os.ReadFile("../../ui/src/lib/apiversion.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const UI_API = \{ major: (\d+), minor: \d+ \};`).FindSubmatch(src)
	if m == nil {
		t.Fatal("ui/src/lib/apiversion.js has no UI_API line in the form this test reads")
	}
	major, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	if major != APIMajor {
		t.Errorf("UI_API.major in ui/src/lib/apiversion.js is %d, APIMajor is %d", major, APIMajor)
	}
}
