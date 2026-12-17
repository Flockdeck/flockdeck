package mlxasm

import (
	"bytes"
	"testing"
)

// FuzzReadArchitecture feeds the header of a file given as a model, which may
// be anything. A read ends, and an architecture it gives is in the file and
// no longer than a string may be.
func FuzzReadArchitecture(f *testing.F) {
	f.Add(ggufBytes(servedArch))
	f.Add(ggufBytes(""))
	f.Add([]byte("GGUF\x03\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		arch, err := readArchitecture(bytes.NewReader(b))
		if err == nil && (len(arch) > maxString || !bytes.Contains(b, []byte(arch))) {
			t.Fatalf("read the architecture %q", arch)
		}
	})
}
