package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/crawler"
	"github.com/foomo/walker/go/internal/metrics"
	"github.com/foomo/walker/go/internal/reports"
	"github.com/foomo/walker/go/internal/service"
	yaml "gopkg.in/yaml.v3"
)

const (
	pathReports = "/reports"
	pathService = "/service"

	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
)

func htmlIndex() string {
	return `<html>
			<head><title>Walker</title></head>
			<body>
			<style>
				body {
					color: black;
					font-family: 'Courier New', Courier, monospace;

				}
				table {
					border-collapse: collapse;
					border: 1px solid black;
					width: 100%;
				}
				table tr, table tr td {
					padding: 0.5rem;
					border: 1px solid black;
				}
			</style>
			<h1>walker</h1>
			<ul>
				<li><a href="/status">crawling status</a></li>
				<li><a href="/metrics">prometheus metrics scraping endpoint</a></li>
			</ul>

			` + reports.GetReportHandlerMenuHTML(pathReports) + `
			</body>
		</html>`
}

func newHandler(w *crawler.Walker, conf *config.Config, confYAML string, metricsHandler http.Handler) http.Handler {
	reportHandler := reports.GetReportHandler(pathReports)
	serveReports := func(rw http.ResponseWriter, r *http.Request) {
		completeStatus, runningStatus := w.Statuses()
		reportHandler(rw, r, completeStatus, runningStatus)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(rw, htmlIndex())
	})
	mux.Handle("/metrics", metricsHandler)
	mux.HandleFunc("/status", func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(rw, ":::::::::::::::::: STATUS ::::::::::::::::::\n\nrunning with config:\n\n"+confYAML+"\n")
		reports.PrintStatus(rw, w.Status())
	})
	mux.HandleFunc(pathReports, serveReports)
	mux.HandleFunc(pathReports+"/", serveReports)
	mux.Handle(pathService+"/", service.NewDefaultServiceGoTSRPCProxy(service.New(w, conf)))
	return mux
}

// newLogger is the slog logger of walker - text for people, the macOS app
// shows it in its log view, json for log collectors
func newLogger(level, format string) (*slog.Logger, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("unknown log level %q - debug, info, warn or error", level)
	}
	opts := &slog.HandlerOptions{Level: l}
	switch format {
	case "text":
		return slog.New(slog.NewTextHandler(os.Stderr, opts)), nil
	case "json":
		return slog.New(slog.NewJSONHandler(os.Stderr, opts)), nil
	}
	return nil, fmt.Errorf("unknown log format %q - text or json", format)
}

func main() {
	exitOnStdinClose := flag.Bool("exit-on-stdin-close", false, "exit when stdin is closed - the macOS app holds it open, so walker never outlives the app")
	logLevel := flag.String("log-level", "info", "debug, info, warn or error")
	logFormat := flag.String("log-format", "text", "text or json")
	flag.Parse()
	if len(flag.Args()) != 1 {
		fmt.Fprintln(os.Stderr, "usage:", os.Args[0], "[-exit-on-stdin-close] [-log-level info] [-log-format text] path/to/config.yaml")
		os.Exit(1)
	}
	logger, err := newLogger(*logLevel, *logFormat)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if *exitOnStdinClose {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			slog.Info("stdin closed, exiting")
			stop()
		}()
	}
	err = run(ctx, flag.Arg(0))
	stop()
	if err != nil {
		slog.Error("walker failed", "error", err)
		os.Exit(1)
	}
}

// run walks and serves until ctx is done
func run(ctx context.Context, configPath string) error {
	conf, err := config.Get(configPath)
	if err != nil {
		return fmt.Errorf("could not load the config: %w", err)
	}
	confYAML, err := yaml.Marshal(conf)
	if err != nil {
		return fmt.Errorf("could not print the config: %w", err)
	}
	slog.Info("starting walker",
		"config", configPath,
		"addr", conf.Addr,
		"target", conf.Target.BaseURL,
		"paths", conf.Target.Paths,
		"concurrency", conf.Concurrency,
		"interval", conf.Interval,
		"shaperoot", conf.ShapeRoot,
	)
	slog.Debug("config", "yaml", string(confYAML))

	m := metrics.New()
	w := crawler.New(m)
	defer w.Stop()
	m.Collect(w.Statuses)
	// the scrape loop logs its cycles, the completed statuses are not needed here
	if _, err := w.Walk(ctx, conf, crawler.Options{}); err != nil {
		return fmt.Errorf("could not start walking: %w", err)
	}

	srv := &http.Server{
		Addr:              conf.Addr,
		Handler:           newHandler(w, conf, string(confYAML), m.Handler()),
		ReadHeaderTimeout: readHeaderTimeout,
	}
	served := make(chan error, 1)
	go func() { served <- srv.ListenAndServe() }()
	select {
	case err := <-served:
		return fmt.Errorf("could not serve on %s: %w", conf.Addr, err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("could not shut down the server: %w", err)
	}
	return nil
}
