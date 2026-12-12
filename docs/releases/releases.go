// Package releases holds the notes written for each release, v1.0.14.md for
// v1.0.14, built into the host so that it can show what changed after an
// update.
package releases

import "embed"

// Notes is every release's notes, each at its file name.
//
//go:embed v*.md
var Notes embed.FS
