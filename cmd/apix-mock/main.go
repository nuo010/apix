// apix-mock runs a configured apix Mock Server headlessly for CI or server hosting.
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

	"github.com/apix/apix/internal/mockserver"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/storage"
)

const (
	exitOK    = 0
	exitError = 1
	exitInput = 2
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("apix-mock", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dataDir := flags.String("data-dir", "", "apix data directory (defaults to APIX_HOME / config dir)")
	serverRef := flags.String("server", "", "Mock Server ID or name")
	host := flags.String("host", "", "Override bind host")
	port := flags.Int("port", -1, "Override bind port (0 for random)")
	help := flags.Bool("help", false, "Show usage")
	shortHelp := flags.Bool("h", false, "Show usage")

	// Support optional `mock run` / `run` subcommand prefix for ergonomics.
	if len(args) > 0 && args[0] == "run" {
		args = args[1:]
	}
	if err := flags.Parse(args); err != nil {
		fmt.Fprintf(stderr, "apix-mock: invalid arguments: %v\n", err)
		return exitInput
	}
	if *help || *shortHelp {
		fmt.Fprintln(stdout, "Usage: apix-mock [run] --server <id|name> [--data-dir <dir>] [--host <host>] [--port <port>]")
		fmt.Fprintln(stdout, "Environment: APIX_MOCK_API_KEY overrides the server's x-api-key requirement.")
		return exitOK
	}

	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		var err error
		dir, err = storage.Dir()
		if err != nil {
			fmt.Fprintf(stderr, "apix-mock: locate data dir: %v\n", err)
			return exitInput
		}
	}

	msStore, err := mockserver.OpenStore(dir)
	if err != nil {
		fmt.Fprintf(stderr, "apix-mock: open mock store: %v\n", err)
		return exitError
	}

	var cfg mockserver.ServerConfig
	if strings.TrimSpace(*serverRef) == "" {
		all := msStore.List()
		if len(all) == 1 {
			cfg = all[0]
		} else {
			fmt.Fprintln(stderr, "apix-mock: --server <id|name> is required")
			return exitInput
		}
	} else {
		var ok bool
		cfg, ok = msStore.Get(*serverRef)
		if !ok {
			fmt.Fprintf(stderr, "apix-mock: server %q not found\n", *serverRef)
			return exitInput
		}
	}

	if strings.TrimSpace(*host) != "" {
		cfg.Host = strings.TrimSpace(*host)
	}
	if *port >= 0 {
		cfg.Port = *port
	}
	if envKey := os.Getenv("APIX_MOCK_API_KEY"); envKey != "" {
		cfg.APIKey = envKey
	}

	var collections []model.Collection
	if disk, err := store.Open(dir); err == nil {
		collections = disk.Collections().List()
	}

	mgr := mockserver.NewManager()
	addr, err := mgr.Start(cfg, collections)
	if err != nil {
		fmt.Fprintf(stderr, "apix-mock: start failed: %v\n", err)
		return exitError
	}
	defer mgr.StopAll()

	fmt.Fprintf(stdout, "apix-mock: serving %q on http://%s\n", cfg.Name, addr)
	<-ctx.Done()
	return exitOK
}
