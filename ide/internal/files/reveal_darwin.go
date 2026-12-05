package files

import "os/exec"

func revealCommand(path string, _ bool) *exec.Cmd { return exec.Command("/usr/bin/open", "-R", path) }
