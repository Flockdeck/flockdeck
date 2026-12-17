package apitest

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// noted is a test whose errors are kept, not failed on.
type noted struct {
	testing.TB
	said []string
}

func (n *noted) Errorf(format string, args ...any) {
	n.said = append(n.said, fmt.Sprintf(format, args...))
}

// A method that fails with an uncoded error, which a person reads as
// "something went wrong", fails the test that calls it, unless the test
// means a fault; a coded refusal does not.
func TestAnUncodedErrorFailsTheTestThatMeetsIt(t *testing.T) {
	srv := api.New(api.Options{})
	srv.Handle("projects.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Empty, error) {
		return proto.Empty{}, errors.New("the model is not downloaded")
	}))
	srv.Handle("providers.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Empty, error) {
		return proto.Empty{}, api.Errorf(proto.CodeConflict, "the model is not downloaded")
	}))
	n := &noted{TB: t}
	c := Connect(n, srv, context.Background(), proto.RoleOwner)
	c.Call("providers.list", proto.Empty{}, nil)
	if len(n.said) != 0 {
		t.Errorf("a coded refusal failed the test: %q", n.said)
	}
	c.Call("projects.list", proto.Empty{}, nil)
	if len(n.said) != 1 {
		t.Errorf("an uncoded error passed: %q", n.said)
	}
	c.Faults = true
	c.Call("projects.list", proto.Empty{}, nil)
	if len(n.said) != 1 {
		t.Errorf("a fault the test means failed it: %q", n.said)
	}
}
