// Package proto is the API between the host and its clients: the frames on the
// socket, the methods, events and error codes, and the types they carry.
//
// One WebSocket carries everything, locally and (inside TLS) remotely; there
// are no HTTP file routes. The Go types here are the source: ts/proto.ts is
// generated from them and a test fails when the two differ.
//
// Locally the socket is at WSPath on 127.0.0.1. The host prints its address as
// http://127.0.0.1:port/#token=T. The client connects with the subprotocols
// Subprotocol and TokenProtocolPrefix+T; the host selects Subprotocol and
// refuses a handshake whose token or Origin is wrong.
//
// Each WebSocket binary message is one frame:
//
//	byte 0      frame type
//	bytes 1..4  stream id, big endian
//	bytes 5..   payload
//
// Stream 0 is the control stream and carries only control frames, whose
// payload is JSON: a request {id, method, params}, a response {id, result} or
// {id, error}, or an event {event, data}.
//
// A result of DigestFrom bytes or more that opens no stream comes with a
// digest of its JSON. A request may name, as have, the digest of the answer
// it holds from the same method and params; if the new answer is the same,
// the response is {id, digest, same: true} without the result. A reconnect
// that reads everything again then costs little, as does a git status or a
// folder read again after a change elsewhere. When the host sent the answer
// named by have on the same connection, and the new one is an object that
// differs from it a little, the response is {id, digest, patch}: the changes
// to the arrays and fields of the held answer that make the new one, and a
// check: the CanonicalDigest of the new answer, which the client compares with
// its own before it uses the result.
//
// Terminal, file and search bytes travel on their own streams. The host
// allocates every stream id (never 0) and returns it in a method's result.
// Each direction of a stream starts with StreamWindow bytes of credit. A sender
// must not send data beyond its credit; the receiver returns credit with a
// window frame once it has consumed the bytes. A close frame ends one direction
// normally; a reset frame ends both at once and carries an Error.
//
// The role belongs to the connection. The host sets it and checks it on every
// method; a client never states its own role. A client sends hello first, and a
// client with another major protocol version is refused with CodeInvalid and
// shows "Update this page".
//
// A project folder is one repository or holds several. CheckoutParams.Repo
// names the repository a request acts on, as a path in the project folder;
// vcs.repos lists them, and empty means the folder's own.
//
// Times are RFC 3339 strings in UTC. A list with nothing in it is sent as [],
// never null.
package proto

//go:generate go run ./tsgen/cmd -out ts/proto.ts
