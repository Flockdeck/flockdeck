// Package state locates the IDE's own state directory. It is separate from the
// old app's: the IDE reads nothing from that one and does not delete it.
//
// Importing this package points internal/store at the IDE's directory, so
// every host package that keeps state imports it.
package state

import "github.com/jmwri/flockdeck/internal/store"

// DirName is the directory's name under the user's config directory.
const DirName = "flockdeck-ide"

func init() { store.DirName = DirName }

// Dir returns the state directory, creating it private to the user.
func Dir() (string, error) { return store.Dir() }
