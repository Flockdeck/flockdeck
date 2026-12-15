package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/account"
	"github.com/jmwri/flockdeck/ide/internal/trust"
)

// desktops prints the desktops on the relay account, as devices are printed.
func (c *remoteCmd) desktops(ctx context.Context) error {
	r, err := c.do(ctx, "desktops", trust.Request{})
	if err != nil {
		return err
	}
	for _, d := range r.Desktops {
		name := fmt.Sprintf("%q", d.Name)
		if d.Self {
			name += " (this desktop)"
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
		return fmt.Errorf("there is no desktop %q on the account. Run flockdeck remote desktops for their names", ref)
	}
	d := r.Desktops[0]
	question := fmt.Sprintf("Remove %q from the account? The devices and desktops it added stay.", d.Name)
	if d.Self {
		question = fmt.Sprintf("Remove this desktop (%q) from the account? Remote access turns off and its relay sign-in is deleted. Paired devices are kept.", d.Name)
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
		fmt.Fprintln(c.out, "This desktop is off the account and remote access is off. Paired devices are kept. To join an account again: flockdeck remote enable")
		return nil
	}
	fmt.Fprintf(c.out, "Removed %q from the account.\n", d.Name)
	return nil
}

// deleteAccount deletes the relay account once the person has typed
// account.ConfirmDelete. The host refuses an account with a running
// subscription before anything is asked.
func (c *remoteCmd) deleteAccount(ctx context.Context) error {
	r, err := c.do(ctx, "delete-account", trust.Request{})
	if err != nil {
		return err
	}
	if r.Deletable == nil {
		return errors.New("Flockdeck did not say what the account holds, so nothing was deleted. Run flockdeck remote delete-account again")
	}
	fmt.Fprintln(c.out, deleteAccountText(*r.Deletable))
	fmt.Fprintf(c.out, "Type %s to delete the account: ", account.ConfirmDelete)
	line, _ := c.in.ReadString('\n')
	if strings.TrimSpace(line) != account.ConfirmDelete {
		fmt.Fprintln(c.out, "Nothing was deleted.")
		return nil
	}
	r, err = c.do(ctx, "delete-account", trust.Request{Yes: true, Confirm: account.ConfirmDelete})
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "The account is deleted, with %s. Remote access is off on this desktop, and paired devices are kept. To use remote access again: flockdeck remote enable\n", desktopCount(r.Deleted))
	return nil
}

// deleteAccountText says what deleting the account removes.
func deleteAccountText(d trust.Deletable) string {
	whose := "The relay account"
	if d.Email != "" {
		whose += " for " + d.Email
	}
	if d.Plan != "" {
		whose += " (" + d.Plan + ")"
	}
	return fmt.Sprintf("%s is deleted, with its %s, this desktop included. "+
		"Remote access turns off on each of them, and no device can reach them through the relay until they join an account again. "+
		"Paired devices are kept. This cannot be undone.", whose, desktopCount(d.Desktops))
}

func desktopCount(n int) string {
	if n == 1 {
		return "1 desktop"
	}
	return fmt.Sprintf("%d desktops", n)
}
