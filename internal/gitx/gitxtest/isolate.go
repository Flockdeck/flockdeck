package gitxtest

import (
	"os"
	"path/filepath"
)

// Isolate keeps every git a test binary starts away from the configuration
// of the person running it, whose diff tool, autocrlf, default branch or
// credential helper would let a test pass on one machine and fail on the
// next. TestMain calls it before the tests run; the function it returns
// removes the folder it made.
//
// Git gets no system configuration and a global one of its own that holds an
// identity and leaves automatic gc and maintenance off: they can detach and
// go on writing into a repository after its test has ended, and each is one
// more git process. The home folder is the same new folder, under every name
// git looks for it by, since git reads a global ignore file from there
// whatever the configuration says. And a git started by the tests finds its
// repository from its working folder, not from a hook or a shell that set
// GIT_DIR or the like.
func Isolate() (func(), error) {
	dir, err := os.MkdirTemp("", "gitx-config-")
	if err != nil {
		return nil, err
	}
	global := filepath.Join(dir, "gitconfig")
	config := "[user]\n\tname = Test\n\temail = test@example.com\n[commit]\n\tgpgsign = false\n" +
		"[gc]\n\tauto = 0\n\tautoDetach = false\n[maintenance]\n\tauto = false\n"
	if err := os.WriteFile(global, []byte(config), 0o600); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	os.Setenv("GIT_CONFIG_GLOBAL", global)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"XDG_CONFIG_HOME", "HOME", "USERPROFILE"} {
		os.Setenv(name, dir)
	}
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR"} {
		os.Unsetenv(name)
	}
	return func() { os.RemoveAll(dir) }, nil
}
