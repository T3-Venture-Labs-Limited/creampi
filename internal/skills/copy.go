package skills

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrExists says the destination already has a skill of that name: a copy never overwrites.
var ErrExists = errors.New("the destination already has a skill of that name")

// CopyResult says what a copy left out.
type CopyResult struct {
	Files   int      // regular files copied
	Skipped []string // links inside the skill that lead outside its folder, which were not followed or copied
}

// CopyDir copies a skill's folder to dst, which must not exist. It copies regular files and folders and keeps their
// modes; a link inside the folder that points somewhere inside it is recreated as a relative link, and a link that
// leads outside the folder is left out (what it points to is not part of the skill, and could be anything of the
// user's). The source is only read. When the copy fails part-way, what was made is removed again.
func CopyDir(src, dst string) (res CopyResult, err error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return res, err
	}
	if !srcInfo.IsDir() {
		return res, fmt.Errorf("%s is not a folder", src)
	}
	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return res, err
	}
	if _, err := os.Lstat(dst); err == nil {
		return res, ErrExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return res, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return res, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dst)
		}
	}()
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return rerr
		}
		out := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			info, ierr := d.Info()
			if ierr != nil {
				return ierr
			}
			return os.Mkdir(out, info.Mode().Perm()|0o700)
		case d.Type()&fs.ModeSymlink != 0:
			target, lerr := os.Readlink(path)
			if lerr != nil {
				return lerr
			}
			real, eerr := filepath.EvalSymlinks(path)
			if eerr != nil || !within(root, real) { // a dead link, or one that leads out of the skill
				res.Skipped = append(res.Skipped, rel)
				return nil
			}
			if filepath.IsAbs(target) { // an absolute link into the folder becomes relative, so it still works in the copy
				if r, rerr := filepath.Rel(filepath.Dir(path), real); rerr == nil {
					target = r
				}
			}
			return os.Symlink(target, out)
		case d.Type().IsRegular():
			if cerr := copyFile(path, out); cerr != nil {
				return cerr
			}
			res.Files++
			return nil
		}
		return nil // sockets, pipes and the like are not part of a skill
	})
	return res, err
}

// within says whether path is root or inside it.
func within(root, path string) bool {
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()&0o777|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
