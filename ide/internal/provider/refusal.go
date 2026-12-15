package provider

import "github.com/jmwri/flockdeck/ide/proto"

// Refusal is a provider's server refusing to be made ready for a launch, in
// a way the user can fix: why, and what fixes it. What to do once it is
// fixed depends on what was being done, a start or a move, which only the
// caller knows, so it is said by Message.
type Refusal struct {
	Why string // what is wrong, as a sentence without its full stop
	Fix string // what fixes it, as the start of a sentence
}

func (r *Refusal) Error() string { return r.Why + ". " + r.Fix }

// Message is the refusal as the window shows it, ending with again: what to
// do once it is fixed, such as "start the session again".
func (r *Refusal) Message(again string) *proto.Error {
	return &proto.Error{Code: proto.CodeUnavailable, Message: r.Why + ". " + r.Fix + ", then " + again + "."}
}
