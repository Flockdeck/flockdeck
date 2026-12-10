package trust

import (
	"context"
	"errors"
	"testing"
)

type fakeDesktops struct {
	removed []string
	local   bool
}

func (f *fakeDesktops) Desktops(context.Context) ([]Desktop, error) {
	return []Desktop{{ID: "me", Name: "Desk", Self: true}}, nil
}
func (f *fakeDesktops) Find(_ context.Context, ref string) (Desktop, error) {
	if ref != "" && ref != "me" {
		return Desktop{}, errors.New("no such desktop")
	}
	return Desktop{ID: "me", Name: "Desk", Self: true}, nil
}
func (f *fakeDesktops) Remove(ctx context.Context, id string) (bool, error) {
	f.removed, f.local = append(f.removed, id), IsLocal(ctx)
	return true, nil
}

// Remove without yes names what it would remove, so the command can ask; with
// yes it removes, as this computer. A command holding host.lock has no relay
// to ask.
func TestDesktopCommands(t *testing.T) {
	f := &fakeDesktops{}
	c := &Control{Desktops: f}
	ctx := context.Background()
	r, err := c.Do(ctx, "desktops", Request{})
	if err != nil || len(r.Desktops) != 1 || r.Desktops[0].Name != "Desk" {
		t.Fatal(r, err)
	}
	r, err = c.Do(ctx, "remove", Request{})
	if err != nil || len(r.Desktops) != 1 || !r.Desktops[0].Self || f.removed != nil {
		t.Fatal(r, err, f.removed)
	}
	r, err = c.Do(ctx, "remove", Request{ID: "me", Yes: true})
	if err != nil || !r.Left || len(f.removed) != 1 || !f.local {
		t.Fatal(r, err, f.removed, f.local)
	}
	for _, op := range []string{"desktops", "remove"} {
		if _, err := (&Control{}).Do(ctx, op, Request{Yes: true}); !errors.Is(err, ErrNoHost) {
			t.Error(op, err)
		}
	}
}
