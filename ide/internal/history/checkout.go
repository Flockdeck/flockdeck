package history

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/diskfile"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Checkouts is the Source of files on disk, read with the same checks as the
// editor's reads and writes.
type Checkouts struct{}

var _ Source = Checkouts{}

// Read returns a file, refusing one larger than MaxSize without reading it,
// and git's own files however they are reached.
func (Checkouts) Read(dir, rel string) ([]byte, error) {
	if files.InGit(dir, rel) {
		return nil, ErrNotKept
	}
	// A file kept online only would be downloaded to be kept.
	if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && diskfile.OnlineOnly(fi) {
		return nil, ErrNotKept
	}
	if n, err := files.Size(dir, rel); err != nil {
		return nil, err
	} else if n > MaxSize {
		return nil, ErrNotKept
	}
	data, _, err := files.Read(dir, rel)
	return data, err
}

// Exists says whether a regular file or a link to one is at rel.
func (Checkouts) Exists(dir, rel string) bool {
	_, err := files.Size(dir, rel)
	return err == nil
}

// Ignored asks git which of rels it ignores. A folder that is not a
// repository ignores nothing; in a repository git cannot answer for, every
// path counts as ignored, so nothing is kept that git would have hidden. The
// paths go in batches that keep each command line well under Windows' limit.
//
// In a project folder that holds repositories rather than being one, each
// checkout in it is asked about its own paths.
func (Checkouts) Ignored(dir string, rels []string) map[string]bool {
	out, _ := byCheckout(dir, rels, func(dir string, rels []string) (map[string]bool, error) { return ignoredIn(dir, rels), nil })
	return out
}

// byCheckout is read's answer for rels of dir: read in dir when it is in a
// repository, and otherwise in each checkout of the folder dir that holds
// some of rels, a repository or a worktree made beside one, with what each
// answers named by its path in the folder. Paths in no checkout get none.
func byCheckout[V any](dir string, rels []string, read func(dir string, rels []string) (map[string]V, error)) (map[string]V, error) {
	if gitx.IsRepo(dir) {
		return read(dir, rels)
	}
	out := map[string]V{}
	var first error
	for _, part := range files.SplitByCheckout(dir, rels) {
		if part.Repo == "" {
			continue
		}
		got, err := read(filepath.Join(dir, filepath.FromSlash(part.Repo)), part.Rels)
		if err != nil && first == nil {
			first = err
		}
		for r, v := range got {
			out[part.Repo+"/"+r] = v
		}
	}
	return out, first
}

// folderRepos is nil when dir is in a repository, and otherwise the paths of
// the repositories of the project folder dir, or of the worktrees of the
// worktree set dir, or git's error when it holds none. A repository's prefix
// is kept, so a sweep of one asks git nothing more. A folder of repositories
// has none to keep, and is looked through without git, which used to be
// asked for its prefix, and fail, at every sweep.
func folderRepos(dir string) ([]string, error) {
	if _, ok := prefixes.Load(dir); ok {
		return nil, nil
	}
	var paths []string
	for _, r := range files.Repos(dir) {
		if r.Path != "" {
			paths = append(paths, r.Path)
		}
	}
	if len(paths) > 0 {
		return paths, nil
	}
	// A worktree set holds linked worktrees in place of repositories.
	if paths = files.LinkedWorktrees(dir); len(paths) > 0 {
		return paths, nil
	}
	ctx, cancel := context.WithTimeout(behind(), 10*time.Second)
	defer cancel()
	_, err := prefixOf(ctx, dir)
	return nil, err
}

func ignoredIn(dir string, rels []string) map[string]bool {
	ctx, cancel := context.WithTimeout(behind(), 10*time.Second)
	defer cancel()
	ignored := map[string]bool{}
	for len(rels) > 0 {
		args := []string{"ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--"}
		n := 0
		for _, r := range rels {
			if n > 0 && n+len(r) > argBytes {
				break
			}
			args = append(args, ":(literal)"+r)
			n += len(r) + 12
		}
		asked := len(args) - 6
		out, err := gitx.ReadOnly(ctx, dir, args...)
		if err != nil {
			if gitx.IsRepo(dir) {
				for _, r := range rels {
					ignored[r] = true
				}
			}
			return ignored
		}
		rels = rels[asked:]
		for p := range strings.SplitSeq(out, "\x00") {
			if p != "" {
				ignored[p] = true
			}
		}
	}
	return ignored
}

