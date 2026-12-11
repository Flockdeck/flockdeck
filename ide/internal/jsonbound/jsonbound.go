// Package jsonbound checks JSON from another program before it is decoded.
// A list of empty objects is a few bytes each on the wire and many times that
// once decoded, so a byte limit alone does not bound what decoding costs.
package jsonbound

// TooManyValues reports whether the JSON in b holds more than max objects
// and arrays, counted without decoding it. Brackets inside strings are text.
func TooManyValues(b []byte, max int) bool {
	n, quoted, escaped := 0, false, false
	for _, c := range b {
		switch {
		case escaped:
			escaped = false
		case quoted:
			escaped = c == '\\'
			quoted = c != '"'
		case c == '"':
			quoted = true
		case c == '{' || c == '[':
			if n++; n > max {
				return true
			}
		}
	}
	return false
}
