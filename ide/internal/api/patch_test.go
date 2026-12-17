package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// applyPatch is what a client does with a patch: old, a JSON object, made new.
func applyPatch(t *testing.T, old []byte, p *proto.Patch) map[string]any {
	t.Helper()
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(old, &obj); err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for name, v := range obj {
		var x any
		if err := json.Unmarshal(v, &x); err != nil {
			t.Fatal(err)
		}
		out[name] = x
	}
	for name, splices := range p.Splice {
		arr, ok := out[name].([]any)
		if !ok {
			t.Fatalf("%s is not an array", name)
		}
		for _, s := range splices {
			if s.At < 0 || s.At+s.Del > len(arr) {
				t.Fatalf("splice %+v out of %d", s, len(arr))
			}
			var ins []any
			for _, e := range s.Ins {
				var x any
				if err := json.Unmarshal(e, &x); err != nil {
					t.Fatal(err)
				}
				ins = append(ins, x)
			}
			arr = append(append(append([]any{}, arr[:s.At]...), ins...), arr[s.At+s.Del:]...)
		}
		out[name] = arr
	}
	for name, v := range p.Set {
		var x any
		if err := json.Unmarshal(v, &x); err != nil {
			t.Fatal(err)
		}
		out[name] = x
	}
	for _, name := range p.Unset {
		delete(out, name)
	}
	return out
}

func decoded(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Whatever two lists are, the patch between them makes the second from the
// first: elements removed, added, moved and repeated, fields added and gone.
func TestAPatchMakesTheNewAnswerFromTheOld(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	list := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("file%03d.go", r.IntN(40)) // repeats on purpose
		}
		return out
	}
	for range 2000 {
		a, b := list(r.IntN(60)), list(r.IntN(60))
		if r.IntN(2) == 0 { // mostly the same, as a status after one change
			b = slices.Clone(a)
			for range r.IntN(4) {
				if i := r.IntN(len(b) + 1); r.IntN(2) == 0 || len(b) == 0 {
					b = slices.Insert(b, i, "new.go")
				} else {
					b = slices.Delete(b, min(i, len(b)-1), min(i, len(b)-1)+1)
				}
			}
		}
		pad := make([]string, 200) // so that a patch is worth sending
		old, _ := json.Marshal(map[string]any{"changes": a, "head": "one", "gone": true, "pad": pad})
		now, _ := json.Marshal(map[string]any{"changes": b, "head": "two", "pad": pad})
		p, ok := makePatch(old, now)
		if !ok {
			continue // larger than half: sent whole
		}
		if got, want := applyPatch(t, old, p), decoded(t, now); !reflect.DeepEqual(got, want) {
			t.Fatalf("%v to %v: patched into %#v, want %#v; patch %+v", a, b, got["changes"], want["changes"], p)
		}
	}
}

func TestOnlyAnObjectThatChangedLittleIsPatched(t *testing.T) {
	if _, ok := makePatch([]byte(`[1,2]`), []byte(`[1,3]`)); ok {
		t.Error("an array was patched")
	}
	if _, ok := makePatch([]byte(`{"a":[1,2,3]}`), []byte(`{"a":[4,5,6]}`)); ok {
		t.Error("an answer that changed throughout was patched")
	}
}

