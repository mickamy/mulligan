//go:build darwin

package clonefile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mickamy/mulligan/internal/clonefile"
)

func TestClone_File(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "dst.txt")

	writeFile(t, src, "hello")

	if err := clonefile.Clone(src, dst); err != nil {
		t.Fatalf("Clone() error = %v", err)
	}

	if got := readFile(t, dst); got != "hello" {
		t.Errorf("clone content = %q, want %q", got, "hello")
	}

	// The clone must be independent of the original (copy-on-write).
	writeFile(t, src, "changed")

	if got := readFile(t, dst); got != "hello" {
		t.Errorf("clone content after modifying src = %q, want %q", got, "hello")
	}
}

func TestClone_Directory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")

	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(src, "a.txt"), "a")
	writeFile(t, filepath.Join(src, "sub", "b.txt"), "b")

	if err := clonefile.Clone(src, dst); err != nil {
		t.Fatalf("Clone() error = %v", err)
	}

	if got := readFile(t, filepath.Join(dst, "a.txt")); got != "a" {
		t.Errorf("a.txt = %q, want %q", got, "a")
	}
	if got := readFile(t, filepath.Join(dst, "sub", "b.txt")); got != "b" {
		t.Errorf("sub/b.txt = %q, want %q", got, "b")
	}
}

func TestClone_Symlink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	src := filepath.Join(dir, "link")
	dst := filepath.Join(dir, "link-clone")

	writeFile(t, target, "data")

	if err := os.Symlink(target, src); err != nil {
		t.Fatal(err)
	}

	if err := clonefile.Clone(src, dst); err != nil {
		t.Fatalf("Clone() error = %v", err)
	}

	got, err := os.Readlink(dst)
	if err != nil {
		t.Fatalf("clone is not a symlink: %v", err)
	}
	if got != target {
		t.Errorf("symlink target = %q, want %q", got, target)
	}
}

func TestClone_DstExists(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "dst.txt")

	writeFile(t, src, "src")
	writeFile(t, dst, "dst")

	if err := clonefile.Clone(src, dst); err == nil {
		t.Error("Clone() error = nil, want error for existing dst")
	}
}

func TestSupported_SameVolume(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	got, err := clonefile.Supported(dir, dir)
	if err != nil {
		t.Fatalf("Supported() error = %v", err)
	}
	if !got {
		t.Error("Supported() = false, want true for the same APFS directory")
	}
}

func TestSupported_MissingPath(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	if _, err := clonefile.Supported(filepath.Join(dir, "missing"), dir); err == nil {
		t.Error("Supported() error = nil, want error for missing path")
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
