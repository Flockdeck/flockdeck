package api

import "testing"

func TestHidden(t *testing.T) {
	for _, s := range []string{"a\x00", "a\u009b", "a\u00ad", "a\u200b", "a\u202e", "a\u2028", "a\u2065", "a\ufeff", "a\U000e0041", "a\n"} {
		if !Hidden(s, "") {
			t.Errorf("%q passed", s)
		}
	}
	if Hidden("go test ./... # caf\u00e9 \u65e5", "") || Hidden("one\ntwo\t", "\n\t") {
		t.Error("ordinary text was refused")
	}
}

func TestClipCutsBetweenCharacters(t *testing.T) {
	for n, want := range map[int]string{0: "", 1: "a", 2: "a", 3: "a\u00e9", 9: "a\u00e9"} {
		if got := Clip("a\u00e9", n); got != want {
			t.Errorf("Clip(%d) = %q", n, got)
		}
	}
}
