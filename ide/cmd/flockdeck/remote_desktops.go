package main

import (
	"context"
	"fmt"

	"github.com/jmwri/flockdeck/ide/internal/trust"
)

// desktops prints the computers on the relay account, as devices are printed.
func (c *remoteCmd) desktops(ctx context.Context) error {
	r, err := c.do(ctx, "desktops", trust.Request{})
	if err != nil {
		return err
	}
	for _, d := range r.Desktops {
		name := fmt.Sprintf("%q", d.Name)
		if d.Self {
			name += " (this computer)"
		}
		state := "online"
		switch {
		case d.Online:
		case d.LastSeen.IsZero():
			state = "never seen"
		default:
			state = "last seen " + d.LastSeen.Local().Format("2 Jan 15:04")
		}
		fmt.Fprintf(c.out, "%s  %s  %s\n", d.ID, name, state)
	}
	return nil
}

// removeDesktop takes a desktop off the account once the person says yes; ref
// is its id or name, and empty for this computer.
func (c *remoteCmd) removeDesktop(ctx context.Context, ref string) error {
	r, err := c.do(ctx, "remove", trust.Request{ID: ref})
	if err != nil {
		return err
	}
	if len(r.Desktops) != 1 {
		return fmt.Errorf("there is no desktop %q on the account", ref)
	}
	d := r.Desktops[0]
	question := fmt.Sprintf("Remove %q from the account? The devices and desktops it added stay.", d.Name)
	if d.Self {
		question = fmt.Sprintf("Remove this computer (%q) from the account? Remote access turns off and its relay credential is deleted. Paired devices are kept.", d.Name)
	}
	if !c.yes(question) {
		fmt.Fprintln(c.out, "Nothing was removed.")
		return nil
	}
	r, err = c.do(ctx, "remove", trust.Request{ID: d.ID, Yes: true})
	if err != nil {
		return err
	}
	if r.Left {
		fmt.Fprintln(c.out, "This computer is off the account and remote access is off. Paired devices are kept. To join an account again: flockdeck remote enable")
		return nil
	}
	fmt.Fprintf(c.out, "Removed %q from the account.\n", d.Name)
	return nil
}
