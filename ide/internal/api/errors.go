package api

import "github.com/jmwri/flockdeck/ide/proto"

// ErrAtThisComputer refuses what only a window on the host's own computer may
// do.
var ErrAtThisComputer = Errorf(proto.CodeForbidden, "this can only be done on this computer")
