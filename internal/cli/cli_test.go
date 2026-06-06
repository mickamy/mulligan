package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mickamy/mulligan/internal/cli"
	"github.com/mickamy/mulligan/internal/exit"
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
