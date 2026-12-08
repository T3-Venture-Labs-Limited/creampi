// Package gitdiff reads what a branch and its working tree changed, by running git read-only.
//
// Every call has a timeout and no call writes anything: the diff counts in the header and the
// diff viewer both sit on this package. Paths are relative to the repository's top level, so a
// folder inside a repository sees the whole repository's change.
package gitdiff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Scope is which changes a list or a patch covers.
type Scope int

const (
	// All is the branch's commits since it left the default branch, plus uncommitted changes.
	All Scope = iota
	// Committed is only the branch's commits.
	Committed
	// Uncommitted is staged, unstaged and untracked (not ignored) changes.
	Uncommitted
)

func (s Scope) String() string {
	switch s {
	case Committed:
		return "Committed"
	case Uncommitted:
		return "Uncommitted"
	}
	return "All"
}

// ErrNotRepo says the folder is not inside a git repository.
var ErrNotRepo = errors.New("not a git repository")

// These are variables so tests can shrink them.
var (
	gitBin       = "git"
	statsTimeout = 3 * time.Second
	diffTimeout  = 10 * time.Second
	// maxUntracked is how many untracked files are read. The rest are not counted or listed.
	maxUntracked = 2000
	// maxFileBytes is the largest untracked file that is read.
	maxFileBytes int64 = 1 << 20
)

// File is one changed file.
type File struct {
	Path    string // in the new tree
	OldPath string // set for a rename
	Added   int
	Removed int
	// Status is what happened to the file, as git status writes it: "M" modified, "A" added,
	// "D" deleted, "R" renamed, "?" untracked.
	Status string
	// Untracked marks a file git does not know yet.
	Untracked bool
	// Binary marks a file whose lines are not shown. Note says why when it is not plain binary.
	Binary bool
	Note   string
}

// Name is how the file is listed: "old → new" for a rename.
func (f File) Name() string {
	if f.OldPath != "" && f.OldPath != f.Path {
		return f.OldPath + " → " + f.Path
	}
	return f.Path
}

// Stat is a total of added and removed lines.
type Stat struct{ Added, Removed int }

