package files

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/diskfile"
)

// compareRead is proto.MaxCompareRead, a variable so a test can lower it.
var compareRead int64 = proto.MaxCompareRead

// CompareFolders says how the folder at right differs from the one at left,
// by their files. Git's own folders and the protected state directory are
// left out, and so are links and special files, which are counted. Files of
// one size are read to tell them apart, up to proto.MaxCompareRead bytes in
// all; past that they are unchecked.
func CompareFolders(dir, left, right string) (proto.FolderDiff, error) {
	res := proto.FolderDiff{Entries: []proto.FolderEntry{}}
	var tops [2]string
	for i, p := range []string{left, right} {
		c, err := cleanChange(p)
		if err != nil {
			return res, err
		}
		tops[i] = c
	}
	if err := refuse(dir, tops[:]...); err != nil {
		return res, err
	}
	err := within(dir, func(root *os.Root) error {
		hidden := newShield(dir)
		var sides [2]map[string]int64
		for i, top := range tops {
			// A link on the way, to .git or the state directory, is refused
			// as for a copy; the folder itself is not followed.
			top, err := guardGit(root, dir, top, false)
			if err != nil {
				return err
			}
			tops[i] = top
			if fi, err := root.Lstat(top); err != nil {
				return err
			} else if !fi.IsDir() {
				return api.Errorf(proto.CodeInvalid, "%s is not a folder", filepath.ToSlash(top))
			}
			files, skipped, err := folderFiles(root, top, hidden.hides)
			if err != nil {
				return err
			}
			sides[i] = files
			res.Skipped += skipped
		}
		budget := compareRead
		for rel, size := range sides[0] {
			other, ok := sides[1][rel]
			state := proto.FolderChanged
			switch {
			case !ok:
				state = proto.FolderRemoved
			case size != other:
			case 2*size > budget:
				state = proto.FolderUnchecked
			default:
				budget -= 2 * size
				same, err := sameFile(root, filepath.Join(tops[0], rel), filepath.Join(tops[1], rel), size)
				if err != nil {
					return err
				}
				if same {
					continue
				}
			}
			res.Entries = append(res.Entries, proto.FolderEntry{Path: rel, State: state})
		}
		for rel := range sides[1] {
			if _, ok := sides[0][rel]; !ok {
				res.Entries = append(res.Entries, proto.FolderEntry{Path: rel, State: proto.FolderAdded})
			}
		}
		return nil
	})
	slices.SortFunc(res.Entries, func(a, b proto.FolderEntry) int { return strings.Compare(a.Path, b.Path) })
	res.Entries, res.Truncated = capEntries(res.Entries)
	return res, err
}

// maxFolderDiffBytes keeps the answer well inside one control frame.
const maxFolderDiffBytes = 512 << 10

// capEntries is the first of entries that fit maxFolderDiffBytes and
// proto.MaxFolderDiffEntries, and whether any were left out.
func capEntries(entries []proto.FolderEntry) ([]proto.FolderEntry, bool) {
	size := 0
	for i, e := range entries {
		// The entry as it is sent; a control byte in a path takes six.
		b, err := json.Marshal(e)
		if err != nil {
			return entries[:i], true
		}
		size += len(b) + 1
		if i == proto.MaxFolderDiffEntries || size > maxFolderDiffBytes {
			return entries[:i], true
		}
	}
	return entries, false
}

// folderFiles is the plain files under top, by their path relative to it,
// with their sizes, and how many links and special files there were.
func folderFiles(root *os.Root, top string, hides func(string) bool) (map[string]int64, int, error) {
	files := map[string]int64{}
	skipped := 0
	err := walkTree(root, top, func(rel string, d fs.DirEntry, info fs.FileInfo) error {
		if rel != "" && hides(filepath.Join(top, filepath.FromSlash(rel))) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case d.IsDir():
		// A file kept online only would be downloaded to be compared.
		case !diskfile.Regular(info, filepath.Join(root.Name(), top, filepath.FromSlash(rel))) || diskfile.OnlineOnly(info):
			skipped++
		case len(files) == proto.MaxCompareFiles:
			return api.Errorf(proto.CodeTooLarge, "%s has more than %d files to compare", path.Clean(filepath.ToSlash(top)), proto.MaxCompareFiles)
		default:
			files[rel] = info.Size()
		}
		return nil
	})
	return files, skipped, err
}

// sameFile reports whether two files of the planned size have the same bytes.
// Either one changed since it was listed is not the same.
func sameFile(root *os.Root, a, b string, size int64) (bool, error) {
	var in [2]io.Reader
	for i, p := range []string{a, b} {
		f, err := root.OpenFile(p, os.O_RDONLY|openNoWait, 0)
		if err != nil {
			return false, err
		}
		defer f.Close()
		if fi, err := f.Stat(); err != nil || !diskfile.Regular(fi, filepath.Join(root.Name(), p)) || fi.Size() != size {
			return false, nil
		}
		if isStateFile(f) {
			return false, errProtected
		}
		in[i] = f
	}
	// ReadFull ends both alike when the files are alike: a short read is the end.
	ended := func(err error) bool { return err == io.EOF || err == io.ErrUnexpectedEOF }
	const chunk = 64 << 10
	x, y := make([]byte, chunk), make([]byte, chunk)
	for {
		n, errA := io.ReadFull(in[0], x)
		m, errB := io.ReadFull(in[1], y)
		switch {
		case n != m || !bytes.Equal(x[:n], y[:m]):
			return false, nil
		case errA == nil && errB == nil:
		case ended(errA) && ended(errB):
			return true, nil
		case errA != nil && !ended(errA):
			return false, errA
		default:
			return false, errB
		}
	}
}
