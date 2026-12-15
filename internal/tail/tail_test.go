package tail

import "testing"

// Only the end is kept, across writes.
func TestWriterKeepsTheEnd(t *testing.T) {
	w := &Writer{Size: 8}
	_, _ = w.Write([]byte("  first line\n"))
	_, _ = w.Write([]byte("last \n"))
	if got := w.String(); got != "e\nlast" {
		t.Fatalf("kept %q", got)
	}
}
