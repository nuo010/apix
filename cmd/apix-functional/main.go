// apix-functional executes a cross-collection functional test suite headlessly
// and emits JSON or JUnit XML reports with CI exit codes.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/apix/apix/internal/functional"
	"github.com/apix/apix/internal/runner"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/storage"
)

const (
	exitOK        = 0
	exitFailed    = 1
	exitInput     = 2
	exitCancelled = 130
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("apix-functional", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dataDir := flags.String("data-dir", "", "apix data directory")
	configPath := flags.String("config", "", "Path to functional_config.json (defaults to <data-dir>/functional_config.json)")
	suiteRef := flags.String("suite", "", "Suite ID or name")
	envID := flags.String("environment", "", "Override environment ID")
	bail := flags.Bool("bail", false, "Stop execution on first failed step")
	reportFormat := flags.String("report-format", "json", "Output format: json or junit")
	help := flags.Bool("help", false, "Show usage")
	shortHelp := flags.Bool("h", false, "Show usage")

	if err := flags.Parse(args); err != nil {
		fmt.Fprintf(stderr, "apix-functional: invalid arguments: %v\n", err)
		return exitInput
	}
	if *help || *shortHelp {
		fmt.Fprintln(stdout, "Usage: apix-functional --suite <id|name> [--data-dir <dir>] [--config <path>] [--environment <id>] [--bail] [--report-format json|junit]")
		return exitOK
	}
	if *reportFormat != "json" && *reportFormat != "junit" {
		fmt.Fprintln(stderr, "apix-functional: --report-format must be json or junit")
		return exitInput
	}

	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		var err error
		dir, err = storage.Dir()
		if err != nil {
			fmt.Fprintf(stderr, "apix-functional: locate data dir: %v\n", err)
			return exitInput
		}
	}

	var fStore *functional.Store
	var err error
	if strings.TrimSpace(*configPath) != "" {
		fStore, err = functional.OpenFile(*configPath)
	} else {
		fStore, err = functional.OpenStore(dir)
	}
	if err != nil {
		fmt.Fprintf(stderr, "apix-functional: open config: %v\n", err)
		return exitInput
	}

	var suite functional.Suite
	if strings.TrimSpace(*suiteRef) == "" {
		all := fStore.List()
		if len(all) == 1 {
			suite = all[0]
		} else {
			fmt.Fprintln(stderr, "apix-functional: --suite <id|name> is required")
			return exitInput
		}
	} else {
		var ok bool
		suite, ok = fStore.Get(*suiteRef)
		if !ok {
			fmt.Fprintf(stderr, "apix-functional: suite %q not found\n", *suiteRef)
			return exitInput
		}
	}

	disk, err := store.Open(dir)
	if err != nil {
		fmt.Fprintf(stderr, "apix-functional: open data store: %v\n", err)
		return exitInput
	}

	report := functional.Run(
		ctx,
		request.New(),
		disk.Collections().List(),
		disk.Environments().List(),
		disk.Settings().Get(),
		suite,
		functional.RunOptions{Bail: *bail, EnvironmentID: *envID},
	)

	if *reportFormat == "junit" {
		err = functional.WriteJUnit(stdout, report)
	} else {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(report)
	}
	if err != nil {
		fmt.Fprintf(stderr, "apix-functional: write report: %v\n", err)
		return exitFailed
	}

	switch report.Outcome {
	case runner.Passed:
		return exitOK
	case runner.Cancelled:
		return exitCancelled
	default:
		return exitFailed
	}
}
