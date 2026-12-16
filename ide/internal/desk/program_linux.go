package desk

import (
	"fmt"
	"os"
)

// processProgram is the path of the program process pid runs.
func processProgram(pid int) (string, error) { return os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)) }
