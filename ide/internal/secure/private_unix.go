//go:build !windows && !js

package secure

import "os"

// private lets only the user into dir.
func private(dir string) error { return os.Chmod(dir, 0o700) }
