// Command fakepython stands for a Python a repository brought. When run it
// leaves a file beside itself, so a test can tell that it ran.
package main

import "os"

func main() {
	if exe, err := os.Executable(); err == nil {
		_ = os.WriteFile(exe+".ran", nil, 0o600)
	}
	os.Exit(1)
}
