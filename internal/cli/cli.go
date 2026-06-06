package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/mickamy/mulligan/internal/exit"
	"github.com/mickamy/mulligan/internal/hook"
	"github.com/mickamy/mulligan/internal/snap"
)

// snapTimeout caps how long a preexec snapshot may stall the shell.
const snapTimeout = 10 * time.Second

type command struct {
	name    string
	summary string
	run     func(args []string, stdout, stderr io.Writer) int
	usage   func(w io.Writer)
}

var commands = []command{
	{
		name:    "snap",
		summary: "Snapshot paths before a destructive command (used by the shell hook)",
		run:     runSnap,
		usage:   printSnapUsage,
	},
	{
		name:    "list",
		summary: "List snapshot generations",
		run:     notImplemented,
		usage:   printListUsage,
	},
	{
		name:    "diff",
		summary: "Show changes against a generation",
		run:     notImplemented,
		usage:   printDiffUsage,
	},
	{
		name:    "restore",
		summary: "Restore files from a generation",
		run:     notImplemented,
		usage:   printRestoreUsage,
	},
	{
		name:    "hook",
		summary: "Print the shell hook snippet",
		run:     runHook,
		usage:   printHookUsage,
	},
	{
		name:    "prune",
		summary: "Garbage-collect old generations and orphans",
		run:     notImplemented,
		usage:   printPruneUsage,
	},
	{
		name:    "ps",
		summary: "Show hook and store status",
		run:     notImplemented,
		usage:   printPsUsage,
	},
}

func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runUndo(nil, stdout, stderr)
	}

	name := args[0]
	rest := args[1:]

	for _, c := range commands {
		if c.name == name {
			for _, a := range rest {
				if a == "--help" || a == "-h" {
					c.usage(stdout)

					return exit.OK
				}
			}

			return c.run(rest, stdout, stderr)
		}
	}

	fmt.Fprintf(stderr, "mulligan: unknown command %q\n", name)
	fmt.Fprintln(stderr, "Run 'mulligan --help' for a list of commands.")

	return exit.Usage
}

// runUndo is the default action: show the diff against the latest
// generation, confirm, and restore.
func runUndo(args []string, stdout, stderr io.Writer) int {
	return notImplemented(args, stdout, stderr)
}

func runSnap(args []string, _, stderr io.Writer) int {
	fs := flag.NewFlagSet("snap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cmdline := fs.String("cmd", "", "the command line about to run")

	if err := fs.Parse(args); err != nil {
		return exit.Usage
	}

	if *cmdline == "" {
		fmt.Fprintln(stderr, "mulligan snap: --cmd is required")

		return exit.Usage
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "mulligan snap: %v\n", err)

		return exit.Error
	}

	ctx, cancel := context.WithTimeout(context.Background(), snapTimeout)
	defer cancel()

	r, err := snap.Snap(ctx, *cmdline, cwd, snap.Options{})
	if err != nil {
		fmt.Fprintf(stderr, "mulligan snap: %v\n", err)

		return exit.Error
	}

	// Success is silent: the hook runs this before every destructive
	// command and must not pollute the prompt.
	for _, p := range r.Failed {
		fmt.Fprintf(stderr, "mulligan snap: failed to snapshot %s\n", p)
	}

	return exit.OK
}

func runHook(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "zsh" {
		printHookUsage(stderr)

		return exit.Usage
	}

	fmt.Fprint(stdout, hook.Zsh())

	return exit.OK
}

func PrintUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan — undo for destructive shell commands.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan [<command>] [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  With no command, mulligan reviews the latest snapshot and restores it.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "COMMANDS:")

	width := 0

	for _, c := range commands {
		width = max(width, len(c.name))
	}

	for _, c := range commands {
		fmt.Fprintf(w, "  %-*s  %s\n", width, c.name, c.summary)
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "EXAMPLES:")
	fmt.Fprintln(w, "  # Install the zsh hook (add to your .zshrc)")
	fmt.Fprintln(w, "  eval \"$(mulligan hook zsh)\"")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  # Oops — rm -rf'd the wrong directory? Take a mulligan")
	fmt.Fprintln(w, "  mulligan")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  # Restore a single file from three generations back")
	fmt.Fprintln(w, "  mulligan restore src/main.go --gen 3")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --version, -v    Print mulligan version")
	fmt.Fprintln(w, "  --help, -h       Show this help")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run 'mulligan <command> --help' for command-specific flags.")
	fmt.Fprintln(w, "More: https://github.com/mickamy/mulligan")
}

func printSnapUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan snap — snapshot paths before a destructive command.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Called by the shell hook; not usually run by hand.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan snap --cmd <command line>")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "EXAMPLES:")
	fmt.Fprintln(w, "  mulligan snap --cmd \"rm -rf build\"")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --cmd <string>   The command line about to run")
	fmt.Fprintln(w, "  --help, -h       Show this help")
}

func printListUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan list — list snapshot generations.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan list [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --json           Emit generations as JSON")
	fmt.Fprintln(w, "  --help, -h       Show this help")
}

func printDiffUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan diff — show changes against a generation.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan diff [gen]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "EXAMPLES:")
	fmt.Fprintln(w, "  mulligan diff        # against the latest generation")
	fmt.Fprintln(w, "  mulligan diff 3      # against generation 3")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --help, -h       Show this help")
}

func printRestoreUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan restore — restore files from a generation.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan restore <path> [--gen N]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "EXAMPLES:")
	fmt.Fprintln(w, "  mulligan restore src/main.go")
	fmt.Fprintln(w, "  mulligan restore build/ --gen 3")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --gen <n>        Generation to restore from (default: latest)")
	fmt.Fprintln(w, "  --help, -h       Show this help")
}

func printHookUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan hook — print the shell hook snippet.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan hook zsh")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Add to your .zshrc:")
	fmt.Fprintln(w, "  eval \"$(mulligan hook zsh)\"")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --help, -h       Show this help")
}

func printPruneUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan prune — garbage-collect old generations and orphans.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan prune [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --all            Remove all snapshots, not just expired ones")
	fmt.Fprintln(w, "  --help, -h       Show this help")
}

func printPsUsage(w io.Writer) {
	fmt.Fprintln(w, "mulligan ps — show hook and store status.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  mulligan ps")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "FLAGS:")
	fmt.Fprintln(w, "  --help, -h       Show this help")
}

func notImplemented(_ []string, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "mulligan: not implemented yet")

	return exit.NotImplemented
}
