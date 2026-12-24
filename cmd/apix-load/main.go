// apix-load executes a apix load test plan headlessly or starts a distributed worker node.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/service/request"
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
	flags := flag.NewFlagSet("apix-load", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	planPath := flags.String("plan", "", "path to load plan JSON file")
	dataDir := flags.String("data-dir", "", "apix data directory containing performance_config.json")
	planID := flags.String("plan-id", "", "plan ID inside performance_config.json")
	mode := flags.String("mode", "", "override load mode (fixed|ramp-up|stairs|spike)")
	concurrency := flags.Int("concurrency", 0, "override virtual user concurrency")
	durationMs := flags.Int("duration-ms", 0, "override duration in milliseconds")
	iterations := flags.Int("iterations", 0, "override iterations per virtual user")
	workers := flags.String("workers", "", "comma-separated distributed worker URLs")
	workerListen := flags.String("worker-listen", "", "start as distributed worker listening on addr (e.g. :9091)")
	workerID := flags.String("worker-id", "", "worker identifier")
	format := flags.String("format", "json", "report output format (json|csv)")
	outFile := flags.String("out", "", "optional output file path")
	help := flags.Bool("help", false, "show help")
	shortHelp := flags.Bool("h", false, "show help")

	if err := flags.Parse(args); err != nil {
		fmt.Fprintf(stderr, "invalid arguments: %v\n", err)
		return exitInput
	}
	if *help || *shortHelp {
		_, _ = io.WriteString(stdout, usageText)
		return exitOK
	}

	if *workerListen != "" {
		return runWorker(ctx, *workerListen, *workerID, stdout, stderr)
	}

	plan, err := resolvePlan(*planPath, *dataDir, *planID)
	if err != nil {
		fmt.Fprintf(stderr, "load plan error: %v\n", err)
		return exitInput
	}
	if *mode != "" {
		plan.ThreadGroup.Mode = loadtest.LoadMode(*mode)
	}
	if *concurrency > 0 {
		plan.ThreadGroup.Concurrency = *concurrency
	}
	if *durationMs > 0 {
		plan.ThreadGroup.DurationMs = *durationMs
	}
	if *iterations > 0 {
		plan.ThreadGroup.Iterations = *iterations
	}
	if *format != "json" && *format != "csv" {
		fmt.Fprintf(stderr, "unsupported format: %s\n", *format)
		return exitInput
	}

	var rep loadtest.Report
	if strings.TrimSpace(*workers) != "" {
		master := loadtest.NewMasterCoordinator(nil)
		for _, w := range strings.Split(*workers, ",") {
			w = strings.TrimSpace(w)
			if w != "" {
				master.Register(w)
			}
		}
		rep, err = master.Execute(ctx, plan)
	} else {
		rep, err = loadtest.Run(ctx, plan, loadtest.RunOptions{Sender: request.New()})
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return exitCancelled
		}
		fmt.Fprintf(stderr, "execution failed: %v\n", err)
		return exitFailed
	}

	var writer io.Writer = stdout
	if *outFile != "" {
		f, err := os.Create(*outFile)
		if err != nil {
			fmt.Fprintf(stderr, "open output file: %v\n", err)
			return exitFailed
		}
		defer f.Close()
		writer = f
	}
	if *format == "csv" {
		err = loadtest.ExportCSV(writer, rep)
	} else {
		err = loadtest.ExportJSON(writer, rep)
	}
	if err != nil {
		fmt.Fprintf(stderr, "write report: %v\n", err)
		return exitFailed
	}
	if ctx.Err() != nil {
		return exitCancelled
	}
	return exitOK
}

func resolvePlan(planPath, dataDir, planID string) (loadtest.Plan, error) {
	if planPath != "" {
		data, err := os.ReadFile(planPath)
		if err != nil {
			return loadtest.Plan{}, err
		}
		var plan loadtest.Plan
		if err := json.Unmarshal(data, &plan); err == nil && len(plan.Steps) > 0 {
			return plan, nil
		}
		var doc loadtest.ConfigDocument
		if err := json.Unmarshal(data, &doc); err == nil && len(doc.Plans) > 0 {
			return pickPlan(doc.Plans, planID)
		}
		return loadtest.Plan{}, errors.New("file does not contain a valid load plan")
	}
	plans, err := loadtest.LoadConfig(dataDir)
	if err != nil {
		return loadtest.Plan{}, err
	}
	return pickPlan(plans, planID)
}

func pickPlan(plans []loadtest.Plan, planID string) (loadtest.Plan, error) {
	if len(plans) == 0 {
		return loadtest.Plan{}, errors.New("no load plans found")
	}
	if planID == "" {
		return plans[0], nil
	}
	for _, p := range plans {
		if p.ID == planID || p.Name == planID {
			return p, nil
		}
	}
	return loadtest.Plan{}, fmt.Errorf("plan %q not found", planID)
}

func runWorker(ctx context.Context, addr, id string, stdout, stderr io.Writer) int {
	if id == "" {
		id = "worker-" + storage.NewID()[:6]
	}
	ws := &loadtest.WorkerServer{ID: id, Sender: request.New()}
	srv := &http.Server{Addr: addr, Handler: ws.Handler()}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	fmt.Fprintf(stdout, "apix-load worker %s listening on %s\n", id, addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "worker error: %v\n", err)
		return exitFailed
	}
	return exitOK
}

const usageText = `Usage: apix-load [flags]
  --plan <file>           Path to a load plan JSON file or performance_config.json
  --data-dir <dir>        Data directory containing performance_config.json
  --plan-id <id>          Select a specific plan ID or name
  --mode <mode>           Override mode: fixed, ramp-up, stairs, spike
  --concurrency <n>       Override virtual user count
  --duration-ms <ms>      Override duration in milliseconds
  --iterations <n>        Override iterations per virtual user
  --workers <urls>        Comma-separated worker base URLs for distributed execution
  --worker-listen <addr>  Run as a distributed worker node (e.g. :9091)
  --worker-id <id>        Optional worker identifier
  --format <json|csv>     Output format (default: json)
  --out <file>            Write report to file instead of stdout
`
