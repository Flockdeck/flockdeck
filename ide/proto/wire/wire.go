// Package wire is the part of the protocol that the secure channel shares with
// the API: the roles a connection is granted and the largest frame. It is
// apart from proto so that the browser's channel module (ide/wasm), which
// links everything a package it imports sets up, is the same file from one
// release to the next until the channel itself changes, and a phone keeps the
// copy it has.
package wire

// Role is what a connection may do.
type Role string

// Roles. An owner may do everything a watcher may.
const (
	RoleOwner Role = "owner"
	RoleWatch Role = "watch"
)

// Allows reports whether a connection with role r may use something that needs
// need. An unknown role is allowed nothing.
func (r Role) Allows(need Role) bool {
	switch r {
	case RoleOwner:
		return need == RoleOwner || need == RoleWatch
	case RoleWatch:
		return need == RoleWatch
	}
	return false
}

// Sizes of a frame's header and of its largest control or reset payload.
const (
	HeaderSize = 5
	MaxControl = 1 << 20
)
