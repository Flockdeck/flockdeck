package sysproc

import "os"

// SystemRoot is the Windows folder. Programs in it are started by full path,
// so that a project cannot put its own in the way.
func SystemRoot() string {
	if d := os.Getenv("SystemRoot"); d != "" {
		return d
	}
	return `C:\Windows`
}
