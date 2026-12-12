package gitx

import (
	"context"
	"os"
	"strings"
)

// Version is the installed git's version, as git --version prints it after
// "git version". It is run in the temp folder, as it reads no repository.
func Version(ctx context.Context) (string, error) {
	out, err := runUntil(ctx, os.TempDir(), "--version")
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "git version "), nil
}
