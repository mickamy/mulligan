package scope

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mickamy/mulligan/internal/detect"
	"github.com/mickamy/mulligan/internal/store"
)

// DefaultThreshold is the maximum number of directory entries for which
// the whole cwd is cloned (tier 2). Cloning ~20k files stays around
// 0.3s on APFS.
const DefaultThreshold = 20_000

type Options struct {
	// Threshold overrides DefaultThreshold when positive.
	Threshold int
}

// Decision tells the caller what to snapshot.
type Decision struct {
	// Skip means there is nothing worth snapshotting.
	Skip bool
	// Scope records how the targets were chosen.
	Scope store.Scope
	// Root is the project root (git toplevel, or cwd outside a repo)
	// that keys the snapshot store.
	Root string
	// Paths are absolute, existing paths to clone.
	Paths []string
}

// Decide picks the snapshot scope for a detected command, following the
// three-tier strategy: named paths first, the whole cwd when it is small
// enough, and only git-unprotected files in a large repository.
func Decide(ctx context.Context, res detect.Result, cwd string, opts Options) (Decision, error) {
	if !res.Destructive {
		return Decision{Skip: true}, nil
	}

	threshold := opts.Threshold
	if threshold <= 0 {
		threshold = DefaultThreshold
	}

	root, isRepo := gitToplevel(ctx, cwd)
	if !isRepo {
		root = cwd
	}

	// Tier 1: the command names its targets.
	if len(res.Paths) > 0 {
		paths, err := resolvePaths(res.Paths, cwd)
		if err != nil {
			return Decision{}, err
		}

		if len(paths) == 0 {
			return Decision{Skip: true}, nil
		}

		return Decision{Scope: store.ScopePaths, Root: root, Paths: paths}, nil
	}

	// Tier 2: opaque targets, but the cwd is small enough to clone whole.
	if countEntries(cwd, threshold) <= threshold {
		return Decision{Scope: store.ScopeCwd, Root: root, Paths: []string{cwd}}, nil
	}

	// Tier 3: opaque targets in a large repository; git protects
	// committed state, so clone only what it does not.
	if !isRepo {
		// A huge directory without git: cloning would stall the prompt
		// for seconds, so snapshotting is disabled here.
		return Decision{Skip: true}, nil
	}

	paths, err := gitUnprotected(ctx, root)
	if err != nil {
		return Decision{}, err
	}

	if len(paths) == 0 {
		return Decision{Skip: true}, nil
	}

	return Decision{Scope: store.ScopeGitUnprotected, Root: root, Paths: paths}, nil
}

// resolvePaths turns command-line path tokens into absolute paths,
// expanding ~ and dropping paths that do not exist.
func resolvePaths(tokens []string, cwd string) ([]string, error) {
	var paths []string

	for _, t := range tokens {
		p := t

		if p == "~" || strings.HasPrefix(p, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, fmt.Errorf("resolve home directory: %w", err)
			}

			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}

		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}

		p = filepath.Clean(p)

		if _, err := os.Lstat(p); err != nil {
			continue
		}

		if !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}

	return paths, nil
}

var errStopWalk = errors.New("stop walk")

// countEntries counts directory entries under dir, giving up as soon as
// the count exceeds limit so that huge trees cost no more than the
// threshold to scan.
func countEntries(dir string, limit int) int {
	count := 0

	_ = filepath.WalkDir(dir, func(_ string, _ fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // unreadable entries simply do not count
		}

		count++
		if count > limit {
			return errStopWalk
		}

		return nil
	})

	return count
}

func gitToplevel(ctx context.Context, cwd string) (string, bool) {
	//nolint:gosec // cwd comes from the shell hook, not untrusted input
	out, err := exec.CommandContext(ctx, "git", "-C", cwd, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", false
	}

	return strings.TrimSpace(string(out)), true
}

// gitUnprotected lists files git does not protect: untracked, ignored,
// and files with uncommitted changes. Untracked and ignored directories
// come back as single entries, so one clone covers their whole tree.
func gitUnprotected(ctx context.Context, root string) ([]string, error) {
	out, err := exec.CommandContext( //nolint:gosec // root comes from git itself
		ctx, "git", "-C", root, "status", "--porcelain", "-z",
		"--untracked-files=normal", "--ignored=matching",
	).Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}

	var paths []string

	fields := strings.Split(string(out), "\x00")
	for i := 0; i < len(fields); i++ {
		entry := fields[i]
		if len(entry) < 4 { // "XY <path>" needs at least 4 bytes
			continue
		}

		status, rel := entry[:2], entry[3:]

		if status[0] == 'R' || status[0] == 'C' {
			i++ // the next field is the rename/copy source
		}

		p := filepath.Join(root, rel)
		if _, err := os.Lstat(p); err != nil {
			continue // deleted in the worktree; nothing to clone
		}

		paths = append(paths, p)
	}

	return paths, nil
}
