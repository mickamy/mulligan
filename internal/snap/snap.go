package snap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mickamy/mulligan/internal/clonefile"
	"github.com/mickamy/mulligan/internal/detect"
	"github.com/mickamy/mulligan/internal/scope"
	"github.com/mickamy/mulligan/internal/store"
)

type Options struct {
	// StoreRoot overrides the default snapshot store location.
	StoreRoot string
	// Scope tunes the scope decision.
	Scope scope.Options
}

// Result reports what a Snap call did.
type Result struct {
	// Skipped means nothing was snapshotted: the command is not
	// destructive, there is nothing to protect, or cloning is not
	// supported here.
	Skipped bool
	// Generation is the committed generation number.
	Generation int
	// Paths are the successfully snapshotted paths.
	Paths []string
	// Failed are paths whose clone failed; the snapshot still
	// committed without them.
	Failed []string
}

// Snap snapshots whatever cmdline is about to destroy. It is designed
// for the preexec hook: a failed path is recorded and skipped rather
// than aborting, so the user's command is never blocked.
func Snap(ctx context.Context, cmdline, cwd string, opts Options) (Result, error) {
	res := detect.Detect(cmdline)
	if !res.Destructive {
		return Result{Skipped: true}, nil
	}

	d, err := scope.Decide(ctx, res, cwd, opts.Scope)
	if err != nil {
		return Result{}, err
	}

	if d.Skip {
		return Result{Skipped: true}, nil
	}

	storeRoot := opts.StoreRoot
	if storeRoot == "" {
		storeRoot, err = store.DefaultRoot()
		if err != nil {
			return Result{}, err
		}
	}

	if err := os.MkdirAll(storeRoot, 0o700); err != nil {
		return Result{}, fmt.Errorf("create store root: %w", err)
	}

	// Cloning only works within one APFS volume; paths elsewhere are
	// silently left unprotected rather than slowly copied.
	var paths []string

	for _, p := range d.Paths {
		if ok, err := clonefile.Supported(p, storeRoot); err == nil && ok {
			paths = append(paths, p)
		}
	}

	if len(paths) == 0 {
		return Result{Skipped: true}, nil
	}

	project, err := store.New(storeRoot).Project(d.Root)
	if err != nil {
		return Result{}, err
	}

	gen, err := project.Begin()
	if err != nil {
		return Result{}, err
	}

	var cloned, failed []string

	for _, p := range paths {
		// Snapshots mirror the absolute path under the data dir, so no
		// path needs to be relative to the project root.
		dst := filepath.Join(gen.DataDir(), p)

		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			failed = append(failed, p)

			continue
		}

		if err := clonefile.Clone(p, dst); err != nil {
			failed = append(failed, p)

			continue
		}

		cloned = append(cloned, p)
	}

	if len(cloned) == 0 {
		// Nothing made it in; leave the generation uncommitted for
		// prune to collect.
		return Result{Skipped: true, Failed: failed}, nil
	}

	meta := store.Meta{
		Command:   cmdline,
		Cwd:       cwd,
		CreatedAt: time.Now(),
		Scope:     d.Scope,
		Paths:     cloned,
	}
	if err := gen.Commit(meta); err != nil {
		return Result{}, err
	}

	return Result{Generation: gen.Number, Paths: cloned, Failed: failed}, nil
}
