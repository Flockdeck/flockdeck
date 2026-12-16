package main

import (
	"slices"
	"testing"
)

// A release's desktop window is built with the production tag, which leaves
// the webview's developer tools out; the host is built without tags.
func TestTheReleaseWindowIsBuiltWithoutDeveloperTools(t *testing.T) {
	app := buildArgs(".", "out", "-s", releaseTags)
	if i := slices.Index(app, "-tags"); i < 0 || app[i+1] != "production" {
		t.Errorf("the window is built with %q", app)
	}
	if host := buildArgs("./ide/cmd/flockdeck", "out", "-s", ""); slices.Contains(host, "-tags") {
		t.Errorf("the host is built with %q", host)
	}
	report := "app: go1.25\n\tpath\tflockdeck-app\n\tbuild\t-trimpath=true\n\tbuild\t-tags=production\n"
	if !hasTags(report, "production") {
		t.Error("a production build was refused")
	}
	if hasTags("app: go1.25\n\tbuild\t-trimpath=true\n", "production") || hasTags("\tbuild\t-tags=production,devtools\n", "production") {
		t.Error("a build with other tags passed")
	}
}
