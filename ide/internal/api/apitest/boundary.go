package apitest

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Boundary is params from a broken or hostile client, named for the rule
// they break.
type Boundary struct {
	Name   string
	Params any
	// Early is set when decoding the params fails, so that the method is
	// refused before its handler looks at anything: it must start nothing.
	Early bool
}

// hugeString is under the 1 MiB a request may be, with room for the rest.
var hugeString = strings.Repeat("a", 512<<10)

// hugeList is as long as fits in a request of short items.
const hugeList = 100_000

// strange are strings no well-behaved client sends: unknown enum values,
// paths that leave the checkout, a git option where a name goes, a NUL.
// Option is the git option among them, and Pwned the file it would make.
const (
	Option = "--upload-pack=touch " + Pwned
	Pwned  = "pwned"
)

var strange = map[string]string{
	"unknown":         "zzz-unknown",
	"parent path":     "../../outside",
	"absolute path":   "/etc/passwd",
	"drive path":      `C:\Windows\win.ini`,
	"share path":      `\\server\share\x`,
	"option":          Option,
	"nul":             "a\x00b",
	"newline":         "a\nb",
	"empty":           "",
	"only whitespace": " ",
}

// Boundaries is params for method, as proto.Methods types them, that each
// break one rule: not an object, empty, and for each field a value of the
// wrong type, a huge one, and the strange strings, numbers and lists. good
// holds a value, by JSON name, for the fields the others keep, such as a real
// project or terminal id, so that each broken field reaches as far as it can.
func Boundaries(t testing.TB, method string, good map[string]any) []Boundary {
	t.Helper()
	var params any
	for _, m := range proto.Methods {
		if m.Name == method {
			params = m.Params
		}
	}
	if params == nil {
		t.Fatalf("no method %s", method)
	}
	base := map[string]any{}
	fields := fieldsOf(reflect.TypeOf(params))
	for name := range fields {
		if v, ok := good[name]; ok {
			base[name] = v
		}
	}
	out := []Boundary{
		{"a string, not an object", "x", true},
		{"a number, not an object", 1, true},
		{"a list, not an object", []any{}, true},
		{"null", nil, false},
		{"empty", map[string]any{}, false},
		{"good", base, false},
	}
	with := func(name, field string, v any) {
		p := make(map[string]any, len(base)+1)
		for k, w := range base {
			p[k] = w
		}
		p[field] = v
		out = append(out, Boundary{fmt.Sprintf("%s: %s", field, name), p, name == "wrong type"})
	}
	for field, typ := range fields {
		for name, v := range valuesFor(typ) {
			with(name, field, v)
		}
	}
	return out
}

// Shape is the kinds of field params has, such as "bool slice string": two
// methods of one shape are sent the same kinds of boundary values.
func Shape(params any) string {
	kinds := map[string]bool{}
	for _, typ := range fieldsOf(reflect.TypeOf(params)) {
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		kinds[typ.Kind().String()] = true
	}
	return strings.Join(slices.Sorted(maps.Keys(kinds)), " ")
}

// fieldsOf is the JSON fields of a struct type, embedded structs' included.
func fieldsOf(typ reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	if typ.Kind() != reflect.Struct {
		return out
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if tag == "-" || !f.IsExported() {
			continue
		}
		if f.Anonymous && tag == "" {
			for k, v := range fieldsOf(f.Type) {
				out[k] = v
			}
			continue
		}
		if tag == "" {
			tag = f.Name
		}
		out[tag] = f.Type
	}
	return out
}

// valuesFor is the boundary values for a field of typ, by name.
func valuesFor(typ reflect.Type) map[string]any {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	out := map[string]any{}
	switch typ.Kind() {
	case reflect.String:
		out["wrong type"] = 12345
		out["huge"] = hugeString
		for name, s := range strange {
			out[name] = s
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		out["wrong type"] = "x"
		out["negative"] = -1
		out["huge"] = int64(1) << 62
		out["out of range"] = json.Number("1e300")
		out["fraction"] = 0.5
	case reflect.Bool:
		out["wrong type"] = "x"
	case reflect.Slice, reflect.Array:
		out["wrong type"] = "x"
		elem := typ.Elem()
		for elem.Kind() == reflect.Pointer {
			elem = elem.Elem()
		}
		if elem.Kind() == reflect.String {
			out["huge"] = make([]string, hugeList)
			out["strange items"] = []string{strange["parent path"], strange["absolute path"], strange["drive path"], strange["option"], strange["nul"], ""}
		} else {
			out["huge"] = make([]struct{}, hugeList)
			out["null items"] = []any{nil, nil}
		}
	case reflect.Map:
		out["wrong type"] = "x"
		big := make(map[string]string, hugeList/4)
		for i := range hugeList / 4 {
			big[fmt.Sprint(i)] = ""
		}
		out["huge"] = big
	case reflect.Struct:
		out["wrong type"] = "x"
		out["empty"] = map[string]any{}
	default:
		out["wrong type"] = "x"
	}
	return out
}

// Survives sends method each of bs and fails the test on an internal error,
// which a panic or an unhandled case gives. A connection that stops
// answering fails it in Call. after, when not nil, runs after each call with
// its error, nil when the call was taken, so that a test can check that a
// refusal started nothing.
func (c *Client) Survives(method string, bs []Boundary, after func(b Boundary, e *proto.Error)) {
	c.t.Helper()
	for _, b := range bs {
		e := c.Call(method, b.Params, nil)
		if e != nil && e.Code == proto.CodeInternal {
			c.t.Errorf("%s, %s: internal error %+v", method, b.Name, e)
		}
		if after != nil {
			after(b, e)
		}
	}
}
