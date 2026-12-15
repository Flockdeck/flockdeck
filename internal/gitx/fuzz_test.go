package gitx

import (
	"strings"
	"testing"
)

// FuzzStatusRecords fuzzes `git status --porcelain -z` as commit reads it.
func FuzzStatusRecords(f *testing.F) {
	f.Add(" M a.go\x00R  new\x00old\x00?? u\x00 R n\x00o\x00")
	f.Fuzz(func(t *testing.T, out string) {
		for _, r := range statusRecords(out) {
			if len(r.code) != 2 || strings.Contains(r.path, "\x00") {
				t.Fatalf("record %+v", r)
			}
		}
	})
}
