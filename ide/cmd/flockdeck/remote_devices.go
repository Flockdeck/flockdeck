package main

// The device commands of flockdeck remote: list, role, revoke and notices.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

func (c *remoteCmd) devices(ctx context.Context) ([]trust.Info, error) {
	r, err := c.do(ctx, "list", trust.Request{})
	return r.Devices, err
}

func roleName(r proto.Role) string {
	if r == proto.RoleOwner {
		return "Owner"
	}
	return "Watch"
}

// roleWithArticle is the role as a sentence says it: an Owner, or Watch.
func roleWithArticle(r proto.Role) string {
	if r == proto.RoleOwner {
		return "an Owner"
	}
	return "Watch"
}

func (c *remoteCmd) list(devices []trust.Info) {
	if len(devices) == 0 {
		fmt.Fprintln(c.out, "No paired devices. To pair one: flockdeck remote pair")
	}
	for _, d := range devices {
		state := roleName(d.Role)
		if d.Pending {
			state = "not verified"
		}
		seen := d.LastSeen
		if seen == "" {
			seen = "never"
		}
		fmt.Fprintf(c.out, "%s  %q  %s  added %s  last seen %s\n", d.ID, d.Name, state, d.AddedAt.Local().Format("2 Jan 15:04"), seen)
	}
}

// find names one device, by id or by name.
func (c *remoteCmd) find(ctx context.Context, name string) (trust.Info, error) {
	devices, err := c.devices(ctx)
	if err != nil {
		return trust.Info{}, err
	}
	for _, d := range devices {
		if name != "" && (d.ID == name || strings.EqualFold(d.Name, name)) {
			return d, nil
		}
	}
	c.list(devices)
	if name == "" {
		return trust.Info{}, errors.New("say which device, by the name or id listed above")
	}
	return trust.Info{}, fmt.Errorf("there is no device %q. Use a name or id listed above", name)
}

func (c *remoteCmd) role(ctx context.Context, name string, role proto.Role) error {
	if role != proto.RoleOwner && role != proto.RoleWatch {
		return fmt.Errorf("the role is owner or watch, not %q", role)
	}
	d, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	q := trust.Request{ID: d.ID, Role: role}
	if role == proto.RoleOwner && d.NeedsCode {
		// Paired by email: the code is compared here before it can act, by a
		// person, as verify's is.
		if !c.terminal {
			return errors.New("a device paired by email becomes an Owner only after you compare its safety code, which needs a terminal. Run this in a terminal")
		}
		if len(d.SafetyCode) != 8 {
			return errors.New("the safety code could not be shown. Run this on the desktop itself")
		}
		fmt.Fprintf(c.out, "%q paired by email. Compare the safety code it shows with this one:\n", d.Name)
		c.code([8]string(d.SafetyCode))
		if !c.yes("Does the device show the same code?") {
			return fmt.Errorf("%s stays Watch", d.Name)
		}
		q.Fingerprint = d.Fingerprint
	}
	if _, err := c.do(ctx, "role", q); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "%s is now %s.\n", d.Name, roleWithArticle(role))
	return nil
}

func (c *remoteCmd) revoke(ctx context.Context, name string) error {
	d, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	others, err := c.revokeOne(ctx, d)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		fmt.Fprintf(c.out, "\nAdded, verified or made Owner since %s first connected:\n", d.Name)
		c.list(others)
		if !c.terminal {
			fmt.Fprintln(c.out, "Revoke any you do not trust with: flockdeck remote revoke <device>")
		}
		for _, o := range others {
			if !c.terminal || !c.yes(fmt.Sprintf("Revoke %q too?", o.Name)) {
				continue
			}
			// An earlier one may have taken it with it.
			now, err := c.devices(ctx)
			if err != nil {
				return err
			}
			for _, still := range now {
				if still.ID == o.ID {
					if _, err := c.revokeOne(ctx, still); err != nil {
						return err
					}
				}
			}
		}
	}
	fmt.Fprintln(c.out, "\n"+trust.RevokeWarning)
	return nil
}

func (c *remoteCmd) revokeOne(ctx context.Context, d trust.Info) ([]trust.Info, error) {
	r, err := c.do(ctx, "revoke", trust.Request{ID: d.ID})
	if r.Revoked == nil {
		return nil, err
	}
	for _, x := range r.Revoked.Removed {
		fmt.Fprintf(c.out, "Revoked %q\n", x.Name)
	}
	return r.Revoked.Others, err
}

func noticeText(n trust.Notice, names map[string]string) string {
	by := n.By
	if name := names[by]; name != "" {
		by = name
	}
	what := map[string]string{
		trust.NoticePending:  "paired and is waiting",
		trust.NoticeVerified: "was verified",
		trust.NoticeRole:     "was made an Owner",
		trust.NoticeEmail:    "was added by email",
	}[n.Kind]
	return fmt.Sprintf("%s: %q %s (by %s)", n.At.Local().Format("2 Jan 15:04"), n.Device, what, by)
}

func (c *remoteCmd) notices(ctx context.Context, seen bool) error {
	r, err := c.do(ctx, "notices", trust.Request{})
	if err != nil {
		return err
	}
	devices, err := c.devices(ctx)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, d := range devices {
		names[d.ID] = d.Name
	}
	var ids []string
	for _, n := range r.Notices {
		fmt.Fprintln(c.out, noticeText(n, names))
		ids = append(ids, n.ID)
	}
	if len(ids) == 0 {
		fmt.Fprintln(c.out, "No new notices.")
		return nil
	}
	if !seen {
		return nil
	}
	// Only those just shown.
	_, err = c.do(ctx, "seen", trust.Request{IDs: ids})
	return err
}
