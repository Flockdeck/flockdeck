package sysproc

import (
	"errors"
	"fmt"
	"syscall"
	"unicode/utf16"
)

// MaxDir is the longest folder, in UTF-16 units, that Windows starts a program
// in. Long path support does not change it: CreateProcess refuses a longer
// working folder with "The directory name is invalid", and git -C cannot
// change into one either.
const MaxDir = 258

// errDirectory is ERROR_DIRECTORY, which Windows gives for a working folder it
// will not use.
const errDirectory = syscall.Errno(267)

// StartError is err, from starting a program in dir, with what to do about it
// when dir is too long for Windows to start a program in.
func StartError(goos, dir string, err error) error {
	if err == nil || goos != "windows" || !errors.Is(err, errDirectory) {
		return err
	}
	if n := len(utf16.Encode([]rune(dir))); n > MaxDir {
		return fmt.Errorf("Windows cannot start a program in %s: its path is %d characters long and the most it allows is %d. "+
			"Move the project to a folder with a shorter path: %w", dir, n, MaxDir, err)
	}
	return err
}
