package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// Scope identifies how the snapshot targets were chosen.
type Scope string

const (
	// ScopePaths snapshots only the paths named in the command arguments.
	ScopePaths Scope = "paths"
	// ScopeCwd snapshots the whole working directory.
	ScopeCwd Scope = "cwd"
	// ScopeGitUnprotected snapshots only files git does not protect
	// (untracked, ignored, and modified).
	ScopeGitUnprotected Scope = "git_unprotected"
)

// Meta describes one committed generation.
type Meta struct {
	Command   string    `json:"command"`
	Cwd       string    `json:"cwd"`
	CreatedAt time.Time `json:"created_at"`
	Scope     Scope     `json:"scope"`
	Paths     []string  `json:"paths"`
}

const (
	metaFileName = "meta.json"
	dataDirName  = "data"
)

// Store is the on-disk snapshot store rooted at a single directory,
// typically ~/.local/share/mulligan.
type Store struct {
	root string
}

func New(root string) Store {
	return Store{root: root}
}

// DefaultRoot returns the standard store location, honoring XDG_DATA_HOME.
func DefaultRoot() (string, error) {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "mulligan"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}

	return filepath.Join(home, ".local", "share", "mulligan"), nil
}

// Project returns the per-project store for the given project root.
func (s Store) Project(projectRoot string) (Project, error) {
	abs, err := filepath.Abs(projectRoot)
	if err != nil {
		return Project{}, fmt.Errorf("resolve project root: %w", err)
	}

	base := filepath.Base(abs)
	if base == string(filepath.Separator) {
		// The filesystem root has no meaningful base name.
		base = "root"
	}

	sum := sha256.Sum256([]byte(abs))
	name := base + "-" + hex.EncodeToString(sum[:4])

	return Project{dir: filepath.Join(s.root, name), root: abs}, nil
}

// Project is the store for a single project root.
type Project struct {
	dir  string
	root string
}

// Root returns the absolute project root this store belongs to.
func (p Project) Root() string {
	return p.root
}

// Begin allocates the next generation directory and its data dir.
// The generation stays invisible to Generations until Commit writes
// its metadata, so a crash mid-snapshot leaves only an orphan for
// prune to collect.
func (p Project) Begin() (Gen, error) {
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return Gen{}, fmt.Errorf("create project dir: %w", err)
	}

	next, err := p.nextNumber()
	if err != nil {
		return Gen{}, err
	}

	for {
		dir := filepath.Join(p.dir, strconv.Itoa(next))

		err := os.Mkdir(dir, 0o700)
		if err == nil {
			if err := os.Mkdir(filepath.Join(dir, dataDirName), 0o700); err != nil {
				return Gen{}, fmt.Errorf("create data dir: %w", err)
			}

			return Gen{Number: next, dir: dir}, nil
		}

		if !errors.Is(err, fs.ErrExist) {
			return Gen{}, fmt.Errorf("create generation dir: %w", err)
		}

		// Another process took this number; try the next one.
		next++
	}
}

// Generations returns all committed generations in ascending order.
// A missing project dir yields an empty slice.
func (p Project) Generations() ([]Generation, error) {
	entries, err := os.ReadDir(p.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read project dir: %w", err)
	}

	var gens []Generation

	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}

		dir := filepath.Join(p.dir, e.Name())

		meta, err := readMeta(dir)
		if errors.Is(err, fs.ErrNotExist) {
			// Uncommitted (orphan) generation; skip.
			continue
		}
		if err != nil {
			return nil, err
		}

		gens = append(gens, Generation{Number: n, Meta: meta, dir: dir})
	}

	slices.SortFunc(gens, func(a, b Generation) int {
		return a.Number - b.Number
	})

	return gens, nil
}

// Latest returns the most recent committed generation.
// ok is false when the project has no committed generations.
func (p Project) Latest() (gen Generation, ok bool, err error) {
	gens, err := p.Generations()
	if err != nil {
		return Generation{}, false, err
	}

	if len(gens) == 0 {
		return Generation{}, false, nil
	}

	return gens[len(gens)-1], true, nil
}

func (p Project) nextNumber() (int, error) {
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return 0, fmt.Errorf("read project dir: %w", err)
	}

	maxN := 0

	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}

		maxN = max(maxN, n)
	}

	return maxN + 1, nil
}

// Gen is a generation under construction, returned by Begin.
type Gen struct {
	Number int

	dir string
}

// DataDir returns the directory snapshots should be cloned into.
func (g Gen) DataDir() string {
	return filepath.Join(g.dir, dataDirName)
}

// Commit finalizes the generation by writing its metadata atomically.
func (g Gen) Commit(meta Meta) error {
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}

	tmp := filepath.Join(g.dir, metaFileName+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write meta: %w", err)
	}

	if err := os.Rename(tmp, filepath.Join(g.dir, metaFileName)); err != nil {
		return fmt.Errorf("commit meta: %w", err)
	}

	return nil
}

// Generation is a committed generation.
type Generation struct {
	Number int
	Meta   Meta

	dir string
}

// DataDir returns the directory holding the snapshotted files.
func (g Generation) DataDir() string {
	return filepath.Join(g.dir, dataDirName)
}

func readMeta(dir string) (Meta, error) {
	b, err := os.ReadFile(filepath.Join(dir, metaFileName)) //nolint:gosec // path is store-internal, not user input
	if err != nil {
		// %w keeps fs.ErrNotExist visible to callers.
		return Meta{}, fmt.Errorf("read meta in %s: %w", dir, err)
	}

	var meta Meta
	if err := json.Unmarshal(b, &meta); err != nil {
		return Meta{}, fmt.Errorf("parse meta in %s: %w", dir, err)
	}

	return meta, nil
}
