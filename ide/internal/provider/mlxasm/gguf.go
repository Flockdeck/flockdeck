package mlxasm

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// GGUF value types, as the format numbers them.
const (
	ggufUint8 = iota
	ggufInt8
	ggufUint16
	ggufInt16
	ggufUint32
	ggufInt32
	ggufFloat32
	ggufBool
	ggufString
	ggufArray
	ggufUint64
	ggufInt64
	ggufFloat64
)

// Bounds on what is read of a file that may not be what it says.
const (
	// maxHeader is the most of a file read looking for its architecture,
	// which a model's writer puts first, before its vocabulary.
	maxHeader = 256 << 20
	maxString = 16 << 20
	maxKeys   = 1 << 16
)

var errNotGGUF = errors.New("it is not a GGUF file")

// architecture is the general.architecture a GGUF file's metadata names, as
// mlx-asm reads it to choose its engine, or "" when it names none.
func architecture(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return readArchitecture(bufio.NewReader(io.LimitReader(f, maxHeader)))
}

// readArchitecture reads a GGUF header of version 2 or 3 from r up to the
// general.architecture key.
func readArchitecture(r io.Reader) (string, error) {
	g := ggufReader{r: r}
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:]) != "GGUF" {
		return "", errNotGGUF
	}
	version := g.u32()
	if g.err == nil && version != 2 && version != 3 {
		return "", fmt.Errorf("it is GGUF version %d, which mlx-asm does not read", version)
	}
	_ = g.u64() // the tensor count
	keys := g.u64()
	if g.err == nil && keys > maxKeys {
		return "", errNotGGUF
	}
	for i := uint64(0); i < keys && g.err == nil; i++ {
		key := g.str()
		kind := g.u32()
		if key == "general.architecture" && kind == ggufString {
			arch := g.str()
			return arch, g.fail()
		}
		g.skip(kind)
	}
	return "", g.fail()
}

// ggufReader reads little-endian GGUF values, keeping the first error.
type ggufReader struct {
	r   io.Reader
	err error
}

func (g *ggufReader) fail() error {
	if errors.Is(g.err, io.EOF) || errors.Is(g.err, io.ErrUnexpectedEOF) {
		return errNotGGUF
	}
	return g.err
}

func (g *ggufReader) read(n int) []byte {
	if g.err != nil {
		return make([]byte, n)
	}
	b := make([]byte, n)
	_, g.err = io.ReadFull(g.r, b)
	return b
}

func (g *ggufReader) u32() uint32 { return binary.LittleEndian.Uint32(g.read(4)) }
func (g *ggufReader) u64() uint64 { return binary.LittleEndian.Uint64(g.read(8)) }

func (g *ggufReader) str() string {
	n := g.u64()
	if g.err == nil && n > maxString {
		g.err = errNotGGUF
	}
	if g.err != nil {
		return ""
	}
	return string(g.read(int(n)))
}

// skip reads past a value of type kind.
func (g *ggufReader) skip(kind uint32) {
	if size := fixedSize(kind); size > 0 {
		g.discard(uint64(size))
		return
	}
	switch kind {
	case ggufString:
		g.str()
	case ggufArray:
		elem, n := g.u32(), g.u64()
		if size := fixedSize(elem); size > 0 {
			if g.err == nil && n > maxHeader/uint64(size) {
				g.err = errNotGGUF
			}
			g.discard(n * uint64(size))
			return
		}
		if elem != ggufString {
			// Arrays of arrays are not written by any model's writer.
			g.err = errNotGGUF
			return
		}
		for i := uint64(0); i < n && g.err == nil; i++ {
			g.str()
		}
	default:
		if g.err == nil {
			g.err = errNotGGUF
		}
	}
}

func (g *ggufReader) discard(n uint64) {
	if g.err != nil {
		return
	}
	got, err := io.CopyN(io.Discard, g.r, int64(n))
	if err != nil || uint64(got) != n {
		g.err = errNotGGUF
	}
}

// fixedSize is the bytes of a value of type kind, or 0 for one of no fixed
// size.
func fixedSize(kind uint32) int {
	switch kind {
	case ggufUint8, ggufInt8, ggufBool:
		return 1
	case ggufUint16, ggufInt16:
		return 2
	case ggufUint32, ggufInt32, ggufFloat32:
		return 4
	case ggufUint64, ggufInt64, ggufFloat64:
		return 8
	}
	return 0
}
