package cmdline

import (
	"reflect"
	"testing"
)

func TestWordsSplitsAsAShellSplitsPlainWords(t *testing.T) {
	cases := []struct {
		command string
		want    []string
	}{
		{"go run .", []string{"go", "run", "."}},
		{"  node   --test  ", []string{"node", "--test"}},
		{`go run -ldflags="-s -w" ./x "a b"`, []string{"go", "run", "-ldflags=-s -w", "./x", "a b"}},
		{`vitest -t 'it''s' ""`, []string{"vitest", "-t", "its", ""}},
	}
	for _, c := range cases {
		got, err := Words(c.command)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", c.command, got, err, c.want)
		}
	}
}

func TestWordsRefusesWhatAShellWouldAct(t *testing.T) {
	for _, command := range []string{
		"go run . && echo done", "go run . | tee log", "go run . $PORT", `go run . "$HOME"`,
		"go run . > out.txt", "go run 'unclosed", "go test ./... ; rm x", "node --test *.js", "vitest `x`",
	} {
		if _, err := Words(command); err == nil {
			t.Errorf("%s was accepted", command)
		}
	}
}
