//go:build !windows

package gitx

// onAnotherMachine is false: a path here names no machine, and a network
// file system is mounted by the user.
func onAnotherMachine(string) bool { return false }
