//go:build !windows

package vcs

import "testing"

// shortName is path: only Windows has 8.3 names.
func shortName(t *testing.T, path string) string { return path }
