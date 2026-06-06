package detect

import (
	"path/filepath"
	"slices"
	"strings"
)

// Result is the analysis of one command line.
//
// Destructive with empty Paths means the targets are opaque (e.g.,
// git reset --hard, or paths the shell would expand) and the caller
// must fall back to a wider snapshot scope.
type Result struct {
	Destructive bool
	// Paths holds the path tokens as typed, unexpanded: ~ expansion is
	// up to the caller. Tokens needing shell expansion ($VAR, globs)
	// never appear here; they make the result opaque instead.
	Paths []string
}

// Detect reports whether cmdline contains a destructive command and
// which paths it names. Compound commands (;, &&, ||, |) are analyzed
// per segment; if any destructive segment is opaque, the whole result
// is opaque.
func Detect(cmdline string) Result {
	destructive := false
	opaque := false

	var paths []string

	for _, seg := range segments(cmdline) {
		r := analyze(seg)
		if !r.Destructive {
			continue
		}

		destructive = true

		if len(r.Paths) == 0 {
			opaque = true
		}

		for _, p := range r.Paths {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}

	if !destructive || opaque {
		return Result{Destructive: destructive}
	}

	return Result{Destructive: true, Paths: paths}
}

func analyze(tokens []string) Result {
	tokens = stripWrappers(tokens)
	if len(tokens) == 0 {
		return Result{}
	}

	args := tokens[1:]

	switch filepath.Base(tokens[0]) {
	case "rm":
		return pathCommand(args, nil)
	case "mv":
		if hasFlag(args, "-n") {
			// -n (no-clobber) never overwrites.
			return Result{}
		}

		return pathCommand(args, nil)
	case "git":
		return gitCommand(args)
	case "sed":
		return sedCommand(args)
	}

	return Result{}
}

// pathCommand handles commands whose non-flag arguments are all paths
// (rm, mv). No path arguments at all means a no-op, not destruction.
func pathCommand(args []string, valueFlags map[string]bool) Result {
	paths, opaque := pathArgs(args, valueFlags)
	if opaque {
		return Result{Destructive: true}
	}

	if len(paths) == 0 {
		return Result{}
	}

	return Result{Destructive: true, Paths: paths}
}

func gitCommand(args []string) Result {
	i := 0
	opaque := false

	for i < len(args) && strings.HasPrefix(args[i], "-") {
		switch args[i] {
		case "-C":
			// -C moves the path base, so extracted paths would be
			// relative to the wrong directory.
			opaque = true
			i += 2
		case "-c", "--git-dir", "--work-tree":
			i += 2
		default:
			i++
		}
	}

	if i >= len(args) {
		return Result{}
	}

	r := gitSubcommand(args[i], args[i+1:])
	if opaque && r.Destructive {
		r.Paths = nil
	}

	return r
}

func gitSubcommand(sub string, rest []string) Result {
	switch sub {
	case "clean":
		if hasFlag(rest, "-n") || hasFlag(rest, "--dry-run") {
			return Result{}
		}

		paths, opaque := pathArgs(rest, nil)
		if opaque {
			paths = nil
		}

		// No paths is the common case: clean whatever is untracked.
		return Result{Destructive: true, Paths: paths}
	case "reset":
		if hasFlag(rest, "--hard") {
			return Result{Destructive: true}
		}

		return Result{}
	case "checkout":
		// Only the `checkout -- <paths>` form discards changes; plain
		// `checkout <branch>` refuses to clobber dirty files.
		for j, t := range rest {
			if t != "--" {
				continue
			}

			paths, opaque := pathArgs(rest[j+1:], nil)
			if opaque {
				return Result{Destructive: true}
			}

			if len(paths) == 0 {
				return Result{}
			}

			return Result{Destructive: true, Paths: paths}
		}

		return Result{}
	case "restore":
		paths, opaque := pathArgs(rest, map[string]bool{
			"-s":                   true,
			"--source":             true,
			"--pathspec-from-file": true,
		})
		if opaque {
			return Result{Destructive: true}
		}

		if len(paths) == 0 {
			// restore requires a pathspec; without one it only works
			// via --pathspec-from-file, whose contents we cannot see.
			if hasFlagPrefix(rest, "--pathspec-from-file") {
				return Result{Destructive: true}
			}

			return Result{}
		}

		return Result{Destructive: true, Paths: paths}
	}

	return Result{}
}

func sedCommand(args []string) Result {
	for _, a := range args {
		if a == "--" {
			break
		}

		// Which files sed edits is hard to extract reliably (BSD and
		// GNU disagree on -i syntax), so treat in-place mode as opaque.
		if a == "-i" || strings.HasPrefix(a, "-i") || strings.HasPrefix(a, "--in-place") {
			return Result{Destructive: true}
		}
	}

	return Result{}
}

// pathArgs extracts path tokens from command arguments, skipping flags,
// flag values, and shell redirections. opaque reports that a path needs
// shell expansion ($VAR, backquotes, globs) and cannot be trusted.
func pathArgs(args []string, valueFlags map[string]bool) (paths []string, opaque bool) {
	afterDashDash := false

	for i := 0; i < len(args); i++ {
		t := args[i]

		if isRedirectOp(t) {
			i++ // also skip the redirection target

			continue
		}

		if startsWithRedirect(t) {
			continue
		}

		if !afterDashDash {
			if t == "--" {
				afterDashDash = true

				continue
			}

			if strings.HasPrefix(t, "-") && t != "-" {
				if valueFlags[t] {
					i++ // skip the flag's value
				}

				continue
			}
		}

		if strings.ContainsAny(t, "$`*?[") {
			opaque = true
		}

		paths = append(paths, t)
	}

	if opaque {
		return nil, true
	}

	return paths, false
}

// wrappers are command prefixes that delegate to the real command.
var wrappers = map[string]bool{
	"sudo":    true,
	"env":     true,
	"command": true,
	"exec":    true,
	"nohup":   true,
	"time":    true,
}

func stripWrappers(tokens []string) []string {
	for len(tokens) > 0 && (wrappers[tokens[0]] || isAssignment(tokens[0])) {
		tokens = tokens[1:]
	}

	return tokens
}

// isAssignment reports whether t is an environment assignment prefix
// like FOO=bar.
func isAssignment(t string) bool {
	i := strings.IndexByte(t, '=')
	if i <= 0 {
		return false
	}

	for j, c := range t[:i] {
		switch {
		case c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
		case j > 0 && c >= '0' && c <= '9':
		default:
			return false
		}
	}

	return true
}

func hasFlag(args []string, flag string) bool {
	short := len(flag) == 2 && flag[0] == '-' && flag[1] != '-'

	for _, a := range args {
		if a == "--" {
			break
		}

		if a == flag {
			return true
		}

		// Combined short options: -fdn matches -n.
		if short && strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") &&
			strings.ContainsRune(a[1:], rune(flag[1])) {
			return true
		}
	}

	return false
}

func hasFlagPrefix(args []string, prefix string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}

		if strings.HasPrefix(a, prefix) {
			return true
		}
	}

	return false
}

func isRedirectOp(t string) bool {
	switch strings.TrimLeft(t, "0123456789") {
	case ">", ">>", "<", ">&", "<&", ">|":
		return true
	}

	return false
}

func startsWithRedirect(t string) bool {
	s := strings.TrimLeft(t, "0123456789")

	return strings.HasPrefix(s, ">") || strings.HasPrefix(s, "<")
}
