package vcs

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Register panics on a method name that does not exist or is taken.
func TestRegister(t *testing.T) {
	Register(api.New(api.Options{}), func(proto.CheckoutParams) (string, error) { return t.TempDir(), nil })
}
