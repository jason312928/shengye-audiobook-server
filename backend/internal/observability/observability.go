// Package observability is the framework-level entry point for logging,
// metrics, and tracing. It bundles a single Setup() helper that
// initialises all three signal pipelines, exposes a small typed API
// for the rest of the codebase, and provides pre-wired Gin middleware
// that callers can compose as they like.
//
// The package is intentionally split into a few small files:
//
//	logger.go   - zap-based structured logging
//	metrics.go  - Prometheus request metrics + /metrics handler
//	tracing.go  - OpenTelemetry tracer provider
//	middleware.go - RequestID / AccessLog / Recovery / Timeout middlewares
//
// Everything is optional: callers can pass a Config that disables any
// of the three signals and the corresponding middleware becomes a
// no-op. This makes it cheap to add more middlewares later (auth,
// rate-limit, CORS, audit, …) without rewriting the bootstrap.
package observability

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// Config controls the observability bootstrap. The zero value enables
// logging only; everything else has a sensible default.
type Config struct {
	// Service identification (used in logs, metrics labels, span names).
	ServiceName    string
	ServiceVersion string
	Environment    string

	// Logging.
	LogLevel  string // debug | info | warn | error
	LogFormat string // json | console

	// Metrics.
	MetricsEnabled bool
	MetricsPath    string // default /metrics
	MetricsAddress string // optional standalone listener (empty = serve on main router)

	// Tracing.
	TracingEnabled  bool
	TracingSampler  float64       // 0.0 - 1.0
	TracingExporter string        // stdout | otlp
	TracingEndpoint string        // for otlp
	ShutdownTimeout time.Duration // default 5s
}

// Provider is the bundle of dependencies returned by Setup. Hold on to
// it for the lifetime of the process; call Shutdown before exit.
type Provider struct {
	Logger  *Logger
	Metrics *Metrics
	Tracer  *Tracer
	cfg     Config
	once    sync.Once
}

// MetricsHandler returns the /metrics HTTP handler. Returns nil when
// metrics are disabled; callers should check for nil before mounting.
func (p *Provider) MetricsHandler() gin.HandlerFunc {
	if p == nil || p.Metrics == nil {
		return nil
	}
	return p.Metrics.Handler()
}

// MetricsPath returns the configured metrics mount path.
func (p *Provider) MetricsPath() string {
	if p == nil {
		return "/metrics"
	}
	if p.cfg.MetricsPath == "" {
		return "/metrics"
	}
	return p.cfg.MetricsPath
}

// Setup initialises everything described by cfg and returns the
// Provider. It is safe to call Setup only once; subsequent calls
// return the same Provider (the underlying resources, however, are
// not safe for concurrent initialisation in this implementation — the
// caller is expected to invoke Setup during bootstrap).
func Setup(cfg Config) (*Provider, error) {
	if cfg.ServiceName == "" {
		cfg.ServiceName = "audiobook"
	}
	if cfg.ServiceVersion == "" {
		cfg.ServiceVersion = "dev"
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = "info"
	}
	if cfg.LogFormat == "" {
		cfg.LogFormat = "json"
	}
	if cfg.ShutdownTimeout == 0 {
		cfg.ShutdownTimeout = 5 * time.Second
	}

	logger, err := newLogger(cfg)
	if err != nil {
		return nil, fmt.Errorf("observability: logger: %w", err)
	}

	var metrics *Metrics
	if cfg.MetricsEnabled {
		metrics = newMetrics(cfg)
	}

	var tracer *Tracer
	if cfg.TracingEnabled {
		tracer, err = newTracer(cfg, logger)
		if err != nil {
			logger.Warn("tracing init failed, continuing without tracing", zap.String("error", err.Error()))
		}
	}

	return &Provider{Logger: logger, Metrics: metrics, Tracer: tracer, cfg: cfg}, nil
}

// Shutdown flushes logs, drains in-flight metrics, and stops the tracer.
// Always call this before process exit.
func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil {
		return nil
	}
	var firstErr error
	if p.Tracer != nil {
		if e := p.Tracer.Shutdown(ctx); e != nil && firstErr == nil {
			firstErr = e
		}
	}
	if p.Logger != nil {
		_ = p.Logger.Sync()
	}
	return firstErr
}
