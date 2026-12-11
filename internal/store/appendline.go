package store

import "os"

// AppendLine adds line, which must not hold a newline, to the end of the log
// at path as a line of its own, making the file 0600 if it is not there.
//
// A write the disk had no room for can leave part of a line with no newline
// after it. Written straight after, the next line would be read as that
// one's end, and skipped with it. So a line starts with a newline when the
// log does not end with one, and a write that fails is truncated away.
func AppendLine(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	end := fi.Size()
	b := make([]byte, 0, len(line)+2)
	if last := make([]byte, 1); end > 0 {
		if _, err := f.ReadAt(last, end-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			b = append(b, '\n')
		}
	}
	b = append(append(b, line...), '\n')
	if _, err := f.Write(b); err != nil {
		_ = f.Truncate(end)
		return err
	}
	return f.Close()
}
