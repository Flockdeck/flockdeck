package debug

import (
	"reflect"
	"testing"
)

func TestParseGo(t *testing.T) {
	cases := []struct {
		command string
		want    GoLaunch
	}{
		{"go run .", GoLaunch{Mode: "debug", Program: "."}},
		{"go run -tags dev ./cmd/server -port 8080", GoLaunch{Mode: "debug", Program: "./cmd/server", Args: []string{"-port", "8080"}, BuildFlags: []string{"-tags", "dev"}}},
		{`go run -ldflags="-s -w" ./x "a b"`, GoLaunch{Mode: "debug", Program: "./x", Args: []string{"a b"}, BuildFlags: []string{"-ldflags=-s -w"}}},
		{"go test", GoLaunch{Mode: "test", Program: "."}},
		{"go test -v ./pkg -run TestX -count=1", GoLaunch{Mode: "test", Program: "./pkg", Args: []string{"-test.v", "-test.run", "TestX", "-test.count=1"}}},
		{"go test -race -run TestY ./pkg", GoLaunch{Mode: "test", Program: "./pkg", Args: []string{"-test.run", "TestY"}, BuildFlags: []string{"-race"}}},
	}
	for _, c := range cases {
		got, err := ParseGo(c.command)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v", c.command, got, err, c.want)
		}
	}
}

func TestParseGoRefusesWhatItCannotDebug(t *testing.T) {
	for _, command := range []string{
		"npm start",
		"go build ./x",
		"go run . && echo done",
		"go run . | tee log",
		"go run . $PORT",
		`go run . "$HOME"`,
		"go run . > out.txt",
		"go run 'unclosed",
		"go run main.go util.go",
		"go run -tags",
		"go test ./a ./b",
	} {
		if _, err := ParseGo(command); err == nil {
			t.Errorf("%s was accepted", command)
		}
	}
}
