// apix-mcp runs apix's built-in JSON-RPC 2.0 STDIO MCP Server for AI clients.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/apix/apix/internal/mcp"
	"github.com/apix/apix/internal/storage"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("apix-mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dataDir := flags.String("data-dir", "", "apix data directory (defaults to APIX_HOME / config dir)")
	workspaceID := flags.String("workspace", "", "Default workspace ID")
	help := flags.Bool("help", false, "Show usage")
	shortHelp := flags.Bool("h", false, "Show usage")

	if err := flags.Parse(args); err != nil {
		fmt.Fprintf(stderr, "apix-mcp: invalid arguments: %v\n", err)
		return 2
	}
	if *help || *shortHelp {
		fmt.Fprintln(stderr, "Usage: apix-mcp [--data-dir <dir>] [--workspace <id>]")
		fmt.Fprintln(stderr, "Serves JSON-RPC 2.0 MCP over STDIO (stdout is strictly JSON-RPC).")
		return 0
	}

	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		var err error
		dir, err = storage.Dir()
		if err != nil {
			fmt.Fprintf(stderr, "apix-mcp: locate data dir: %v\n", err)
			return 2
		}
	}

	srv := mcp.NewServer(mcp.Options{
		BaseDir:          dir,
		DefaultWorkspace: *workspaceID,
		ErrOut:           stderr,
	})
	if err := srv.Serve(ctx, stdin, stdout); err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "apix-mcp: serve error: %v\n", err)
		return 1
	}
	return 0
}
