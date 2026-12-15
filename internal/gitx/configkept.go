package gitx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Every status poll and many single commands check the repository's own
// configuration first (see UnsafeReadConfig), and asking git costs a process.
// What git answers depends only on the configuration files it reads (includes
// are not followed for --local and --worktree), and on which repository dir is
// in. So the answer is kept with a copy of those files and of the .git entry
// that says where the repository is, and is used again while each of them is
// byte for byte the same. An edit is seen by the next check, whatever its size
// and however soon it comes: nothing here goes by time.

// configKept is one checkout's kept answer.
type configKept struct {
	where []configFile // the nearest .git above dir, and for a linked worktree its commondir
	files []configFile // the configuration files git read, as they were before it did
	// ready is false while files were read only after git answered: a change
	// in between could be missed, so then they only say which files to read
	// before asking next time, and entries are not used.
	ready   bool
	entries [][2]string
}

// configFile is a file as it was read: its contents, or that it was a folder or
// missing.
type configFile struct {
	path    string
	data    []byte
	dir     bool
	missing bool
}

// maxKeptConfig is the largest configuration file kept. One larger is
// not kept, and git is asked each time: it is read on every check, and git
// reads it as it goes rather than whole.
const maxKeptConfig = 1 << 20

// errConfigTooLarge is a configuration file over maxKeptConfig.
var errConfigTooLarge = errors.New("too large to keep")

func readConfigFile(path string) (configFile, error) {
	f := configFile{path: path}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		f.missing = true
		return f, nil
	case err != nil:
		return f, err
	case info.IsDir():
		f.dir = true
		return f, nil
	case info.Size() > maxKeptConfig:
		return f, errConfigTooLarge
	}
	file, err := os.Open(path)
	if err != nil {
		return f, err
	}
	defer file.Close()
	// Read to one byte past the limit, for a file that grew since its size was read.
	if f.data, err = io.ReadAll(io.LimitReader(file, maxKeptConfig+1)); err == nil && len(f.data) > maxKeptConfig {
		err = errConfigTooLarge
	}
	return f, err
}

// unchanged says whether every file reads as it did.
func unchanged(files []configFile) bool {
	now := readAll(paths(files))
	return now != nil && sameFiles(files, now)
}

// whereRepo is the nearest .git entry at or above dir, which decides the
// repository git finds from there, with the commondir a linked worktree's
// points on to. config is where the repository's local configuration should
// then be; git's own answer is what counts. ok is false when there is none.
func whereRepo(dir string) (where []configFile, config string, ok bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", false
	}
	for d := abs; ; {
		dotGit := filepath.Join(d, ".git")
		f, err := readConfigFile(dotGit)
		if err != nil {
			return nil, "", false
		}
		if !f.missing {
			where = append(where, f)
			common := dotGit
			if gitdir, ok := gitdirOf(f.data); ok && !f.dir {
				gitdir = filepath.FromSlash(gitdir)
				if !filepath.IsAbs(gitdir) {
					gitdir = filepath.Join(d, gitdir)
				}
				c, err := readConfigFile(filepath.Join(gitdir, "commondir"))
				if err != nil {
					return nil, "", false
				}
				where = append(where, c)
				common = gitdir
				if !c.missing && !c.dir {
					common = filepath.FromSlash(string(bytes.TrimSpace(c.data)))
					if !filepath.IsAbs(common) {
						common = filepath.Join(gitdir, common)
					}
				}
			}
			return where, filepath.Clean(filepath.Join(common, "config")), true
		}
		up := filepath.Dir(d)
		if up == d {
			return nil, "", false
		}
		d = up
	}
}

// gitdirOf is the folder a .git file names.
func gitdirOf(data []byte) (string, bool) {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	p, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("gitdir: "))
	return string(p), ok
}

var (
	configKeptMu sync.Mutex
	configKepts  = map[string]configKept{}
)

// keptConfig is readConfigEntries for dir, from what was kept when nothing it
// was read from has changed. Kept files are read before git is asked, so a
// change made while it answers makes the next check ask again.
func keptConfig(ctx context.Context, dir string) ([][2]string, error) {
	configKeptMu.Lock()
	k, ok := configKepts[dir]
	configKeptMu.Unlock()
	where, guess, found := whereRepo(dir)
	same := ok && found && sameFiles(k.where, where)
	if same && k.ready && unchanged(k.files) {
		return k.entries, nil
	}
	// The files as they are before git reads them: the ones it read last
	// time, or the one it should read the first time.
	var before []configFile
	switch {
	case same:
		before = readAll(paths(k.files))
	case found:
		before = readAll([]string{guess})
	}
	entries, files, err := readConfigEntries(ctx, dir)
	if err != nil || !found || files == nil {
		forgetConfig(dir)
		return entries, err
	}
	next := configKept{where: where, files: before, ready: true, entries: entries}
	if before == nil || !slices.Equal(paths(before), files) {
		next = configKept{where: where, files: readAll(files)}
		if next.files == nil {
			forgetConfig(dir)
			return entries, nil
		}
	}
	configKeptMu.Lock()
	if len(configKepts) > 256 {
		clear(configKepts)
	}
	configKepts[dir] = next
	configKeptMu.Unlock()
	return entries, nil
}

func paths(files []configFile) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.path
	}
	return out
}

// readAll reads each file, or is nil when one cannot be read.
func readAll(paths []string) []configFile {
	out := make([]configFile, 0, len(paths))
	for _, p := range paths {
		f, err := readConfigFile(p)
		if err != nil {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// sameFiles says whether two lists are the same files read alike.
func sameFiles(a, b []configFile) bool {
	return slices.EqualFunc(a, b, func(x, y configFile) bool {
		return x.path == y.path && x.dir == y.dir && x.missing == y.missing && bytes.Equal(x.data, y.data)
	})
}

func forgetConfig(dir string) {
	configKeptMu.Lock()
	defer configKeptMu.Unlock()
	delete(configKepts, dir)
}
