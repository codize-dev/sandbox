package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/codize-dev/sandbox/internal/handler"
	intmw "github.com/codize-dev/sandbox/internal/middleware"
	"github.com/codize-dev/sandbox/internal/sandbox"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/spf13/cobra"
)

var serveCmd = &cobra.Command{
	Use:  "serve",
	RunE: runServe,
}

var (
	flagPort           int
	flagRunTimeout     int
	flagCompileTimeout int
	flagOutputLimit    int
	flagMaxFiles       int
	flagMaxFileSize    int
	flagMaxStdinSize   int
	flagMaxBodySize    int
	flagMaxConcurrency int
	flagMaxQueueSize   int
	flagQueueTimeout   int
	flagMetrics        bool
)

func defaultPort() int {
	if v := os.Getenv("PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			return p
		}
	}
	return 8080
}

func init() {
	rootCmd.AddCommand(serveCmd)

	f := serveCmd.Flags()
	f.IntVar(&flagPort, "port", defaultPort(), "port to listen on (default overridden by PORT env var)")
	f.IntVar(&flagRunTimeout, "run-timeout", 30, "sandbox run timeout in seconds")
	f.IntVar(&flagCompileTimeout, "compile-timeout", 30, "sandbox compile timeout in seconds")
	f.IntVar(&flagOutputLimit, "output-limit", 1<<20, "maximum combined output bytes")
	f.IntVar(&flagMaxFiles, "max-files", 10, "maximum number of files per request")
	f.IntVar(&flagMaxFileSize, "max-file-size", 256<<10, "maximum file size in bytes per file")
	f.IntVar(&flagMaxStdinSize, "max-stdin-size", 1<<20, "maximum stdin size in bytes (post-decode when base64_encoded is true; wire bytes otherwise)")
	f.IntVar(&flagMaxBodySize, "max-body-size", 5<<20, "maximum request body size in bytes")
	f.IntVar(&flagMaxConcurrency, "max-concurrency", 10, "maximum number of concurrent sandbox executions")
	f.IntVar(&flagMaxQueueSize, "max-queue-size", 50, "maximum number of requests waiting in the execution queue")
	f.IntVar(&flagQueueTimeout, "queue-timeout", 30, "maximum time in seconds a request waits in the execution queue")
	f.BoolVar(&flagMetrics, "metrics", false, "enable /metrics endpoint")
}

func runServe(_ *cobra.Command, _ []string) error {
	for _, c := range []struct {
		name  string
		value int
	}{
		{"--port", flagPort},
		{"--run-timeout", flagRunTimeout},
		{"--compile-timeout", flagCompileTimeout},
		{"--output-limit", flagOutputLimit},
		{"--max-files", flagMaxFiles},
		{"--max-file-size", flagMaxFileSize},
		{"--max-stdin-size", flagMaxStdinSize},
		{"--max-body-size", flagMaxBodySize},
		{"--max-concurrency", flagMaxConcurrency},
		{"--queue-timeout", flagQueueTimeout},
	} {
		if c.value <= 0 {
			return fmt.Errorf("%s must be a positive integer, got %d", c.name, c.value)
		}
	}

	if flagMaxQueueSize < 0 {
		return fmt.Errorf("--max-queue-size must be a non-negative integer, got %d", flagMaxQueueSize)
	}

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	cfg := sandbox.Config{
		RunTimeout:     flagRunTimeout,
		CompileTimeout: flagCompileTimeout,
		OutputLimit:    flagOutputLimit,
	}

	runner := sandbox.NewRunner(cfg)
	// Refuse to serve when nsjail cannot run a program on this host:
	// every request would fail, and the failure is only visible here.
	if err := runner.SelfCheck(context.Background()); err != nil {
		slog.Error("sandbox self-check failed", "error", err)
		return err
	}

	h := &handler.Handler{
		Runner:       runner,
		MaxFiles:     flagMaxFiles,
		MaxFileSize:  flagMaxFileSize,
		MaxStdinSize: flagMaxStdinSize,
	}

	metrics := &intmw.ConcurrencyMetrics{}

	e := echo.New()
	e.HTTPErrorHandler = handler.NewHTTPErrorHandler()
	e.Use(middleware.Recover())
	e.Use(middleware.RequestLogger())
	e.Use(middleware.BodyLimit(int64(flagMaxBodySize)))
	e.GET("/healthz", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})
	if flagMetrics {
		e.GET("/metrics", intmw.MetricsHandler(metrics, flagMaxConcurrency, flagMaxQueueSize))
	}
	e.POST("/v1/run", h.RunHandler, intmw.ConcurrencyLimiter(intmw.ConcurrencyConfig{
		MaxConcurrency: flagMaxConcurrency,
		MaxQueueSize:   flagMaxQueueSize,
		QueueTimeout:   time.Duration(flagQueueTimeout) * time.Second,
		Metrics:        metrics,
	}))

	sc := echo.StartConfig{
		Address: fmt.Sprintf(":%d", flagPort),
		BeforeServeFunc: func(s *http.Server) error {
			// Override Echo v5's default HTTP server timeouts.
			s.ReadHeaderTimeout = 10 * time.Second // Slowloris mitigation (GoSec G112)
			s.ReadTimeout = 30 * time.Second       // Echo v5 default; explicit for resilience against upstream changes
			s.IdleTimeout = 30 * time.Second       // Keep-alive connections: time to wait for the next request
			// WriteTimeout is reset on each request header read and bounds
			// the total time from header read to response completion,
			// including handler execution. It must therefore exceed the
			// maximum sandbox execution duration (compile + run + margin).
			s.WriteTimeout = time.Duration(flagQueueTimeout+flagRunTimeout+flagCompileTimeout)*time.Second + 30*time.Second
			return nil
		},
	}
	if err := sc.Start(context.Background(), e); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("failed to start server", "error", err)
		return err
	}
	return nil
}
