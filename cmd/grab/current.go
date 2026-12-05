// What this file does: Implements the "grab current app" CLI subcommand that launches the local browser Visual Studio for the active project.
// What happens if deleted: Users cannot run "grab current app" from the GRAB CLI to open the visual studio.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"grab/internal/studio"
)

func runCurrentAppContext(ctx context.Context, args []string, stdout, stderr io.Writer, ready chan<- string) int {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Fprintln(stdout, usageText)
			return 0
		}
	}

	reordered := reorderFlags(args, map[string]bool{
		"dir":      true,
		"addr":     true,
		"siblings": true,
	})

	fs := flag.NewFlagSet("current app", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", ".", "Active project directory")
	addr := fs.String("addr", "127.0.0.1:0", "Loopback bind address for local visual studio")
	noOpen := fs.Bool("no-open", false, "Start studio server without opening the desktop browser")
	siblingsRaw := fs.String("siblings", "", "Optional comma-separated sibling *.progress directories")

	if err := fs.Parse(reordered); err != nil {
		return writeCLIError(false, stdout, stderr, err, 2)
	}

	targetDir := strings.TrimSpace(*dir)
	if fs.NArg() == 1 && targetDir == "." {
		targetDir = fs.Arg(0)
	} else if fs.NArg() > 0 {
		return writeCLIError(false, stdout, stderr, fmt.Errorf("unexpected positional arguments: %v", fs.Args()), 2)
	}

	var siblings []string
	if strings.TrimSpace(*siblingsRaw) != "" {
		for _, part := range strings.Split(*siblingsRaw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				siblings = append(siblings, p)
			}
		}
	}

	ws, err := studio.NewWorkspace(targetDir, siblings)
	if err != nil {
		return writeCLIError(false, stdout, stderr, err, 1)
	}
	srv, err := studio.NewServer(ws)
	if err != nil {
		return writeCLIError(false, stdout, stderr, err, 1)
	}

	if err := studio.Serve(ctx, srv, studio.ServeOptions{
		Addr:    *addr,
		NoOpen:  *noOpen,
		Stdout:  stdout,
		Stderr:  stderr,
		ReadyCh: ready,
	}); err != nil {
		return writeCLIError(false, stdout, stderr, err, 1)
	}
	return 0
}
