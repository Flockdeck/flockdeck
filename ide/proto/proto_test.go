package proto_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestFrameRoundTrip(t *testing.T) {
	for _, f := range []proto.Frame{
		{Type: proto.FrameControl, Payload: []byte(`{"id":1,"method":"hello"}`)},
		{Type: proto.FrameData, Stream: 7, Payload: make([]byte, proto.MaxData)},
		proto.Window(7, proto.StreamWindow),
		{Type: proto.FrameClose, Stream: 1<<32 - 1},
		{Type: proto.FrameReset, Stream: 2, Payload: []byte(`{"code":"git","message":"x"}`)},
	} {
		b, err := f.Encode()
		if err != nil {
			t.Fatalf("type %d: %v", f.Type, err)
		}
		got, err := proto.Decode(b)
		if err != nil {
			t.Fatalf("type %d: %v", f.Type, err)
		}
		if got.Type != f.Type || got.Stream != f.Stream || !bytes.Equal(got.Payload, f.Payload) {
			t.Errorf("type %d came back as type %d stream %d", f.Type, got.Type, got.Stream)
		}
	}
	if n := proto.Window(1, 4096).Credit(); n != 4096 {
		t.Errorf("credit = %d", n)
	}
}

func TestFrameLayout(t *testing.T) {
	b, err := proto.Frame{Type: proto.FrameData, Stream: 0x01020304, Payload: []byte("a")}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{2, 1, 2, 3, 4, 'a'}; !bytes.Equal(b, want) {
		t.Errorf("encoded %v, want %v", b, want)
	}
}

func TestBadFramesAreRefused(t *testing.T) {
	for name, f := range map[string]proto.Frame{
		"unknown type":        {Type: 9, Stream: 1},
		"control on a stream": {Type: proto.FrameControl, Stream: 1},
		"data on stream 0":    {Type: proto.FrameData},
		"data too large":      {Type: proto.FrameData, Stream: 1, Payload: make([]byte, proto.MaxData+1)},
		"control too large":   {Type: proto.FrameControl, Payload: make([]byte, proto.MaxControl+1)},
		"short window":        {Type: proto.FrameWindow, Stream: 1, Payload: []byte{1}},
		"close with payload":  {Type: proto.FrameClose, Stream: 1, Payload: []byte{1}},
	} {
		if _, err := f.Encode(); !errors.Is(err, proto.ErrFrame) {
			t.Errorf("%s: Encode = %v", name, err)
		}
		raw := append([]byte{f.Type, 0, 0, 0, byte(f.Stream)}, f.Payload...)
		if _, err := proto.Decode(raw); !errors.Is(err, proto.ErrFrame) {
			t.Errorf("%s: Decode = %v", name, err)
		}
	}
	if _, err := proto.Decode([]byte{1, 0, 0, 0}); !errors.Is(err, proto.ErrFrame) {
		t.Errorf("short header: %v", err)
	}
}

func TestRoles(t *testing.T) {
	for _, c := range []struct {
		have, need proto.Role
		want       bool
	}{
		{proto.RoleOwner, proto.RoleOwner, true},
		{proto.RoleOwner, proto.RoleWatch, true},
		{proto.RoleWatch, proto.RoleWatch, true},
		{proto.RoleWatch, proto.RoleOwner, false},
		{"", proto.RoleWatch, false},
		{proto.RoleOwner, "", false},
	} {
		if got := c.have.Allows(c.need); got != c.want {
			t.Errorf("%q allows %q = %v", c.have, c.need, got)
		}
	}
}

// Only the methods that read are open to a watch connection (the release
// notes among them), and the push methods, with which it changes its own
// notifications and nothing else (the host checks whose).
func TestMethodTable(t *testing.T) {
	watch := map[string]bool{
		"hello": true, "events.want": true, "projects.list": true, "files.tree": true, "files.read": true, "files.search": true, "files.names": true, "files.find": true, "files.todos": true,
		"history.list": true, "history.folder": true, "history.read": true,
		"term.attach": true, "term.list": true, "runs.list": true, "sessions.list": true, "sessions.stats": true, "requests.list": true, "vcs.status": true, "vcs.diff": true,
		"vcs.log": true, "vcs.show": true, "vcs.compareBranches": true, "vcs.worktreeDiff": true, "vcs.branchSummary": true, "vcs.patch": true, "vcs.blame": true, "vcs.lineLog": true, "vcs.fileAt": true, "vcs.branches": true, "vcs.repos": true,
		"checks.get": true, "lsp.status": true, "checks.output": true, "team.tree": true, "usage.get": true, "limits.get": true, "devices.list": true,
		"push.status": true, "push.subscribe": true, "push.unsubscribe": true, "push.set": true, "push.test": true, "push.showing": true,
		"app.whatsNew": true,
	}
	seen := map[string]bool{}
	for _, m := range proto.Methods {
		if seen[m.Name] {
			t.Errorf("%s is listed twice", m.Name)
		}
		seen[m.Name] = true
		want := proto.RoleOwner
		if watch[m.Name] {
			want = proto.RoleWatch
		}
		if m.Need != want {
			t.Errorf("%s needs %q, want %q", m.Name, m.Need, want)
		}
		if (m.Params == nil) != (m.Result == nil) {
			t.Errorf("%s defines only one of params and result", m.Name)
		}
	}
}

