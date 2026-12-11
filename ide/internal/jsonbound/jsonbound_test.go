package jsonbound

import "testing"

// Objects and arrays are counted without decoding, and brackets inside
// strings, escaped quotes included, are text.
func TestTooManyValuesCountsOnlyObjectsAndArrays(t *testing.T) {
	for _, c := range []struct {
		json string
		max  int
		want bool
	}{
		{`[{},{}]`, 3, false},
		{`[{},{},{}]`, 3, true},
		{`[{"name":"{[{[{["}]`, 2, false},
		{`[{"name":"a\"{{{{"}]`, 2, false},
		{`[{"name":"a\\"},{}]`, 2, true},
	} {
		if got := TooManyValues([]byte(c.json), c.max); got != c.want {
			t.Errorf("%s at most %d: %v", c.json, c.max, got)
		}
	}
}