// argBytes is how much of a git command line one batch of paths takes.
const argBytes = 16 << 10

// Write saves a file as the editor does. A file that must not exist yet gets
// back the folders it was in, which may have been deleted with it.
func (Checkouts) Write(dir, rel, expected string, data []byte) error {
	if folder := path.Dir(rel); expected == "" && folder != "." {
		parts := strings.Split(folder, "/")
		for i := range parts {
			// One that is there already is refused, and left as it is.
			_ = files.Create(dir, strings.Join(parts[:i+1], "/"), proto.KindDir, nil)
		}
	}
	return files.Write(dir, rel, expected, data)
}

// maxStatus bounds what git status may write before a sweep gives up.
const maxStatus = 8 << 20

// Repos lists the repositories of the project folder dir when it holds
// them rather than being in a repository.
func (Checkouts) Repos(dir string) []string {
	repos, err := folderRepos(dir)
	if err != nil {
		return nil
	}
	return repos
}

// Modified runs git status for the tracked files that differ from HEAD, in
// the folder or the index, and stamps each that is there with its size and
// modification time. git names them from the top of the repository, which
// may be above dir.
//
// For repository repo of a project folder that holds them, its files are
// named by their paths in the folder. With repo "" a project folder that
// holds repositories has each asked; one git cannot read now is left to the
// next sweep, rather than holding up the others.
func (c Checkouts) Modified(dir, repo string) (map[string]string, error) {
	if repo != "" {
		return modifiedRepo(dir, repo)
	}
	repos, err := folderRepos(dir)
	if err != nil {
		return nil, err
	}
	if repos == nil {
		return modifiedIn(dir)
	}
	changed := map[string]string{}
	for _, repo := range repos {
		in, err := modifiedRepo(dir, repo)
		if err != nil {
			continue
		}
		maps.Copy(changed, in)
	}
	return changed, nil
}

// modifiedRepo is modifiedIn for repository repo of the folder dir, with its
// files named by their paths in the folder.
func modifiedRepo(dir, repo string) (map[string]string, error) {
	in, err := modifiedIn(filepath.Join(dir, filepath.FromSlash(repo)))
	if err != nil {
		return nil, err
	}
	changed := make(map[string]string, len(in))
	for rel, stamp := range in {
		changed[repo+"/"+rel] = stamp
	}
	return changed, nil
}

func modifiedIn(dir string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(behind(), 10*time.Second)
	defer cancel()
	// Comparing the folder with the index runs the clean filter the
	// repository's own configuration names, as other status reads say.
	if err := gitx.UnsafeReadConfig(ctx, dir); err != nil {
		return nil, err
	}
	prefix, err := prefixOf(ctx, dir)
	if err != nil {
		return nil, err
	}
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxStatus, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--no-renames", "--ignore-submodules=all")
	if err != nil {
		prefixes.Delete(dir)
		return nil, err
	}
	changed := map[string]string{}
	for entry := range strings.SplitSeq(out, "\x00") {
		// "XY path": X is the index, Y the folder.
		if len(entry) < 4 || !strings.ContainsAny(entry[:2], "MT") {
			continue
		}
		rel, inside := strings.CutPrefix(entry[3:], prefix)
		if !inside {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(rel))
		fi, err := os.Lstat(full)
		if err != nil || !diskfile.Regular(fi, full) {
			continue
		}
		changed[rel] = fmt.Sprintf("%d %d", fi.Size(), fi.ModTime().UnixNano())
	}
	return changed, nil
}

// Committed reads rels, relative to dir, from HEAD: one ls-tree for their
// blobs and sizes, then one cat-file for each blob of at most MaxSize bytes.
// In a project folder that holds repositories, each checkout reads its own.
// What git did not give (see gitx.Unanswered) is an error, with what it did.
func (Checkouts) Committed(dir string, rels []string) (map[string][]byte, error) {
	return byCheckout(dir, rels, committedIn)
}

