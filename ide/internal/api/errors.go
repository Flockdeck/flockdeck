package api

import "github.com/jmwri/flockdeck/ide/proto"

// ErrAtMachine refuses what only a window on the machine itself may do.
var ErrAtMachine = &proto.Error{Code: proto.CodeForbidden, Message: "this can only be done on the machine itself", Reason: proto.ReasonAtMachine}

// WatchOnly refuses a Watch device what only an Owner may do. The message
// says what, and the reason lets a client say so in its own words.
func WatchOnly(format string, args ...any) *proto.Error {
	e := Errorf(proto.CodeForbidden, format, args...)
	e.Reason = proto.ReasonWatchOnly
	return e
}
