package trust

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/secure"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A connection with neither the local mark nor a paired device may call no
// devices method, not even the ones a watch device may.
func TestDevicesMethodsNeedACaller(t *testing.T) {
	g := grantSetup(t)
	anon := g.connect(context.Background())
	n := 0
	for _, m := range proto.Methods {
		if !strings.HasPrefix(m.Name, "devices.") {
			continue
		}
		n++
		if e := anon.Call(m.Name, nil, nil); !refused(e) {
			t.Errorf("%s without a device: %v", m.Name, e)
		}
	}
	if n == 0 {
		t.Fatal("no devices methods in proto.Methods")
	}
	if _, err := Caller(context.Background()); err == nil {
		t.Error("Caller accepted a bare context")
	}
	if IsLocal(context.Background()) {
		t.Error("a bare context is local")
	}
}

// The computer needs no confirmation, so asking it for a challenge is an error
// rather than a way to mint a nonce.
func TestShellGetsNoGrantChallenge(t *testing.T) {
	g := grantSetup(t)
	shell := g.connect(Local(context.Background()))
	if !IsLocal(Local(context.Background())) {
		t.Fatal("Local is not local")
	}
	e := shell.Call("devices.grantChallenge", proto.GrantChallengeParams{Method: "devices.setRole"}, nil)
	if e == nil || e.Code != proto.CodeInvalid {
		t.Fatal(e)
	}
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	if len(g.s.nonces) != 0 {
		t.Fatal("a nonce was made for the shell")
	}
}

func TestIsOwnerOnlyForVerifiedOwners(t *testing.T) {
	f := setup(t)
	_, owner := f.device("Owner", proto.RoleOwner)
	_, watch := f.device("Watch", proto.RoleWatch)
	if !f.s.IsOwner(owner) {
		t.Error("verified owner is not an owner")
	}
	if f.s.IsOwner(watch) || f.s.IsOwner("nobody") || f.s.IsOwner("") || f.s.IsOwner(Shell) {
		t.Error("a non-owner counted as owner")
	}
	p, pend := f.paired("Pending")
	_ = p
	if f.s.IsOwner(pend.ID) {
		t.Error("a pending device counted as owner")
	}
}

func TestForbiddenIsAudited(t *testing.T) {
	f := setup(t)
	f.s.Forbidden(proto.RoleWatch, "files.write")
	f.s.Forbidden(proto.RoleWatch, "files.write")
	f.s.audit.Close()
	lines, err := f.s.audit.List(Filter{Action: ActionRefused})
	if err != nil || len(lines) == 0 {
		t.Fatal(lines, err)
	}
	l := lines[0]
	if l.Target != "files.write" || l.Outcome != "role_watch" {
		t.Fatalf("%+v", l)
	}
}

func TestRenameUnknownDevice(t *testing.T) {
	f := setup(t)
	if err := f.s.Rename("nope", "x", Shell); err == nil {
		t.Fatal("renamed a device that is not there")
	}
	if err := f.s.SetPush("nope", &PushSub{Endpoint: "https://push.example/a"}); err == nil {
		t.Fatal("subscribed a device that is not there")
	}
}

// A rename reads the caller's role again: one from a device made Watch, or
// revoked, since its call began is refused.
func TestRenameIsForTheShellAndOwners(t *testing.T) {
	f := setup(t)
	_, owner := f.device("Owner", proto.RoleOwner)
	_, watch := f.device("Watch", proto.RoleWatch)
	for _, by := range []string{watch, "", "stranger"} {
		if err := f.s.Rename(watch, "Mine now", by); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("by %q: %v", by, err)
		}
	}
	if err := f.s.Rename(watch, "Phone", owner); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetRole(owner, proto.RoleWatch, Shell, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Rename(watch, "Mine now", owner); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("by an Owner made Watch: %v", err)
	}
	if err := f.s.Rename(watch, "Tablet", Shell); err != nil {
		t.Fatal(err)
	}
	list, _ := f.s.List()
	for _, d := range list {
		if d.ID == watch && d.Name != "Tablet" {
			t.Errorf("named %q, want Tablet", d.Name)
		}
	}
}

func TestSetRoleRefusals(t *testing.T) {
	f := setup(t)
	_, owner := f.device("Owner", proto.RoleOwner)
	_, watch := f.device("Watch", proto.RoleWatch)
	_, pend := f.paired("Pending")
	for name, c := range map[string]struct {
		id   string
		role proto.Role
		by   string
		want error
	}{
		"unknown role":        {watch, "admin", Shell, ErrNotAllowed},
		"empty role":          {watch, "", Shell, ErrNotAllowed},
		"unknown role, owner": {watch, "root", owner, ErrNotAllowed},
		"by a watch device":   {watch, proto.RoleOwner, watch, ErrNotAllowed},
		"by nobody":           {watch, proto.RoleOwner, "", ErrNotAllowed},
		"by a stranger":       {watch, proto.RoleOwner, "stranger", ErrNotAllowed},
		"unknown device":      {"nope", proto.RoleOwner, Shell, ErrNoDevice},
		"pending device":      {pend.ID, proto.RoleOwner, owner, ErrNoDevice},
	} {
		if err := f.s.SetRole(c.id, c.role, c.by, ""); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if got := f.s.byRole(watch); got != proto.RoleWatch {
		t.Errorf("watch device is now %q", got)
	}
}

// A device whose stored role is neither Owner nor Watch (an edited file) gets
// no connection, and neither does a key the store does not hold.
func TestAdmitRefusals(t *testing.T) {
	f := setup(t)
	f.added("odd", "superuser", Shell, Shell)
	if _, err := f.s.Admit(secure.PublicKeys{MLDSA: []byte("odd")}, nopCloser{}); err == nil {
		t.Error("admitted a device with an unknown role")
	}
	if _, err := f.s.Admit(secure.PublicKeys{MLDSA: []byte("stranger")}, nopCloser{}); !errors.Is(err, ErrNoDevice) {
		t.Errorf("unknown key: %v", err)
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func (s *Store) byRole(id string) proto.Role {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findLocked(id).Role
}
