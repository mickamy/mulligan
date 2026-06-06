package snap_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mickamy/mulligan/internal/snap"
	"github.com/mickamy/mulligan/internal/store"
)

func TestSnap_NotDestructive(t *testing.T) {
	t.Parallel()

	r, err := snap.Snap(t.Context(), "ls -la", tempDir(t), options(t))
	if err != nil {
		t.Fatalf("Snap() error = %v", err)
	}
	if !r.Skipped {
		t.Error("Snap() Skipped = false, want true")
	}
}

func TestSnap_NamedPath(t *testing.T) {
	t.Parallel()

	cwd := tempDir(t)
	opts := options(t)

	mkdirAll(t, filepath.Join(cwd, "build", "sub"))
	writeFile(t, filepath.Join(cwd, "build", "a.txt"), "a")
	writeFile(t, filepath.Join(cwd, "build", "sub", "b.txt"), "b")

	r, err := snap.Snap(t.Context(), "rm -rf build", cwd, opts)
	if err != nil {
		t.Fatalf("Snap() error = %v", err)
	}

	if r.Skipped {
		t.Fatal("Snap() Skipped = true, want false")
	}
	if r.Generation != 1 {
		t.Errorf("Generation = %d, want 1", r.Generation)
	}
	if len(r.Failed) != 0 {
		t.Errorf("Failed = %q, want none", r.Failed)
	}

	gen := latest(t, opts.StoreRoot, cwd)

	if gen.Meta.Command != "rm -rf build" {
		t.Errorf("meta command = %q, want %q", gen.Meta.Command, "rm -rf build")
	}
	if gen.Meta.Scope != store.ScopePaths {
		t.Errorf("meta scope = %q, want %q", gen.Meta.Scope, store.ScopePaths)
	}
	if gen.Meta.CreatedAt.IsZero() {
		t.Error("meta created_at is zero")
	}

	// The snapshot mirrors the absolute path under the data dir.
	snapped := filepath.Join(gen.DataDir(), cwd, "build", "sub", "b.txt")
	if got := readFile(t, snapped); got != "b" {
		t.Errorf("snapshot content = %q, want %q", got, "b")
	}

	// The snapshot must survive the destruction it guards against.
	if err := os.RemoveAll(filepath.Join(cwd, "build")); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, snapped); got != "b" {
		t.Errorf("snapshot content after rm = %q, want %q", got, "b")
	}
}

func TestSnap_OpaqueClonesCwd(t *testing.T) {
	t.Parallel()

	cwd := tempDir(t)
	opts := options(t)

	writeFile(t, filepath.Join(cwd, "config.yaml"), "v: 1")

	r, err := snap.Snap(t.Context(), "sed -i '' 's/1/2/' config.yaml", cwd, opts)
	if err != nil {
		t.Fatalf("Snap() error = %v", err)
	}

	if r.Skipped {
		t.Fatal("Snap() Skipped = true, want false")
	}

	gen := latest(t, opts.StoreRoot, cwd)

	if gen.Meta.Scope != store.ScopeCwd {
		t.Errorf("meta scope = %q, want %q", gen.Meta.Scope, store.ScopeCwd)
	}

	snapped := filepath.Join(gen.DataDir(), cwd, "config.yaml")
	if got := readFile(t, snapped); got != "v: 1" {
		t.Errorf("snapshot content = %q, want %q", got, "v: 1")
	}
}

func TestSnap_MissingPaths(t *testing.T) {
	t.Parallel()

	r, err := snap.Snap(t.Context(), "rm -rf missing", tempDir(t), options(t))
	if err != nil {
		t.Fatalf("Snap() error = %v", err)
	}
	if !r.Skipped {
		t.Error("Snap() Skipped = false, want true for missing paths")
	}
}

func TestSnap_GenerationsIncrement(t *testing.T) {
	t.Parallel()

	cwd := tempDir(t)
	opts := options(t)

	writeFile(t, filepath.Join(cwd, "a.txt"), "a")
	writeFile(t, filepath.Join(cwd, "b.txt"), "b")

	r1, err := snap.Snap(t.Context(), "rm a.txt", cwd, opts)
	if err != nil {
		t.Fatalf("Snap() error = %v", err)
	}
	r2, err := snap.Snap(t.Context(), "rm b.txt", cwd, opts)
	if err != nil {
		t.Fatalf("Snap() error = %v", err)
	}

	if r1.Generation != 1 || r2.Generation != 2 {
		t.Errorf("generations = %d, %d, want 1, 2", r1.Generation, r2.Generation)
	}
}

func options(t *testing.T) snap.Options {
	t.Helper()

	return snap.Options{StoreRoot: filepath.Join(tempDir(t), "store")}
}

func latest(t *testing.T, storeRoot, projectRoot string) store.Generation {
	t.Helper()

	p, err := store.New(storeRoot).Project(projectRoot)
	if err != nil {
		t.Fatal(err)
	}

	gen, ok, err := p.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("no committed generation")
	}

	return gen
}

// tempDir returns a symlink-resolved temp dir so snapshot layout paths
// match what scope resolves (/var vs /private/var).
func tempDir(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func mkdirAll(t *testing.T, path string) {
	t.Helper()

	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}
