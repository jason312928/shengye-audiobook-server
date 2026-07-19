package observability

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics is the registry + the set of HTTP-side metrics we publish.
// Wrapping them in a struct keeps the surface area stable and lets us
// add new metric families without touching callers.
type Metrics struct {
	Registry *prometheus.Registry

	// HTTP-side metrics.
	HTTPRequestsTotal   *prometheus.CounterVec
	HTTPRequestDuration *prometheus.HistogramVec
	HTTPInFlight        prometheus.Gauge
	HTTPResponseSize    *prometheus.HistogramVec

	// Build/runtime info (constant once initialised).
	BuildInfo *prometheus.GaugeVec

	defaultLabels map[string]string
}

func newMetrics(cfg Config) *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	m := &Metrics{
		Registry: reg,
		HTTPRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "audiobook",
			Subsystem: "http",
			Name:      "requests_total",
			Help:      "Total number of HTTP requests processed, labelled by method, route, and status code.",
		}, []string{"method", "route", "status"}),
		HTTPRequestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "audiobook",
			Subsystem: "http",
			Name:      "request_duration_seconds",
			Help:      "Histogram of HTTP request latencies in seconds.",
			Buckets:   prometheus.DefBuckets,
		}, []string{"method", "route", "status"}),
		HTTPInFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "audiobook",
			Subsystem: "http",
			Name:      "in_flight_requests",
			Help:      "Number of HTTP requests currently being served.",
		}),
		HTTPResponseSize: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "audiobook",
			Subsystem: "http",
			Name:      "response_size_bytes",
			Help:      "Histogram of HTTP response body sizes in bytes.",
			Buckets:   prometheus.ExponentialBuckets(64, 4, 8),
		}, []string{"method", "route", "status"}),
		BuildInfo: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "audiobook",
			Name:      "build_info",
			Help:      "Static build/runtime information (value is always 1).",
		}, []string{"service", "version", "env"}),
		defaultLabels: map[string]string{
			"service": cfg.ServiceName,
			"version": cfg.ServiceVersion,
			"env":     cfg.Environment,
		},
	}

	reg.MustRegister(
		m.HTTPRequestsTotal,
		m.HTTPRequestDuration,
		m.HTTPInFlight,
		m.HTTPResponseSize,
		m.BuildInfo,
	)
	m.BuildInfo.With(m.defaultLabels).Set(1)
	return m
}

// HTTPMiddleware is the standard Gin middleware that records request
// counters, latency, in-flight gauge, and response size. It is safe to
// attach even when metrics is nil (returns a passthrough).
func (m *Metrics) HTTPMiddleware() gin.HandlerFunc {
	if m == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		start := time.Now()
		m.HTTPInFlight.Inc()
		defer m.HTTPInFlight.Dec()

		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		status := strconv.Itoa(c.Writer.Status())
		method := c.Request.Method
		m.HTTPRequestsTotal.WithLabelValues(method, route, status).Inc()
		m.HTTPRequestDuration.WithLabelValues(method, route, status).Observe(time.Since(start).Seconds())
		m.HTTPResponseSize.WithLabelValues(method, route, status).Observe(float64(c.Writer.Size()))
	}
}

// Handler returns the /metrics HTTP handler bound to this registry.
func (m *Metrics) Handler() gin.HandlerFunc {
	if m == nil {
		return func(c *gin.Context) { c.String(200, "") }
	}
	h := promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{Registry: m.Registry})
	return func(c *gin.Context) { h.ServeHTTP(c.Writer, c.Request) }
}

// Registry is exposed for tests; external callers should prefer
// Handler() instead.
func (m *Metrics) Register(c prometheus.Collector) error {
	if m == nil {
		return nil
	}
	return m.Registry.Register(c)
}
