// Package vcs does git work on one checkout, on top of internal/gitx.
//
// dir is the checkout's folder. Paths are relative to it, use forward slashes
// and may not leave it. A checkout may be a subfolder of its repository: only
// what is under it is listed and committed. Failures are *proto.Error.
package vcs