// A git status of 10,000 changes that gains one comes back as that one, on the
// connection that was sent the first. A client holding something else, or
// holding it from another connection, is sent the whole answer.
func TestAnAnswerThatChangedALittleIsSentAsAPatch(t *testing.T) {
	s := New(Options{})
	status := proto.StatusResult{Head: "abc", Changes: []proto.Change{}}
	for i := range 10000 {
		status.Changes = append(status.Changes, proto.Change{Path: fmt.Sprintf("src/pkg%03d/file%04d.go", i%300, i), Worktree: "M"})
	}
	var current proto.StatusResult
	s.Handle("vcs.status", Func(func(context.Context, *Conn, proto.CheckoutParams) (proto.StatusResult, error) { return current, nil }))
	ask := func(c *client, have string) (proto.Response, int) {
		t.Helper()
		c.id++
		b, _ := json.Marshal(proto.Request{ID: c.id, Method: "vcs.status", Params: json.RawMessage(`{"projectId":"p"}`), Have: have})
		c.frame(proto.Frame{Type: proto.FrameControl, Payload: b})
		for {
			if f := c.next(); f.Type == proto.FrameControl {
				var r proto.Response
				if err := json.Unmarshal(f.Payload, &r); err != nil || r.Error != nil {
					t.Fatalf("%v %v", err, r.Error)
				}
				return r, len(f.Payload)
			}
		}
	}
	c, _ := connect(t, s, proto.RoleOwner)
	c.hello()
	current = status
	first, full := ask(c, "")
	current.Changes = slices.Insert(slices.Clone(status.Changes), 5000, proto.Change{Path: "src/new.go", Worktree: "?"})
	current.Changes[9000].Index = "M"
	second, patched := ask(c, first.Digest)
	if second.Patch == nil || second.Result != nil {
		t.Fatalf("a small change was sent whole, %d bytes", patched)
	}
	want, _ := json.Marshal(current)
	if second.Digest != proto.Digest(want) {
		t.Error("the patch does not name the new answer's digest")
	}
	if check, _ := proto.CanonicalDigest(want); second.Patch.Check != check || check == "" {
		t.Error("the patch's check is not the new answer's canonical digest")
	}
	if got := applyPatch(t, first.Result, second.Patch); !reflect.DeepEqual(got, decoded(t, want)) {
		t.Error("the patch does not make the new answer")
	}
	t.Logf("10,000 changes: %d bytes whole, %d as a patch for one added and one changed", full, patched)
	if patched > 1024 {
		t.Errorf("the patch took %d bytes", patched)
	}
	if other, _ := ask(c, "another"); other.Patch != nil || other.Result == nil {
		t.Error("a client holding another answer was sent a patch")
	}
	// After a reconnect: what the device holds came on another connection,
	// and is patched all the same.
	current.Head = "def"
	again, _ := connect(t, s, proto.RoleOwner)
	again.hello()
	held, _ := json.Marshal(proto.StatusResult{Head: "abc", Changes: current.Changes})
	fresh, size := ask(again, second.Digest)
	if fresh.Patch == nil || fresh.Result != nil {
		t.Fatal("a device that reconnected was sent the answer whole")
	}
	if got := applyPatch(t, held, fresh.Patch); got["head"] != "def" {
		t.Errorf("the patch after a reconnect made head %v", got["head"])
	}
	t.Logf("after a reconnect: %d bytes as a patch", size)
	// One that only watches holds no answer an Owner was sent.
	current.Head = "ghi"
	watch, _ := connect(t, s, proto.RoleWatch)
	watch.hello()
	if other, _ := ask(watch, fresh.Digest); other.Patch != nil || other.Result == nil {
		t.Error("a Watch connection was patched from an Owner's answer")
	}
}

// heldBytes is the heap still in use once garbage is collected.
func heldBytes() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// The answers kept to patch from are held once for the host, however many
// connections were sent them: two windows and two watching devices that each
// read the status of 48 checkouts.
func TestKeptAnswersAreHeldOnceForTheHost(t *testing.T) {
	const checkouts, size = 48, 256 << 10
	s := New(Options{})
	s.Handle("vcs.status", Func(func(_ context.Context, _ *Conn, p proto.CheckoutParams) (proto.StatusResult, error) {
		return proto.StatusResult{Head: p.Checkout, MergeMessage: strings.Repeat(p.Checkout[:1], size)}, nil
	}))
	before := heldBytes()
	for _, role := range []proto.Role{proto.RoleOwner, proto.RoleOwner, proto.RoleWatch, proto.RoleWatch} {
		c, _ := connect(t, s, role)
		c.hello()
		for i := range checkouts {
			p := proto.CheckoutParams{ProjectID: "orchard", Checkout: fmt.Sprintf("%c%d", 'a'+i%26, i)}
			if r := c.call("vcs.status", p); r.Error != nil || r.Digest == "" {
				t.Fatalf("checkout %d: %v, digest %q", i, r.Error, r.Digest)
			}
		}
	}
	// Each connection kept 8 MiB of its own as well, 38 MiB in all.
	if held := heldBytes() - before; held > maxEarlier+maxEarlier/2 {
		t.Errorf("the host holds %.1f MiB after the answers, want at most the %d MiB kept", float64(held)/(1<<20), maxEarlier>>20)
	}
}
