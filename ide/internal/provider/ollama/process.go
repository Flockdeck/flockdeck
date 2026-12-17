package ollama

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/jmwri/flockdeck/internal/procstat"
)

// Find returns the path of the ollama program: on PATH first, then where
// the Windows installer puts it. It never installs anything.
func Find() (string, error) {
	if path, err := exec.LookPath("ollama"); err == nil {
		return path, nil
	}
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			path := filepath.Join(dir, "Programs", "Ollama", "ollama.exe")
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path, nil
			}
		}
	}
	return "", ErrNotInstalled
}

// SystemMemory is Memory read from the operating system.
type SystemMemory struct{}

func (SystemMemory) Free() (uint64, error) { return procstat.Free() }
