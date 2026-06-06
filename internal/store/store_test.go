package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mickamy/mulligan/internal/store"
)

func TestDefaultRoot(t *testing.T) {
	t.Run("honors XDG_DATA_HOME", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", "/custom/data")

		got, err := store.DefaultRoot()
		if err != nil {
			t.Fatalf("DefaultRoot() error = %v", err)
		}
		if want := filepath.Join("/custom/data", "mulligan"); got != want {
			t.Errorf("DefaultRoot() = %q, want %q", got, want)
		}
	})

	t.Run("falls back to ~/.local/share", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", "")

		got, err := store.DefaultRoot()
		if err != nil {
			t.Fatalf("DefaultRoot() error = %v", err)
		}

		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(home, ".local", "share", "mulligan"); got != want {
			t.Errorf("DefaultRoot() = %q, want %q", got, want)
		}
	})
}

func TestProject_Naming(t *testing.T) {
	t.Parallel()

	s := store.New(t.TempDir())

	p1, err := s.Project("/path/to/myapp")
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}
	p2, err := s.Project("/another/path/to/myapp")
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}

	if p1.Root() != "/path/to/myapp" {
		t.Errorf("Root() = %q, want %q", p1.Root(), "/path/to/myapp")
	}

	// Same base name but different paths must not collide.
	g1, err := p1.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}
	g2, err := p2.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}

	if g1.DataDir() == g2.DataDir() {
		t.Errorf("projects with the same base name share a data dir: %q", g1.DataDir())
	}
}

func TestProject_NamingFilesystemRoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	s := store.New(root)

	p, err := s.Project("/")
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}

	gen, err := p.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}

	rel, err := filepath.Rel(root, gen.DataDir())
	if err != nil {
		t.Fatal(err)
	}

	// The project dir must live under the store root with a sane name,
	// not one derived from "/".
	if !strings.HasPrefix(rel, "root-") {
		t.Errorf("project dir = %q, want prefix %q", rel, "root-")
	}
}

func TestProject_BeginCommitGenerations(t *testing.T) {
	t.Parallel()

	s := store.New(t.TempDir())

	p, err := s.Project(t.TempDir())
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}

	// No generations yet.
	gens, err := p.Generations()
	if err != nil {
		t.Fatalf("Generations() error = %v", err)
	}
	if len(gens) != 0 {
		t.Fatalf("Generations() = %d entries, want 0", len(gens))
	}

	// Begin allocates 1 but stays invisible until Commit.
	gen, err := p.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}
	if gen.Number != 1 {
		t.Errorf("Begin() number = %d, want 1", gen.Number)
	}

	if fi, err := os.Stat(gen.DataDir()); err != nil || !fi.IsDir() {
		t.Errorf("DataDir() %q is not a directory: %v", gen.DataDir(), err)
	}

	gens, err = p.Generations()
	if err != nil {
		t.Fatalf("Generations() error = %v", err)
	}
	if len(gens) != 0 {
		t.Fatalf("uncommitted generation is visible: %v", gens)
	}

	meta := store.Meta{
		Command:   "rm -rf build",
		Cwd:       p.Root(),
		CreatedAt: time.Date(2026, 6, 6, 12, 0, 0, 0, time.UTC),
		Scope:     store.ScopePaths,
		Paths:     []string{"build"},
	}
	if err := gen.Commit(meta); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}

	gens, err = p.Generations()
	if err != nil {
		t.Fatalf("Generations() error = %v", err)
	}
	if len(gens) != 1 {
		t.Fatalf("Generations() = %d entries, want 1", len(gens))
	}
	if gens[0].Number != 1 {
		t.Errorf("generation number = %d, want 1", gens[0].Number)
	}
	if gens[0].Meta.Command != meta.Command {
		t.Errorf("meta command = %q, want %q", gens[0].Meta.Command, meta.Command)
	}
	if !gens[0].Meta.CreatedAt.Equal(meta.CreatedAt) {
		t.Errorf("meta created_at = %v, want %v", gens[0].Meta.CreatedAt, meta.CreatedAt)
	}
}

func TestProject_NumbersDoNotCollide(t *testing.T) {
	t.Parallel()

	s := store.New(t.TempDir())

	p, err := s.Project(t.TempDir())
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}

	// Two Begins without Commit (simulating concurrent snaps) must get
	// distinct numbers.
	g1, err := p.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}
	g2, err := p.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}

	if g1.Number == g2.Number {
		t.Errorf("both generations got number %d", g1.Number)
	}
}

func TestProject_Latest(t *testing.T) {
	t.Parallel()

	s := store.New(t.TempDir())

	p, err := s.Project(t.TempDir())
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}

	if _, ok, err := p.Latest(); err != nil || ok {
		t.Fatalf("Latest() = ok %v, err %v; want no generation", ok, err)
	}

	for i := 1; i <= 3; i++ {
		gen, err := p.Begin()
		if err != nil {
			t.Fatalf("Begin() error = %v", err)
		}
		if err := gen.Commit(store.Meta{Command: "rm", Scope: store.ScopeCwd}); err != nil {
			t.Fatalf("Commit() error = %v", err)
		}
	}

	latest, ok, err := p.Latest()
	if err != nil {
		t.Fatalf("Latest() error = %v", err)
	}
	if !ok {
		t.Fatal("Latest() ok = false, want true")
	}
	if latest.Number != 3 {
		t.Errorf("Latest() number = %d, want 3", latest.Number)
	}
}

func TestProject_GenerationsIgnoresJunk(t *testing.T) {
	t.Parallel()

	s := store.New(t.TempDir())

	p, err := s.Project(t.TempDir())
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}

	gen, err := p.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}
	if err := gen.Commit(store.Meta{Command: "rm", Scope: store.ScopeCwd}); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}

	// Drop junk next to the generation dirs.
	projectDir := filepath.Dir(filepath.Dir(gen.DataDir()))
	if err := os.WriteFile(filepath.Join(projectDir, ".DS_Store"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(projectDir, "not-a-number"), 0o700); err != nil {
		t.Fatal(err)
	}

	gens, err := p.Generations()
	if err != nil {
		t.Fatalf("Generations() error = %v", err)
	}
	if len(gens) != 1 {
		t.Errorf("Generations() = %d entries, want 1", len(gens))
	}
}

func TestGen_CommitIsAtomic(t *testing.T) {
	t.Parallel()

	s := store.New(t.TempDir())

	p, err := s.Project(t.TempDir())
	if err != nil {
		t.Fatalf("Project() error = %v", err)
	}

	gen, err := p.Begin()
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}
	if err := gen.Commit(store.Meta{Command: "rm", Scope: store.ScopeCwd}); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}

	// No leftover temp file after commit.
	genDir := filepath.Dir(gen.DataDir())

	entries, err := os.ReadDir(genDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover temp file %q after Commit", e.Name())
		}
	}
}
