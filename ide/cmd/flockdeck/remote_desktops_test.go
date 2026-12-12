package main

import (
	"bufio"
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/trust"
)

// account is a host on a relay account with this computer and one other.
func onAccount(answer string) (*remoteCmd, *bytes.Buffer, *[]trust.Request) {
	var out bytes.Buffer
	var removed []trust.Request
	list := []trust.Desktop{
		{ID: "me", Name: "Desk", Self: true, Online: true},
		{ID: "lab", Name: "Lab", LastSeen: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)},
	}
	c := &remoteCmd{in: bufio.NewReader(strings.NewReader(answer)), out: &out, do: func(_ context.Context, op string, q trust.Request) (trust.Reply, error) {
		switch {
		case op == "desktops":
			return trust.Reply{Desktops: list}, nil
		case op == "remove" && !q.Yes:
			for _, d := range list {
				if d.ID == q.ID || strings.EqualFold(d.Name, q.ID) || (q.ID == "" && d.Self) {
					return trust.Reply{Desktops: []trust.Desktop{d}}, nil
				}
			}
		case op == "remove":
			removed = append(removed, q)
			return trust.Reply{Left: q.ID == "me"}, nil
		case op == "delete-account" && !q.Yes:
			return trust.Reply{Deletable: &trust.Deletable{Email: "j***@example.com", Plan: "Pro", Desktops: len(list)}}, nil
		case op == "delete-account":
			removed = append(removed, q)
			return trust.Reply{Deleted: len(list)}, nil
		case op == "join-code":
			return trust.Reply{JoinCode: &trust.JoinCode{Code: "ABCD-EFGH", Expires: time.Date(2026, 12, 11, 10, 0, 0, 0, time.Local)}}, nil
		}
		return trust.Reply{}, nil
	}}
	return c, &out, &removed
}

func TestRemoteDesktops(t *testing.T) {
	c, out, _ := onAccount("")
	if err := c.run(context.Background(), "desktops", nil, trust.Request{}, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Desk" (this desktop)`, "online", "Lab", "last seen"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
}

// Nothing is removed until the person says yes, and the question says what
// goes and what stays.
func TestRemoteRemoveAsksFirst(t *testing.T) {
	c, out, removed := onAccount("n\n")
	if err := c.run(context.Background(), "remove", []string{"lab"}, trust.Request{}, false); err != nil || len(*removed) != 0 {
		t.Fatal(err, *removed)
	}
	if !strings.Contains(out.String(), `Remove "Lab"`) || !strings.Contains(out.String(), "Nothing was removed.") {
		t.Fatal(out)
	}

	c, out, removed = onAccount("y\n")
	if err := c.run(context.Background(), "remove", []string{"lab"}, trust.Request{}, false); err != nil {
		t.Fatal(err)
	}
	if len(*removed) != 1 || (*removed)[0].ID != "lab" || !strings.Contains(out.String(), `Removed "Lab" from the account.`) {
		t.Fatal(*removed, out)
	}
}

// No name is this computer, which leaves with its credential and its remote
// access, and keeps its paired devices.
func TestRemoteRemoveThisComputer(t *testing.T) {
	c, out, removed := onAccount("y\n")
	if err := c.run(context.Background(), "remove", nil, trust.Request{}, false); err != nil {
		t.Fatal(err)
	}
	if len(*removed) != 1 || (*removed)[0].ID != "me" {
		t.Fatal(*removed)
	}
	for _, want := range []string{"This desktop is off the account", "Paired devices are kept", "flockdeck remote enable"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
}

func TestRemoteRemoveTakesOneName(t *testing.T) {
	unmarked(t)
	if code, out := command(t, "", "remove", "a", "b"); code != 2 || !strings.Contains(out, `remove takes no argument "b"`) {
		t.Error("two names:", out)
	}
}

// The account goes only when the word is typed, and the text says what goes
// with it before anything is asked.
func TestRemoteDeleteAccountAsksForTheWord(t *testing.T) {
	for _, typed := range []string{"\n", "y\n", "yes\n"} {
		c, out, deleted := onAccount(typed)
		if err := c.run(context.Background(), "delete-account", nil, trust.Request{}, false); err != nil || len(*deleted) != 0 {
			t.Fatal(typed, err, *deleted)
		}
		if !strings.Contains(out.String(), "Nothing was deleted.") {
			t.Fatal(out)
		}
	}
	c, out, deleted := onAccount("delete\n")
	if err := c.run(context.Background(), "delete-account", nil, trust.Request{}, false); err != nil {
		t.Fatal(err)
	}
	if len(*deleted) != 1 || (*deleted)[0].Confirm != "delete" {
		t.Fatal(*deleted)
	}
	for _, want := range []string{"for j***@example.com (Pro)", "its 2 desktops, this desktop included", "Type delete", "The account is deleted, with 2 desktops."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
}

// join-code prints the code, when it expires, the command for the other
// desktop, and on a screen the code as a QR code for a phone to carry.
func TestRemoteJoinCode(t *testing.T) {
	c, out, _ := onAccount("")
	if err := c.run(context.Background(), "join-code", nil, trust.Request{}, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Join code ABCD-EFGH", "expires at 10:00", "FLOCKDECK_REMOTE_JOIN=ABCD-EFGH flockdeck remote enable"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
	if strings.Contains(out.String(), "█") {
		t.Error("a code drawn when the output is not a screen")
	}
	out.Reset()
	c.qr = true
	if err := c.run(context.Background(), "join-code", nil, trust.Request{}, false); err != nil {
		t.Fatal(err)
	}
	if code, err := drawQR("ABCD-EFGH"); err != nil || !strings.Contains(out.String(), code) {
		t.Fatal(out.String(), err)
	}
}
