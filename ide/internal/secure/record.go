package secure

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/jmwri/flockdeck/ide/proto/wire"
)

// Records of section 4.3.
const (
	recordBlock = 1024
	maxSetup    = 4096 // binding, status and pairing
	maxAPI      = wire.HeaderSize + wire.MaxControl
)

// ErrRecord is what a malformed record or setup message is refused with.
var ErrRecord = errors.New("secure: bad record")

// paddedSize is the length of a record holding n bytes.
// readAhead is the most a record's buffer holds before what it holds has
// arrived.
const readAhead = 64 << 10

func paddedSize(n int) int { return (4 + n + recordBlock - 1) / recordBlock * recordBlock }

// encodeRecord is content as one padded record.
func encodeRecord(content []byte, limit int) ([]byte, error) {
	if len(content) > limit {
		return nil, fmt.Errorf("%w: %d bytes is over the limit of %d", ErrRecord, len(content), limit)
	}
	b := make([]byte, paddedSize(len(content)))
	binary.BigEndian.PutUint32(b, uint32(len(content)))
	copy(b[4:], content)
	return b, nil
}

// readRecord reads one record. A keepalive returns no content. The length is
// checked before anything is allocated for it. io.EOF means the stream ended
// between records.
func readRecord(r io.Reader, limit int) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > uint32(limit) {
		return nil, fmt.Errorf("%w: %d bytes is over the limit of %d", ErrRecord, n, limit)
	}
	// The buffer grows with what arrives, from readAhead: a peer that
	// claims a large record and sends little of it gets little memory.
	want := int64(paddedSize(int(n)) - 4)
	buf := bytes.NewBuffer(make([]byte, 0, min(want, readAhead)))
	if got, err := io.CopyN(buf, r, want); got < want {
		if err == nil || err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	rest := buf.Bytes()
	for _, c := range rest[n:] {
		if c != 0 {
			return nil, fmt.Errorf("%w: padding is not zero", ErrRecord)
		}
	}
	return rest[:n], nil
}
