package detect_test

import (
	"slices"
	"testing"

	"github.com/mickamy/mulligan/internal/detect"
)

func TestDetect(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cmdline string
		want    detect.Result
	}{
		// Non-destructive commands.
		{
			name:    "plain ls",
			cmdline: "ls -la",
			want:    detect.Result{},
		},
		{
			name:    "pipeline without destruction",
			cmdline: "make | tee out.log",
			want:    detect.Result{},
		},
		{
			name:    "empty line",
			cmdline: "",
			want:    detect.Result{},
		},

		// rm.
		{
			name:    "rm single path",
			cmdline: "rm -rf build",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "rm multiple paths",
			cmdline: "rm -rf build dist",
			want:    detect.Result{Destructive: true, Paths: []string{"build", "dist"}},
		},
		{
			name:    "rm without args is a no-op",
			cmdline: "rm",
			want:    detect.Result{},
		},
		{
			name:    "rm with flags only is a no-op",
			cmdline: "rm -rf",
			want:    detect.Result{},
		},
		{
			name:    "rm with variable is opaque",
			cmdline: "rm -rf $DIR",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "rm with glob is opaque",
			cmdline: "rm *.log",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "rm with quoted glob is opaque (conservative)",
			cmdline: "rm '*.log'",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "rm with dashdash protects dash-prefixed file",
			cmdline: "rm -- -weird-file",
			want:    detect.Result{Destructive: true, Paths: []string{"-weird-file"}},
		},
		{
			name:    "rm with quoted path containing space",
			cmdline: "rm 'my file.txt'",
			want:    detect.Result{Destructive: true, Paths: []string{"my file.txt"}},
		},
		{
			name:    "rm via absolute path",
			cmdline: "/bin/rm -rf build",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "rm behind sudo",
			cmdline: "sudo rm -rf build",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "rm behind env assignment",
			cmdline: "FOO=1 rm build",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "rm with redirect skips the target",
			cmdline: "rm build > out.log",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "rm with attached redirect",
			cmdline: "rm build 2>err.log",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},

		// mv.
		{
			name:    "mv overwrites",
			cmdline: "mv a.txt b.txt",
			want:    detect.Result{Destructive: true, Paths: []string{"a.txt", "b.txt"}},
		},
		{
			name:    "mv -n never overwrites",
			cmdline: "mv -n a.txt b.txt",
			want:    detect.Result{},
		},

		// git clean.
		{
			name:    "git clean without paths is opaque",
			cmdline: "git clean -fd",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "git clean with path",
			cmdline: "git clean -fd build",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "git clean dry-run",
			cmdline: "git clean -n",
			want:    detect.Result{},
		},
		{
			name:    "git clean dry-run combined flags",
			cmdline: "git clean -fdn",
			want:    detect.Result{},
		},

		// git reset.
		{
			name:    "git reset --hard is opaque",
			cmdline: "git reset --hard",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "git reset --hard with ref is opaque",
			cmdline: "git reset --hard HEAD~1",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "git reset --soft is safe",
			cmdline: "git reset --soft HEAD~1",
			want:    detect.Result{},
		},

		// git checkout / restore.
		{
			name:    "git checkout branch is safe",
			cmdline: "git checkout main",
			want:    detect.Result{},
		},
		{
			name:    "git checkout dashdash paths",
			cmdline: "git checkout -- src/main.go",
			want:    detect.Result{Destructive: true, Paths: []string{"src/main.go"}},
		},
		{
			name:    "git checkout dashdash dot",
			cmdline: "git checkout -- .",
			want:    detect.Result{Destructive: true, Paths: []string{"."}},
		},
		{
			name:    "git restore path",
			cmdline: "git restore src/",
			want:    detect.Result{Destructive: true, Paths: []string{"src/"}},
		},
		{
			name:    "git restore with source flag",
			cmdline: "git restore --source HEAD~1 main.go",
			want:    detect.Result{Destructive: true, Paths: []string{"main.go"}},
		},
		{
			name:    "git restore with attached source flag",
			cmdline: "git restore --source=HEAD~1 main.go",
			want:    detect.Result{Destructive: true, Paths: []string{"main.go"}},
		},
		{
			name:    "git restore without paths is safe",
			cmdline: "git restore --staged",
			want:    detect.Result{},
		},
		{
			name:    "git restore with pathspec-from-file is opaque",
			cmdline: "git restore --pathspec-from-file=list.txt",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "git -C makes paths opaque",
			cmdline: "git -C sub clean -fd build",
			want:    detect.Result{Destructive: true},
		},

		// sed.
		{
			name:    "sed in-place is opaque",
			cmdline: "sed -i '' 's/a/b/' file.txt",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "sed with GNU suffix is opaque",
			cmdline: "sed -i.bak 's/a/b/' file.txt",
			want:    detect.Result{Destructive: true},
		},
		{
			name:    "sed without -i is safe",
			cmdline: "sed 's/a/b/' file.txt",
			want:    detect.Result{},
		},

		// Compound commands.
		{
			name:    "destructive after cd",
			cmdline: "cd app && rm -rf build",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "destructive in second segment of semicolon",
			cmdline: "echo hi; rm build",
			want:    detect.Result{Destructive: true, Paths: []string{"build"}},
		},
		{
			name:    "two destructive segments merge paths",
			cmdline: "rm a.txt && rm b.txt",
			want:    detect.Result{Destructive: true, Paths: []string{"a.txt", "b.txt"}},
		},
		{
			name:    "duplicate paths are deduplicated",
			cmdline: "rm a.txt; rm a.txt",
			want:    detect.Result{Destructive: true, Paths: []string{"a.txt"}},
		},
		{
			name:    "opaque segment poisons the whole result",
			cmdline: "rm -rf build && git reset --hard",
			want:    detect.Result{Destructive: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := detect.Detect(tt.cmdline)

			if got.Destructive != tt.want.Destructive {
				t.Errorf("Detect(%q).Destructive = %v, want %v", tt.cmdline, got.Destructive, tt.want.Destructive)
			}
			if !slices.Equal(got.Paths, tt.want.Paths) {
				t.Errorf("Detect(%q).Paths = %q, want %q", tt.cmdline, got.Paths, tt.want.Paths)
			}
		})
	}
}
