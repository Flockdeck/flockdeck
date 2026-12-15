# go-pty v0.2.3, patched

A copy of github.com/aymanbagabas/go-pty v0.2.3 (MIT, see LICENSE), used
through a replace in the repository's go.mod. One change: on Windows,
`Cmd.Start` closes the process handle CreateProcess returns, as well as the
thread handle. v0.2.3 left it open, so a host leaked one handle for every
terminal and session it started. Drop the copy once a release closes it.