func run(ctx context.Context, dir string, okExit1 bool, args ...string) ([]byte, error) {
	full := append([]string{"--no-pager", "-c", "core.quotepath=off", "-c", "color.ui=never"}, args...)
	cmd := exec.CommandContext(ctx, gitBin, full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_PAGER=cat")
	cmd.WaitDelay = 300 * time.Millisecond
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var ee *exec.ExitError
		if okExit1 && errors.As(err, &ee) && ee.ExitCode() == 1 {
			return out.Bytes(), nil
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return out.Bytes(), nil
}

// Root is the top level of the repository dir is in, or ErrNotRepo.
func Root(ctx context.Context, dir string) (string, error) {
	out, err := run(ctx, dir, false, "rev-parse", "--show-toplevel")
	if err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		return "", ErrNotRepo
	}
	return strings.TrimSpace(string(out)), nil
}

// DefaultBranch is the remote's default branch when known (as a ref such as
// "refs/remotes/origin/main"), else a local main, else master. It is "" when there is none.
func DefaultBranch(ctx context.Context, dir string) string {
	if out, err := run(ctx, dir, false, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		if ref := strings.TrimSpace(string(out)); ref != "" && verify(ctx, dir, ref) {
			return ref
		}
	}
	for _, b := range []string{"refs/heads/main", "refs/heads/master"} {
		if verify(ctx, dir, b) {
			return b
		}
	}
	return ""
}

func verify(ctx context.Context, dir, ref string) bool {
	_, err := run(ctx, dir, false, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// shortName turns "refs/remotes/origin/main" and "refs/heads/main" into "main".
func shortName(ref string) string {
	ref = strings.TrimPrefix(ref, "refs/heads/")
	ref = strings.TrimPrefix(ref, "refs/remotes/")
	if i := strings.Index(ref, "/"); i >= 0 && strings.HasPrefix(ref, "origin/") {
		ref = ref[i+1:]
	}
	return ref
}

// emptyTree is what a repository with no commit yet is compared against.
func emptyTree(ctx context.Context, dir string) string {
	out, err := run(ctx, dir, false, "hash-object", "-t", "tree", "/dev/null")
	if err != nil {
		return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	}
	return strings.TrimSpace(string(out))
}

// Base is the commit the branch is compared with: where it left the default branch. On the
// default branch itself, with no default branch, or when no common ancestor is found, it is
// HEAD (the empty tree in a repository with no commit).
func Base(ctx context.Context, dir string) string {
	if !verify(ctx, dir, "HEAD") {
		return emptyTree(ctx, dir)
	}
	def := DefaultBranch(ctx, dir)
	if def == "" {
		return "HEAD"
	}
	cur := ""
	if out, err := run(ctx, dir, false, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		cur = strings.TrimSpace(string(out))
	}
	if cur != "" && cur == shortName(def) {
		return "HEAD"
	}
	out, err := run(ctx, dir, false, "merge-base", "HEAD", def)
	if err != nil {
		return "HEAD"
	}
	if b := strings.TrimSpace(string(out)); b != "" {
		return b
	}
	return "HEAD"
}

// revArgs are the revisions a scope's `git diff` compares.
func revArgs(ctx context.Context, root string, scope Scope) []string {
	switch scope {
	case Committed:
		return []string{Base(ctx, root), "HEAD"}
	case Uncommitted:
		if !verify(ctx, root, "HEAD") {
			return []string{emptyTree(ctx, root)}
		}
		return []string{"HEAD"}
	}
	return []string{Base(ctx, root)}
}

// Stats totals the lines the branch and the working tree changed (the All scope).
func Stats(ctx context.Context, dir string) (Stat, error) {
	ctx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	files, err := list(ctx, dir, All, false)
	if err != nil {
		return Stat{}, err
	}
	var s Stat
	for _, f := range files {
		s.Added += f.Added
		s.Removed += f.Removed
	}
	return s, nil
}

// Files lists the files a scope changes, with their line counts, sorted by path.
func Files(ctx context.Context, dir string, scope Scope) ([]File, error) {
	ctx, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	return list(ctx, dir, scope, true)
}

func list(ctx context.Context, dir string, scope Scope, notes bool) ([]File, error) {
	root, err := Root(ctx, dir)
	if err != nil {
		return nil, err
	}
	args := append([]string{"diff", "--numstat", "-z", "-M", "--no-ext-diff", "--no-textconv"}, revArgs(ctx, root, scope)...)
	out, err := run(ctx, root, false, args...)
	if err != nil {
		return nil, err
	}
	files := parseNumstat(out)
	if st, err := run(ctx, root, false, append([]string{"diff", "--name-status", "-z", "-M", "--no-ext-diff"}, revArgs(ctx, root, scope)...)...); err == nil {
		status := parseNameStatus(st)
		for i := range files {
			files[i].Status = status[files[i].Path]
			if files[i].Status == "" {
				files[i].Status = "M"
			}
		}
	}
	if scope != Committed {
		un, err := untracked(ctx, root)
		if err != nil {
			return nil, err
		}
		files = append(files, un...)
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// parseNumstat reads `git diff --numstat -z`: "added\tremoved\tpath\0", and for a rename
// "added\tremoved\t\0old\0new\0". A binary file counts "-".
func parseNumstat(b []byte) []File {
	var files []File
	parts := strings.Split(string(b), "\x00")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" {
			continue
		}
		f := strings.SplitN(p, "\t", 3)
		if len(f) < 3 {
			continue
		}
		file := File{}
		if f[0] == "-" || f[1] == "-" {
			file.Binary = true
		} else {
			file.Added, _ = strconv.Atoi(f[0])
			file.Removed, _ = strconv.Atoi(f[1])
		}
		if f[2] == "" { // a rename: the next two entries are the old and the new path
			if i+2 >= len(parts) {
				break
			}
			file.OldPath, file.Path = parts[i+1], parts[i+2]
			i += 2
		} else {
			file.Path = f[2]
		}
		files = append(files, file)
	}
	return files
}

// parseNameStatus reads `git diff --name-status -z`: "M\0path\0", and for a rename or copy
// "R100\0old\0new\0". It maps each (new) path to the first letter of its status.
func parseNameStatus(b []byte) map[string]string {
	out := map[string]string{}
	parts := strings.Split(string(b), "\x00")
	for i := 0; i < len(parts); i++ {
		code := parts[i]
		if code == "" {
			continue
		}
		switch code[0] {
		case 'R', 'C':
			if i+2 < len(parts) {
				out[parts[i+2]] = "R"
				i += 2
			}
		default:
			if i+1 < len(parts) {
				out[parts[i+1]] = code[:1]
				i++
			}
		}
	}
	return out
}

// untracked lists the untracked, not ignored text files with their line counts. Binary files
// and files over maxFileBytes are listed without lines; anything after maxUntracked files is
// left out.
func untracked(ctx context.Context, root string) ([]File, error) {
	out, err := run(ctx, root, false, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var files []File
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" || strings.HasSuffix(p, "/") {
			continue // a nested repository is listed as a folder
		}
		if len(files) >= maxUntracked {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f := File{Path: p, Untracked: true, Status: "?"}
		full := filepath.Join(root, p)
		fi, err := os.Lstat(full)
		switch {
		case err != nil:
			continue // gone since git listed it
		case !fi.Mode().IsRegular():
			continue // a symlink or a socket has no lines to count
		case fi.Size() > maxFileBytes:
			f.Binary, f.Note = true, "file too large to show"
		default:
			n, bin := countLines(full)
			if bin {
				f.Binary = true
			} else {
				f.Added = n
			}
		}
		files = append(files, f)
	}
	return files, nil
}

// countLines counts the lines of a file, and reports whether it looks binary (a NUL in the
// first 8 KiB, as git decides).
func countLines(path string) (lines int, binary bool) {
	fh, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer fh.Close()
	buf := make([]byte, 32*1024)
	first, last := true, byte('\n')
	for {
		n, err := fh.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if first {
				head := chunk
				if len(head) > 8000 {
					head = head[:8000]
				}
				if bytes.IndexByte(head, 0) >= 0 {
					return 0, true
				}
				first = false
			}
			lines += bytes.Count(chunk, []byte{'\n'})
			last = chunk[n-1]
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return lines, false
			}
			break
		}
	}
	if !first && last != '\n' {
		lines++
	}
	return lines, false
}

// Patch is the unified diff of one file in a scope, as git prints it.
func Patch(ctx context.Context, dir string, scope Scope, f File) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	root, err := Root(ctx, dir)
	if err != nil {
		return "", err
	}
	if f.Untracked {
		if f.Binary {
			note := f.Note
			if note == "" {
				note = "binary file"
			}
			return fmt.Sprintf("diff --git a/%[1]s b/%[1]s\nnew file mode 100644\n# %[2]s\nBinary files /dev/null and b/%[1]s differ\n", f.Path, note), nil
		}
		out, err := run(ctx, root, true, "diff", "--no-index", "--no-color", "--no-ext-diff", "--", "/dev/null", f.Path)
		return string(out), err
	}
	args := append([]string{"diff", "-M", "-U3", "--no-ext-diff", "--no-textconv"}, revArgs(ctx, root, scope)...)
	args = append(args, "--", f.Path)
	if f.OldPath != "" && f.OldPath != f.Path {
		args = append(args, f.OldPath)
	}
	out, err := run(ctx, root, false, args...)
	return string(out), err
}
