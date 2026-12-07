// Package term runs terminals: PTYs, their replay buffers and their process trees.
//
// A Manager holds the terminals. A terminal stays in it after its process has
// ended, so that its output can still be read, until it is closed. Closing one
// ends the process and everything it started (see internal/proctree for what
// that reaches on each platform).
package term
