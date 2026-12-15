package proto_test

import (
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// shape is the protocol as the wire carries it: the role each method needs,
// the events, and the JSON names of the fields of every struct a method or
// an event carries, by the Go type's name.
type shape struct {
	Methods map[string]proto.Role `json:"methods"`
	Events  []string              `json:"events"`
	Types   map[string][]string   `json:"types"`
}

// shapeOf is the protocol's shape now.
func shapeOf() shape {
	s := shape{Methods: map[string]proto.Role{}, Types: map[string][]string{}}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || t.Name() == "" {
			return
		}
		if _, seen := s.Types[t.Name()]; seen {
			return
		}
		s.Types[t.Name()] = []string{}
		var fields []string
		var add func(t reflect.Type)
		add = func(t reflect.Type) {
			for i := range t.NumField() {
				f := t.Field(i)
				name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				switch {
				case f.Anonymous && name == "":
					add(f.Type)
					continue
				case name == "-" || !f.IsExported():
					continue
				case name == "":
					name = f.Name
				}
				fields = append(fields, name)
				walk(f.Type)
			}
		}
		add(t)
		slices.Sort(fields)
		s.Types[t.Name()] = fields
	}
	for _, m := range proto.Methods {
		s.Methods[m.Name] = m.Need
		walk(reflect.TypeOf(m.Params))
		walk(reflect.TypeOf(m.Result))
	}
	for _, e := range proto.Events {
		s.Events = append(s.Events, e.Name)
		walk(reflect.TypeOf(e.Data))
	}
	slices.Sort(s.Events)
	return s
}

// A window of minor 9, the last before the minors added on 15 December,
// still works with this host: every method it calls is served with the role
// it needed or a lesser one, every event it reads is sent, and every field
// it sends or reads keeps its name. testdata/minor9.json is the shape of the
// protocol at minor 9, written by shapeOf from that version's code.
func TestAWindowOfMinor9StillWorks(t *testing.T) {
	data, err := os.ReadFile("testdata/minor9.json")
	if err != nil {
		t.Fatal(err)
	}
	var then shape
	if err := json.Unmarshal(data, &then); err != nil {
		t.Fatal(err)
	}
	now := shapeOf()
	for name, need := range then.Methods {
		got, ok := now.Methods[name]
		switch {
		case !ok:
			t.Errorf("%s is gone, or renamed", name)
		case need == proto.RoleWatch && got != proto.RoleWatch:
			t.Errorf("%s needs %s now, not %s", name, got, need)
		}
	}
	for _, e := range then.Events {
		if !slices.Contains(now.Events, e) {
			t.Errorf("the event %s is gone, or renamed", e)
		}
	}
	for typ, fields := range then.Types {
		have, ok := now.Types[typ]
		if !ok {
			// A type renamed in Go keeps its wire form where its fields do:
			// the methods and events above name what carries it.
			continue
		}
		for _, f := range fields {
			if !slices.Contains(have, f) {
				t.Errorf("%s has no field %q any more", typ, f)
			}
		}
	}
}

// shapeOut names the file TestWriteShape writes: go test -run TestWriteShape
// ./ide/proto -args -shape=<file>.
var shapeOut = flag.String("shape", "", "the file to write the protocol's shape to")

// TestWriteShape writes the protocol's shape now to the file -shape names,
// for testdata/minor9.json and its like. It is run once, at the version
// whose shape is to be kept.
func TestWriteShape(t *testing.T) {
	out := *shapeOut
	if out == "" {
		t.Skip("-shape names no file")
	}
	data, err := json.MarshalIndent(shapeOf(), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}
