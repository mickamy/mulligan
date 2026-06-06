package scope_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mickamy/mulligan/internal/detect"
	"github.com/mickamy/mulligan/internal/scope"
	"github.com/mickamy/mulligan/internal/store"
)

func TestDecide_NotDestructive(t *testing.T) {
	t.Parallel()

	d, err := scope.Decide(t.Context(), detect.Result{}, tempDir(t), scope.Options{})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}
	if !d.Skip {
		t.Error("Decide() Skip = false, want true")
	}
}

func TestDecide_NamedPaths(t *testing.T) {
	t.Parallel()

	cwd := tempDir(t)

	mkdir(t, filepath.Join(cwd, "build"))
	writeFile(t, filepath.Join(cwd, "a.txt"))

	res := detect.Result{
		Destructive: true,
		Paths:       []string{"build", "missing", "a.txt", "./a.txt"},
	}

	d, err := scope.Decide(t.Context(), res, cwd, scope.Options{})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}

	if d.Scope != store.ScopePaths {
		t.Errorf("Scope = %q, want %q", d.Scope, store.ScopePaths)
	}
	if d.Root != cwd {
		t.Errorf("Root = %q, want %q", d.Root, cwd)
	}

	want := []string{filepath.Join(cwd, "build"), filepath.Join(cwd, "a.txt")}
	if !slices.Equal(d.Paths, want) {
		t.Errorf("Paths = %q, want %q", d.Paths, want)
	}
}

func TestDecide_NamedPaths_Tilde(t *testing.T) {
	home := tempDir(t)
	t.Setenv("HOME", home)

	writeFile(t, filepath.Join(home, "target.txt"))

	res := detect.Result{Destructive: true, Paths: []string{"~/target.txt"}}

	d, err := scope.Decide(t.Context(), res, tempDir(t), scope.Options{})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}

	want := []string{filepath.Join(home, "target.txt")}
	if !slices.Equal(d.Paths, want) {
		t.Errorf("Paths = %q, want %q", d.Paths, want)
	}
}

func TestDecide_NamedPaths_AllMissing(t *testing.T) {
	t.Parallel()

	res := detect.Result{Destructive: true, Paths: []string{"missing"}}

	d, err := scope.Decide(t.Context(), res, tempDir(t), scope.Options{})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}
	if !d.Skip {
		t.Error("Decide() Skip = false, want true for missing paths")
	}
}

func TestDecide_OpaqueSmallCwd(t *testing.T) {
	t.Parallel()

	cwd := tempDir(t)
	writeFile(t, filepath.Join(cwd, "a.txt"))

	res := detect.Result{Destructive: true}

	d, err := scope.Decide(t.Context(), res, cwd, scope.Options{})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}

	if d.Scope != store.ScopeCwd {
		t.Errorf("Scope = %q, want %q", d.Scope, store.ScopeCwd)
	}
	if want := []string{cwd}; !slices.Equal(d.Paths, want) {
		t.Errorf("Paths = %q, want %q", d.Paths, want)
	}
}

func TestDecide_OpaqueHugeNonGit(t *testing.T) {
	t.Parallel()

	cwd := tempDir(t)
	writeFile(t, filepath.Join(cwd, "a.txt"))
	writeFile(t, filepath.Join(cwd, "b.txt"))

	res := detect.Result{Destructive: true}

	d, err := scope.Decide(t.Context(), res, cwd, scope.Options{Threshold: 1})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}
	if !d.Skip {
		t.Error("Decide() Skip = false, want true for a huge non-git directory")
	}
}

func TestDecide_OpaqueHugeGitRepo(t *testing.T) {
	t.Parallel()

	root := tempDir(t)

	git(t, root, "init", "-q")

	// Committed and clean: protected by git, must not be snapshotted.
	writeFile(t, filepath.Join(root, "tracked-clean.txt"))
	// Committed then modified: the working copy is unprotected.
	writeFile(t, filepath.Join(root, "tracked-modified.txt"))
	// Committed then renamed (staged): only the new path exists.
	writeFile(t, filepath.Join(root, "old-name.txt"))
	// Ignored: git clean -x would remove it.
	writeFileContent(t, filepath.Join(root, ".gitignore"), "ignored.log\n")

	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "init")

	writeFileContent(t, filepath.Join(root, "tracked-modified.txt"), "modified")
	git(t, root, "mv", "old-name.txt", "new-name.txt")
	writeFile(t, filepath.Join(root, "untracked.txt"))
	writeFile(t, filepath.Join(root, "ignored.log"))
	mkdir(t, filepath.Join(root, "untracked-dir"))
	writeFile(t, filepath.Join(root, "untracked-dir", "inner.txt"))

	res := detect.Result{Destructive: true}

	d, err := scope.Decide(t.Context(), res, root, scope.Options{Threshold: 1})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}

	if d.Scope != store.ScopeGitUnprotected {
		t.Errorf("Scope = %q, want %q", d.Scope, store.ScopeGitUnprotected)
	}
	if d.Root != root {
		t.Errorf("Root = %q, want %q", d.Root, root)
	}

	want := []string{
		filepath.Join(root, "ignored.log"),
		filepath.Join(root, "new-name.txt"),
		filepath.Join(root, "tracked-modified.txt"),
		filepath.Join(root, "untracked-dir"), // the directory itself, not its contents
		filepath.Join(root, "untracked.txt"),
	}

	got := slices.Clone(d.Paths)
	slices.Sort(got)

	if !slices.Equal(got, want) {
		t.Errorf("Paths = %q, want %q", got, want)
	}
}

func TestDecide_SmallGitRepoUsesCwdScope(t *testing.T) {
	t.Parallel()

	root := tempDir(t)

	git(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, "a.txt"))

	res := detect.Result{Destructive: true}

	d, err := scope.Decide(t.Context(), res, root, scope.Options{})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}

	if d.Scope != store.ScopeCwd {
		t.Errorf("Scope = %q, want %q", d.Scope, store.ScopeCwd)
	}
	if d.Root != root {
		t.Errorf("Root = %q, want %q", d.Root, root)
	}
}

// tempDir returns a symlink-resolved temp dir so paths compare equal to
// what git rev-parse --show-toplevel reports (/var vs /private/var).
func tempDir(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()

	args = append([]string{
		"-c", "user.email=test@example.com",
		"-c", "user.name=test",
		"-c", "commit.gpgsign=false",
	}, args...)

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()

	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path string) {
	t.Helper()

	writeFileContent(t, path, "content")
}

func writeFileContent(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
