package jscmd

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		command string
		want    Command
	}{
		{"node --test", Command{Kind: Node, Options: []Option{{Name: "--test"}}}},
		{"node --import tsx --test test/a.test.ts", Command{Kind: Node, Options: []Option{{"--import", "tsx", true}, {Name: "--test"}}, Files: []string{"test/a.test.ts"}}},
		{"npx vitest run src -t parse", Command{Kind: Vitest, Options: []Option{{"-t", "parse", true}}, Files: []string{"src"}}},
		{"vitest", Command{Kind: Vitest}},
		{"pnpm exec vitest --coverage --pool=forks", Command{Kind: Vitest, Options: []Option{{Name: "--coverage"}, {Name: "--pool", Value: "forks"}}}},
		{"npm exec -- vitest run", Command{Kind: Vitest}},
	}
	for _, c := range cases {
		got, err := Parse(c.command)
		if err != nil || got.Kind != c.want.Kind || !slices.Equal(got.Options, c.want.Options) || !slices.Equal(got.Files, c.want.Files) {
			t.Errorf("%s: %+v %v", c.command, got, err)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, command := range []string{"node app.js", "npm test", "npx jest", "vitest bench", "node --test; rm x", "npx vitest $FILES", "go test ./..."} {
		if _, err := Parse(command); err == nil {
			t.Errorf("%s was accepted", command)
		}
	}
}

func TestArgs(t *testing.T) {
	node, _ := Parse("node --test --test-reporter spec --test-name-pattern old test/")
	if got := NodeArgs(node, nil, ""); !slices.Equal(got, []string{"--test", "--test-name-pattern", "old", "--test-reporter=junit", "--test-reporter-destination=stdout", "test/"}) {
		t.Errorf("node, all: %q", got)
	}
	if got := NodeArgs(node, []string{"test/a.test.js"}, "^adds$"); !slices.Equal(got, []string{"--test", "--test-name-pattern=^adds$", "--test-reporter=junit", "--test-reporter-destination=stdout", "test/a.test.js"}) {
		t.Errorf("node, picked: %q", got)
	}
	vt, _ := Parse("npx vitest --watch --reporter=verbose -t old src")
	if got := VitestArgs(vt, nil, ""); !slices.Equal(got, []string{"run", "--reporter=json", "-t", "old", "src"}) {
		t.Errorf("vitest, all: %q", got)
	}
	if got := VitestArgs(vt, []string{"src/a.test.ts"}, "^parse adds$"); !slices.Equal(got, []string{"run", "--reporter=json", "--testNamePattern=^parse adds$", "src/a.test.ts"}) {
		t.Errorf("vitest, picked: %q", got)
	}
}