func committedIn(dir string, rels []string) (map[string][]byte, error) {
	ctx, cancel := context.WithTimeout(behind(), 30*time.Second)
	defer cancel()
	out := map[string][]byte{}
	for len(rels) > 0 {
		args := []string{"ls-tree", "-z", "-l", "HEAD", "--"}
		n := 0
		for _, r := range rels {
			if n > 0 && n+len(r) > argBytes {
				break
			}
			args = append(args, r)
			n += len(r) + 1
		}
		rels = rels[len(args)-5:]
		list, err := gitx.ReadOnly(ctx, dir, args...)
		if gitx.Unanswered(err) {
			return out, err
		}
		if err != nil {
			// No commit yet: nothing is committed.
			return out, nil
		}
		// "<mode> blob <object> <size>\t<path>"
		for entry := range strings.SplitSeq(list, "\x00") {
			meta, rel, ok := strings.Cut(entry, "\t")
			f := strings.Fields(meta)
			if !ok || len(f) != 4 || f[1] != "blob" {
				continue
			}
			if size, err := strconv.Atoi(f[3]); err != nil || size > MaxSize {
				continue
			}
			data, err := gitx.ReadOnlyCapped(ctx, dir, MaxSize, "cat-file", "blob", f[2])
			if gitx.Unanswered(err) {
				return out, err
			}
			if err == nil {
				out[rel] = []byte(data)
			}
		}
	}
	return out, nil
}

// ModTime reads a file's modification time, not following a link.
func (Checkouts) ModTime(dir, rel string) (time.Time, bool) {
	fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

// maxMoves is the most reflog entries read in one look.
const maxMoves = 200

// Moves reads HEAD's reflog in dir, newest first, as far back as since. No
// signature is checked, which would run the gpg.program the repository names.
// In a project folder that holds repositories, each one's HEAD is read, and
// their moves are put together, newest first.
func (Checkouts) Moves(dir string, since time.Time) ([]RefMove, error) {
	repos, err := folderRepos(dir)
	if err != nil {
		return nil, err
	}
	if repos == nil {
		return movesIn(dir, since)
	}
	var moves []RefMove
	for _, repo := range repos {
		in, err := movesIn(filepath.Join(dir, filepath.FromSlash(repo)), since)
		if err != nil {
			continue // read again at the next sweep
		}
		moves = append(moves, in...)
	}
	slices.SortStableFunc(moves, func(a, b RefMove) int { return b.Moved.Compare(a.Moved) })
	return moves, nil
}

func movesIn(dir string, since time.Time) ([]RefMove, error) {
	ctx, cancel := context.WithTimeout(behind(), 10*time.Second)
	defer cancel()
	out, err := gitx.ReadOnly(ctx, dir, "reflog", "show", "--no-show-signature", "--date=unix", "--format=%H%x09%gd%x09%ct", "-n", strconv.Itoa(maxMoves), "HEAD", "--")
	if err != nil {
		return nil, err
	}
	var moves []RefMove
	for line := range strings.SplitSeq(out, "\n") {
		// "<id>\tHEAD@{<moved>}\t<committed>"
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) != 3 {
			continue
		}
		_, at, _ := strings.Cut(f[1], "@{")
		moved, err1 := strconv.ParseInt(strings.TrimSuffix(at, "}"), 10, 64)
		committed, err2 := strconv.ParseInt(f[2], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		m := RefMove{Commit: f[0], Moved: time.Unix(moved, 0), Committed: time.Unix(committed, 0)}
		if m.Moved.Before(since) {
			break
		}
		moves = append(moves, m)
	}
	return moves, nil
}

// prefixes keeps each folder's place in its repository, which git status
// paths start with. It is asked again after git fails there.
var prefixes sync.Map

// behind is where the git this file runs starts from. Local history reads
// git for its sweeps and to keep a version, which no window waits on, so it
// gives way to the reads that one does.
func behind() context.Context { return gitx.Background(context.Background()) }

func prefixOf(ctx context.Context, dir string) (string, error) {
	if p, ok := prefixes.Load(dir); ok {
		return p.(string), nil
	}
	p, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return "", err
	}
	p = strings.TrimRight(p, "\r\n")
	prefixes.Store(dir, p)
	return p, nil
}

// Version is the editor's version of contents.
func (Checkouts) Version(data []byte) string { return files.Version(data) }
