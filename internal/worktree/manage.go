package worktree

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultBase is the start point of a new worktree when the repository does not say what its
// default branch is.
const DefaultBase = "origin/main"

// BranchName is the branch a new worktree gets: the name, behind an optional prefix.
func BranchName(prefix, name string) string {
	prefix = strings.Trim(strings.TrimSpace(prefix), "/")
	if prefix == "" {
		return name
	}
	return prefix + "/" + name
}

// DefaultBaseFor is the start point to offer for a new worktree in main: the remote's default
// branch (origin/HEAD) when git knows it, else origin/main.
func DefaultBaseFor(ctx context.Context, main string) string {
	out, err := gitT(ctx, Timeout, main, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return DefaultBase
	}
	if b := strings.TrimSpace(string(out)); strings.HasPrefix(b, "origin/") {
		return b
	}
	return DefaultBase
}

// WriteTimeout bounds create and remove, which touch the disk and the network.
const WriteTimeout = 60 * time.Second

// Created describes a new worktree.
type Created struct {
	Path   string
	Branch string
	Name   string
}

// Create makes <main>/.worktrees/<name> on a new branch (see BranchName) from base
// (default: the remote's default branch). If base is a remote branch that is missing, it
// fetches that branch first. It copies settingsFrom's .pi/settings.json when present and
// never copies .env or any other file from the current folder.
func Create(ctx context.Context, main, rawName, base, settingsFrom, branchPrefix string) (Created, error) {
	name := Sanitize(rawName)
	if name == "" {
		return Created{}, fmt.Errorf("a name with letters or digits is needed")
	}
	if base = strings.TrimSpace(base); base == "" {
		base = DefaultBaseFor(ctx, main)
	}
	path := filepath.Join(main, ".worktrees", name)
	if _, err := os.Stat(path); err == nil {
		return Created{}, fmt.Errorf("%s already exists", filepath.Join(".worktrees", name))
	}
	if _, err := gitT(ctx, Timeout, main, "rev-parse", "--verify", "--quiet", base+"^{commit}"); err != nil {
		if branch, ok := strings.CutPrefix(base, "origin/"); ok {
			if _, ferr := gitT(ctx, WriteTimeout, main, "fetch", "origin", branch); ferr != nil {
				return Created{}, fmt.Errorf("no %s and the fetch failed: %w", base, ferr)
			}
		} else {
			return Created{}, fmt.Errorf("unknown base %q", base)
		}
	}
	branch := BranchName(branchPrefix, name)
	if _, err := gitT(ctx, WriteTimeout, main, "worktree", "add", path, "-b", branch, base); err != nil {
		return Created{}, err
	}
	// Only the pi settings travel. Nothing else, and never .env.
	if settingsFrom != "" {
		src := filepath.Join(settingsFrom, ".pi", "settings.json")
		if b, err := os.ReadFile(src); err == nil {
			dst := filepath.Join(path, ".pi", "settings.json")
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
				_ = os.WriteFile(dst, b, 0o600)
			}
		}
	}
	return Created{Path: path, Branch: branch, Name: name}, nil
}

// CanRemove says why a worktree cannot be removed, or "" if it can: it must not
// be current or the main worktree, and must have no changes other than an
// untracked .pi/settings.json.
func CanRemove(in Info) string {
	switch {
	case in.Current:
		return "this is the current worktree"
	case in.Main:
		return "this is the main worktree"
	case in.Locked:
		return "this worktree is locked"
	case in.Err != "":
		return "its status could not be read: " + in.Err
	case in.Changed > 0 && !in.OnlySettings:
		return fmt.Sprintf("%d changed file%s", in.Changed, plural(in.Changed))
	}
	return ""
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Remove deletes a worktree after checking CanRemove. It adds --force only when
// the single untracked file is .pi/settings.json, which git would otherwise
// refuse to delete.
func Remove(ctx context.Context, main string, in Info) error {
	if why := CanRemove(in); why != "" {
		return fmt.Errorf("can't remove: %s", why)
	}
	args := []string{"worktree", "remove"}
	if in.OnlySettings {
		args = append(args, "--force")
	}
	args = append(args, in.Path)
	_, err := gitT(ctx, WriteTimeout, main, args...)
	return err
}