func TestResponseCarriesError(t *testing.T) {
	b, err := json.Marshal(proto.Response{ID: 3, Error: &proto.Error{Code: proto.CodeConflict, Message: "changed"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"id":3,"error":{"code":"conflict","message":"changed"}}`; string(b) != want {
		t.Errorf("%s", b)
	}
}

// The method table in docs/channel.md (4.9) names every method with the role
// it needs, and nothing else.
func TestChannelDocListsEveryMethod(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "docs", "channel.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	start := strings.Index(doc, "### 4.9 Methods and roles")
	if start < 0 {
		t.Fatal("channel.md has no section 4.9 Methods and roles")
	}
	doc = doc[start:]
	if end := strings.Index(doc, "\n## "); end >= 0 {
		doc = doc[:end]
	}
	row := regexp.MustCompile("(?m)^\\| `([a-zA-Z.]+)` \\| (Owner|Watch) \\|")
	listed := map[string]proto.Role{}
	for _, m := range row.FindAllStringSubmatch(doc, -1) {
		listed[m[1]] = proto.Role(strings.ToLower(m[2]))
	}
	for _, m := range proto.Methods {
		got, ok := listed[m.Name]
		switch {
		case !ok:
			t.Errorf("%s is not in channel.md 4.9", m.Name)
		case got != m.Need:
			t.Errorf("channel.md gives %s the role %s, the host needs %s", m.Name, got, m.Need)
		}
		delete(listed, m.Name)
	}
	for name := range listed {
		t.Errorf("channel.md 4.9 lists %s, which is no method", name)
	}
}

// The browser writes a patched answer again in this form to check it, so the
// two must agree byte for byte. web/test/patch.test.ts has the same vector:
// keys outside the BMP sort by code point, U+2028 is escaped and -0 kept.
const canonicalIn = "{\"b\":[1,\"<&> é\U0001F600\\\"\\\\\\n\\u0001\",2.50,-0,1e21,1.5e-7],\"a\":{\"z\":true,\"y\":null,\"\U0001F600\":1,\"ﬁ\":2,\"e\":3},\"n\":12345678}"

// Numbers are written as ECMAScript's Number::toString writes them: the
// shortest form that reads back, with an exponent below 1e-6 and from 1e21,
// written e-7 and e+21. web/test/patch.test.ts has the same cases.
var canonicalNumbers = []struct{ in, out string }{
	{"1e-7", "1e-7"},
	{"1e21", "1e+21"},
	{"123e-20", "1.23e-18"},
	{"-0", "-0"},
	{"0.1", "0.1"},
	{"5e-324", "5e-324"},
	{"1.7976931348623157e308", "1.7976931348623157e+308"},
	{"1e-6", "0.000001"},
	{"9.999999999999999e20", "999999999999999900000"},
}

func TestCanonicalNumbersAreWhatABrowserWrites(t *testing.T) {
	for _, c := range canonicalNumbers {
		got, err := proto.CanonicalDigest([]byte(c.in))
		if err != nil {
			t.Fatal(err)
		}
		if want := proto.Digest([]byte(c.out)); got != want {
			t.Errorf("%s is not written %s", c.in, c.out)
		}
	}
}

func TestCanonicalDigestIsWhatABrowserWrites(t *testing.T) {
	got, err := proto.CanonicalDigest([]byte(canonicalIn))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"a\":{\"e\":3,\"y\":null,\"z\":true,\"ﬁ\":2,\"\U0001F600\":1},\"b\":[1,\"<&>\\u2028é\U0001F600\\\"\\\\\\n\\u0001\",2.5,-0,1e+21,1.5e-7],\"n\":12345678}"
	if got != proto.Digest([]byte(want)) || got != "ujehDLR0KTNlmnTYXDRkwg" {
		t.Errorf("got %s for %s", got, want)
	}
}

// An event whose data only owner methods return goes to Owner connections
// only: a Watch device would otherwise hear what it may not ask for. Data a
// Watch method returns, whole or inside its answer, may go to everyone.
func TestAnEventOnlyOwnersMayReadIsOwnersOnly(t *testing.T) {
	readable := map[reflect.Type]bool{}
	var reach func(reflect.Type)
	reach = func(rt reflect.Type) {
		if readable[rt] {
			return
		}
		readable[rt] = true
		switch rt.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			reach(rt.Elem())
		case reflect.Struct:
			for i := range rt.NumField() {
				reach(rt.Field(i).Type)
			}
		}
	}
	ownerOnly := map[reflect.Type]bool{}
	for _, m := range proto.Methods {
		if m.Need == proto.RoleWatch {
			reach(reflect.TypeOf(m.Result))
		} else {
			ownerOnly[reflect.TypeOf(m.Result)] = true
		}
	}
	for _, e := range proto.Events {
		rt := reflect.TypeOf(e.Data)
		if !ownerOnly[rt] || readable[rt] {
			continue
		}
		if o, ok := e.Data.(interface{ OwnersOnly() bool }); !ok || !o.OwnersOnly() {
			t.Errorf("%s carries %s, which only owner methods return, and is not OwnersOnly", e.Name, rt.Name())
		}
	}
}
