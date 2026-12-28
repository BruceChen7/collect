package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/mcpserver"
)

func main() {
	debug.SetGCPercent(50)
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("collect-mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", "", "Collect data directory (default: $COLLECT_DATA_DIR or the app data directory)")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "collect-mcp: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	version := core.App().Version
	if version == "" {
		version = "dev"
	}
	if *showVersion {
		fmt.Fprintln(stdout, version)
		return 0
	}
	dir, err := mcpserver.ResolveDataDir(*dataDir, core.App().ID, os.Getenv)
	if err != nil {
		fmt.Fprintf(stderr, "collect-mcp: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cat := mcpserver.NewCatalog(dir)
	transport := mcpserver.StdioTransport(os.Stdin, os.Stdout)
	if err := mcpserver.NewServer(cat, version).Run(ctx, transport); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "collect-mcp: %v\n", err)
		return 1
	}
	return 0
}
