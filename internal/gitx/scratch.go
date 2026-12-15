package gitx

import (
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
)

// Scratch is a throwaway object store and a place for scratch indexes. The
// repository's own object directory is read through as an alternate, and
// everything written (the blobs of untracked and edited files, the trees, the
// snapshot commits and the trees merge-tree makes) goes into the scratch
// directory, which Close removes. The radar makes one per repository per
// refresh.
//
// Nothing is written to the repository's object store by git itself, and the
// scratch commands are given configuration that keeps them from writing
// anything else into its git directory: core.splitIndex is off, since a split
// index writes a shared index file there (sharedindex.<id>), and
// core.fsmonitor is off. A clean filter that writes there itself is not
// prevented; see the top of this file.
type Scratch struct {
	root   string
	env    []string
	closed atomic.Bool
}

// errNoScratch is what a call that needs a Scratch says when it is given none,
// or one that has been closed: a caller that did that has a bug, and a panic in
// a goroutine of its own is no way to be told.
var errNoScratch = errors.New("no scratch directory to work in")

func (s *Scratch) usable() bool { return s != nil && !s.closed.Load() }

// NewScratch makes a Scratch for the repository whose git directory
// CommonDir reports.
func NewScratch(commonDir string) (*Scratch, error) {
	// The alternates file holds one folder a line, so a name with a line
	// break in it would add a folder of its own choosing.
	if strings.ContainsAny(commonDir, "\r\n") {
		return nil, fmt.Errorf("the repository's folder %q has a line break in its name", commonDir)
	}
	root, err := os.MkdirTemp("", scratchPrefix)
	if err != nil {
		return nil, err
	}
	objects := filepath.Join(root, "obj")
	// The repository's objects are named in the scratch store's alternates file
	// rather than in GIT_ALTERNATE_OBJECT_DIRECTORIES, whose entries are split
	// on ":" (";" on Windows) and so cannot name a directory whose path has one.
	if err := os.MkdirAll(filepath.Join(objects, "info"), 0o700); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	alternates := filepath.Join(commonDir, "objects") + "\n"
	if err := os.WriteFile(filepath.Join(objects, "info", "alternates"), []byte(alternates), 0o600); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	config := [][2]string{
		// A signing key set in the user's configuration is not asked for.
		{"commit.gpgsign", "false"},
		// A split index writes sharedindex.<id> into the real git directory,
		// and the scratch index is the one thing here that would be split.
		{"core.splitIndex", "false"},
		// A path past Windows's default limit is otherwise skipped by git without a
		// word, and the snapshot would lack the file.
		{"core.longpaths", "true"},
	}
	// The user's own GIT_CONFIG_COUNT entries are kept, and these come after
	// them: a count of ours alone would drop theirs.
	first, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	if first < 0 {
		first = 0
	}
	env := []string{
		"GIT_OBJECT_DIRECTORY=" + objects,
		// commit-tree needs somebody to be the author, and a machine with no
		// identity configured would otherwise refuse. Nothing here is kept.
		"GIT_AUTHOR_NAME=Flockdeck", "GIT_AUTHOR_EMAIL=radar@flockdeck.invalid",
		"GIT_COMMITTER_NAME=Flockdeck", "GIT_COMMITTER_EMAIL=radar@flockdeck.invalid",
		// One date for every commit made here, so that a snapshot of the same
		// tree on the same commit is the same commit each time, and what was
		// learned of it can be kept.
		"GIT_AUTHOR_DATE=946684800 +0000", "GIT_COMMITTER_DATE=946684800 +0000",
		// From git 2.44: a partial clone's merge-tree does not go to the
		// network for a blob it lacks.
		"GIT_NO_LAZY_FETCH=1",
		// What the user's environment says about how pathspecs are read must not
		// change how the ones the scratch commands pass are: GIT_LITERAL_PATHSPECS
		// stops ":(exclude)" being understood at all.
		"GIT_LITERAL_PATHSPECS=0", "GIT_GLOB_PATHSPECS=0", "GIT_NOGLOB_PATHSPECS=0", "GIT_ICASE_PATHSPECS=0",
		// Git's messages are in one language, for the log. Only the messages are pinned:
		// LC_ALL and LC_CTYPE stay as they are, because a clean filter that git add runs
		// (Git LFS, a formatter) may need the user's character set to work at all.
		"LANGUAGE=C", "LC_MESSAGES=C", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=" + strconv.Itoa(first+len(config)),
	}
	for i, kv := range config {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", first+i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", first+i, kv[1]))
	}
	return &Scratch{root: root, env: env}, nil
}

// Close removes everything the scratch held. The error is for the caller to
// log: git's object files are read-only, and a file a virus scanner or an
// indexer holds open cannot be removed on Windows.
func (s *Scratch) Close() error {
	s.closed.Store(true)
	return os.RemoveAll(s.root)
}

// index names the scratch index for the checkout at dir: one file per checkout,
// since snapshots of several checkouts are made at once.
func (s *Scratch) index(dir string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(dir))
	return filepath.Join(s.root, "idx-"+strconv.FormatUint(h.Sum64(), 16))
}

func (s *Scratch) envFor(index string) []string {
	return append(append([]string{}, s.env...), "GIT_INDEX_FILE="+index)
}
