package api

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// everyMethod is a server with every method of proto.Methods handled: each
// handler decodes its params into the method's own params type, as Func does,
// and notes that it ran.
func everyMethod() (*Server, func() []string) {
	s := New(Options{})
	var mu sync.Mutex
	var ran []string
	for _, m := range proto.Methods {
		if m.Name == "hello" {
			continue
		}
		params := reflect.TypeOf(m.Params)
		s.Handle(m.Name, func(_ context.Context, _ *Conn, raw json.RawMessage) (any, error) {
			mu.Lock()
			ran = append(ran, m.Name)
			mu.Unlock()
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, reflect.New(params).Interface()); err != nil {
					return nil, Errorf(proto.CodeInvalid, "bad params")
				}
			}
			return proto.Empty{}, nil
		})
	}
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), ran...)
	}
}

// FuzzWatchReachesOnlyWatchMethods feeds a device's requests, one per line,
// to a server that handles every method, as a watching device and then as an
// Owner. On a watching device no method that needs an Owner may run, however
// the request is spelled, and either connection must end once its input
// does. An Owner's decodes every method's params on the way.
func FuzzWatchReachesOnlyWatchMethods(f *testing.F) {
	hello := `{"id":1,"method":"hello","params":{"major":` + strconv.Itoa(proto.Major) + `}}`
	var all bytes.Buffer
	all.WriteString(hello)
	for i, m := range proto.Methods {
		params, _ := json.Marshal(m.Params)
		req, _ := json.Marshal(proto.Request{ID: uint64(i + 2), Method: m.Name, Params: params})
		all.WriteString("\n")
		all.Write(req)
	}
	f.Add(all.Bytes())
	f.Add([]byte(hello + "\n" + `{"id":2,"method":"files.write ","params":{}}` + "\n" + `{"id":3,"method":"FILES.WRITE"}` + "\n" + `{"id":4,"method":"files.write\u0000"}`))
	f.Add([]byte(hello + "\n" + `{"id":2,"method":"files.write","method":"files.read","params":{}}`))
	f.Add([]byte(`{"id":1,"method":"hello","params":{"major":` + strconv.Itoa(proto.Major) + `,"role":"owner"}}` + "\n" + `{"id":2,"method":"files.write"}`))
	f.Add([]byte(hello + "\n" + `{"id":2,"method":"vcs.diff","params":{"path":` + `"` + string(bytes.Repeat([]byte("a/"), 100)) + `"}}`))
	need := map[string]proto.Role{}
	for _, m := range proto.Methods {
		need[m.Name] = m.Need
	}
	f.Fuzz(func(t *testing.T, input []byte) {
		var msgs [][]byte
		for _, line := range bytes.Split(input, []byte("\n")) {
			b, err := proto.Frame{Type: proto.FrameControl, Payload: line}.Encode()
			if err != nil {
				return
			}
			msgs = append(msgs, b)
		}
		for _, role := range []proto.Role{proto.RoleWatch, proto.RoleOwner} {
			s, ran := everyMethod()
			p := &script{s: s, msgs: slices.Clone(msgs)}
			served := make(chan struct{})
			go func() { defer close(served); _ = s.ServeConn(context.Background(), p, role) }()
			select {
			case <-served:
			case <-time.After(10 * time.Second):
				t.Fatalf("the %s connection did not end with its input", role)
			}
			for _, name := range ran() {
				if role == proto.RoleWatch && need[name] != proto.RoleWatch {
					t.Fatalf("a watching device ran %s, which needs %s", name, need[name])
				}
			}
		}
	})
}
