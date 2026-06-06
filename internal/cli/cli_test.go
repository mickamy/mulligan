package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mickamy/mulligan/internal/cli"
	"github.com/mickamy/mulligan/internal/exit"
	"github.com/mickamy/mulligan/internal/store"
)

func TestRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{
			name:       "no args runs the undo flow",
			args:       nil,
			wantCode:   exit.NotImplemented,
			wantStderr: "not implemented",
		},
		{
			name:       "unknown command",
			args:       []string{"nope"},
			wantCode:   exit.Usage,
			wantStderr: `unknown command "nope"`,
		},
		{
			name:       "subcommand help",
			args:       []string{"snap", "--help"},
			wantCode:   exit.OK,
			wantStdout: "mulligan snap",
		},
		{
			name:       "known command not implemented",
			args:       []string{"list"},
			wantCode:   exit.NotImplemented,
			wantStderr: "not implemented",
		},
		{
			name:       "snap requires --cmd",
			args:       []string{"snap"},
			wantCode:   exit.Usage,
			wantStderr: "--cmd is required",
		},
		{
			name:     "snap with non-destructive command",
			args:     []string{"snap", "--cmd", "ls -la"},
			wantCode: exit.OK,
		},
		{
			name:       "hook prints zsh snippet",
			args:       []string{"hook", "zsh"},
			wantCode:   exit.OK,
			wantStdout: "add-zsh-hook preexec",
		},
		{
			name:       "hook rejects unsupported shell",
			args:       []string{"hook", "bash"},
			wantCode:   exit.Usage,
			wantStderr: "mulligan hook",
		},
		{
			name:       "hook without shell shows usage",
			args:       []string{"hook"},
			wantCode:   exit.Usage,
			wantStderr: "mulligan hook",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			got := cli.Run(tt.args, &stdout, &stderr)

			if got != tt.wantCode {
				t.Errorf("Run() = %d, want %d", got, tt.wantCode)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

// TestRun_SnapDestructive drives the full pipeline through the CLI:
// detection, scope, clonefile, and store.
func TestRun_SnapDestructive(t *testing.T) {
	cwd := tempDir(t)
	dataHome := tempDir(t)

	t.Setenv("XDG_DATA_HOME", dataHome) // redirect the store away from the real one
	t.Chdir(cwd)

	if err := os.WriteFile(filepath.Join(cwd, "a.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer

	if got := cli.Run([]string{"snap", "--cmd", "rm a.txt"}, &stdout, &stderr); got != exit.OK {
		t.Fatalf("Run() = %d, want %d; stderr: %s", got, exit.OK, stderr.String())
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("snap must be silent on success; stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}

	p, err := store.New(filepath.Join(dataHome, "mulligan")).Project(cwd)
	if err != nil {
		t.Fatal(err)
	}

	gen, ok, err := p.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("no generation committed")
	}
	if gen.Meta.Command != "rm a.txt" {
		t.Errorf("meta command = %q, want %q", gen.Meta.Command, "rm a.txt")
	}

	snapped := filepath.Join(gen.DataDir(), cwd, "a.txt")
	if _, err := os.Stat(snapped); err != nil {
		t.Errorf("snapshot missing: %v", err)
	}
}

// tempDir returns a symlink-resolved temp dir so paths match what
// os.Getwd reports after t.Chdir (/var vs /private/var).
func tempDir(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func TestPrintUsage(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	cli.PrintUsage(&buf)

	out := buf.String()
	for _, want := range []string{"snap", "list", "diff", "restore", "hook", "prune", "ps"} {
		if !strings.Contains(out, want) {
			t.Errorf("usage missing command %q", want)
		}
	}
}
