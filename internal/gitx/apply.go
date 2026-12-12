package gitx

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ApplyThreeWay applies patch to the working tree at dir with git apply
// --3way, args coming first, and returns the files left with conflicts,
// named from dir, and git apply's error as refused. err is for anything else
// that failed.
//
// git's three-way apply works on the index: it refuses a file whose working
// copy differs from it, so edits not staged were never merged, and it stages
// what it merges. Here it works on a scratch index that holds paths, the
// files the patch changes, as the working tree has them, so those edits are
// merged too. The checkout's index is left as it was, but for each file with
// conflicts, whose stages are copied into it so that it shows and is
// resolved as any conflict is.
//
// It hashes the working tree's copies of paths, which runs a clean filter
// the repository names: the caller checks UnsafeWriteConfig first.
func ApplyThreeWay(dir, patch string, paths []string, args ...string) (conflicts []string, refused, err error) {
	top, err := Root(dir)
	if err != nil {
		return nil, nil, err
	}
	scratch, err := os.MkdirTemp("", scratchPrefix)
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(scratch)
	index := filepath.Join(scratch, "index")
	// A copy of the checkout's index, which records each file's state on
	// disk: git reads no file but those the patch names, and one it names
	// that paths does not, a rename's old name, matches as it does there. A
	// checkout with no index yet starts from an empty one.
	real, err := run(dir, "rev-parse", "--git-path", "index")
	if err != nil {
		return nil, nil, err
	}
	if real = strings.TrimSpace(real); !filepath.IsAbs(real) {
		real = filepath.Join(dir, real)
	}
	if data, err := os.ReadFile(real); err == nil {
		if err := os.WriteFile(index, data, 0o600); err != nil {
			return nil, nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	env := []string{"GIT_INDEX_FILE=" + index}
	git := func(input string, args ...string) (string, error) {
		var out bytes.Buffer
		// A split index would write its shared part into the repository.
		args = append([]string{"-c", "core.splitIndex=false"}, args...)
		_, err := runToEnv(context.Background(), networkTimeout, dir, env, strings.NewReader(input), &out, args...)
		return out.String(), err
	}
	// Only files the index has: one the patch makes that is there untracked
	// is refused, as git apply refuses it, and not merged into.
	if len(paths) > 0 {
		tracked, err := git("", append([]string{"ls-files", "-z", "--"}, literalPaths(paths)...)...)
		if err != nil {
			return nil, nil, err
		}
		if tracked != "" {
			if _, err := git(tracked, "update-index", "--remove", "-z", "--stdin"); err != nil {
				return nil, nil, err
			}
		}
	}
	_, refused = git(patch, append(args, "--3way", "-")...)
	staged, err := git("", "ls-files", "--unmerged", "-z", "--full-name")
	if err != nil {
		return nil, refused, err
	}
	if staged == "" {
		return nil, refused, nil
	}
	// Each file's merged entry goes first, given as mode 0, then its stages.
	var info strings.Builder
	seen := map[string]bool{}
	for rec := range strings.SplitSeq(strings.TrimSuffix(staged, "\x00"), "\x00") {
		head, path, ok := strings.Cut(rec, "\t")
		fields := strings.Fields(head)
		if !ok || len(fields) != 3 {
			continue
		}
		if !seen[path] {
			seen[path] = true
			info.WriteString("0 " + strings.Repeat("0", len(fields[1])) + "\t" + path + "\x00")
		}
		info.WriteString(rec + "\x00")
	}
	if err := WriteIndex(top, info.String(), "update-index", "-z", "--index-info"); err != nil {
		return nil, refused, err
	}
	named, err := git("", "ls-files", "--unmerged", "-z")
	if err != nil {
		return nil, refused, err
	}
	for rec := range strings.SplitSeq(named, "\x00") {
		if _, path, ok := strings.Cut(rec, "\t"); ok && (len(conflicts) == 0 || conflicts[len(conflicts)-1] != path) {
			conflicts = append(conflicts, path)
		}
	}
	return conflicts, refused, nil
}

// literalPaths is paths as pathspecs that match each path alone.
func literalPaths(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = ":(literal)" + p
	}
	return out
}
