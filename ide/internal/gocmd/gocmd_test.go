package gocmd

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		command string
		want    Command
	}{
		{"go run .", Command{Verb: "run", Packages: []string{"."}}},
		{"go run -tags dev ./cmd/server -port 8080", Command{Verb: "run", BuildFlags: []string{"-tags", "dev"}, Packages: []string{"./cmd/server"}, Args: []string{"-port", "8080"}}},
		{`go run -ldflags="-s -w" ./x "a b"`, Command{Verb: "run", BuildFlags: []string{"-ldflags=-s -w"}, Packages: []string{"./x"}, Args: []string{"a b"}}},
		{"go test", Command{Verb: "test"}},
		{"go test -v ./pkg -run TestX -count=1", Command{Verb: "test", Packages: []string{"./pkg"}, Args: []string{"-test.v", "-test.run", "TestX", "-test.count=1"}}},
		{"go test -race -run TestY ./a ./b/...", Command{Verb: "test", BuildFlags: []string{"-race"}, Packages: []string{"./a", "./b/..."}, Args: []string{"-test.run", "TestY"}}},
		{"go test ./x -json -args -v -flag", Command{Verb: "test", Packages: []string{"./x"}, Args: []string{"-test.json", "-args", "-v", "-flag"}}},
	}
	for _, c := range cases {
		got, err := Parse(c.command)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v", c.command, got, err, c.want)
		}
	}
}

func TestParseRefusesWhatAShellWouldAct(t *testing.T) {
	for _, command := range []string{
		"npm start", "go build ./x", "go run . && echo done", "go run . | tee log", "go run . $PORT",
		`go run . "$HOME"`, "go run . > out.txt", "go run 'unclosed", "go run -tags", "go test ./... ; rm x",
	} {
		if _, err := Parse(command); err == nil {
			t.Errorf("%s was accepted", command)
		}
	}
}
