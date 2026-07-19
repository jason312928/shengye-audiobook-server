package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func newTestProvider(t *testing.T) *Provider {
	t.Helper()
	p, err := Setup(Config{
		ServiceName:    "audiobook-test",
		ServiceVersion: "0.0.0-test",
		Environment:    "test",
		LogLevel:       "debug",
		LogFormat:      "json",
		MetricsEnabled: true,
		TracingEnabled: false,
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	return p
}

func newBufferLogger(buf *bytes.Buffer) *Logger {
	enc := zapcore.NewJSONEncoder(zapcore.EncoderConfig{
		TimeKey:        "ts",
		LevelKey:       "level",
		MessageKey:     "msg",
		CallerKey:      "caller",
		StacktraceKey:  "stacktrace",
		EncodeTime:     zapcore.RFC3339NanoTimeEncoder,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeDuration: zapcore.SecondsDurationEncoder,
	})
	core := zapcore.NewCore(enc, zapcore.AddSync(buf), zapcore.DebugLevel)
	return &Logger{Logger: zap.New(core)}
}

func readCounter(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	if err := c.Write(&m); err != nil {
		t.Fatalf("counter write: %v", err)
	}
	return m.Counter.GetValue()
}

func TestSetupDefaults(t *testing.T) {
	p := newTestProvider(t)
	if p == nil || p.Logger == nil {
		t.Fatal("logger should be initialised by default")
	}
	if p.Metrics == nil || p.Metrics.Registry == nil {
		t.Fatal("metrics should be initialised when MetricsEnabled")
	}
	if p.Tracer != nil {
		t.Fatal("tracer should be nil when TracingEnabled=false")
	}
}

func TestSetupTracing(t *testing.T) {
	p, err := Setup(Config{
		ServiceName:    "audiobook-test",
		ServiceVersion: "0.0.0-test",
		Environment:    "test",
		LogLevel:       "info",
		LogFormat:      "json",
		TracingEnabled: true,
		TracingSampler: 1.0,
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if p.Tracer == nil {
		t.Fatal("tracer should be initialised when TracingEnabled")
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestParseLevel(t *testing.T) {
	for _, s := range []string{"debug", "info", "warn", "warning", "error", "err", "fatal", "", "unknown"} {
		_ = parseLevel(s)
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID())
	r.GET("/x", func(c *gin.Context) {
		rid, _ := c.Get(ContextKeyRequestID)
		c.String(200, asString(rid))
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if rec.Header().Get(HeaderRequestID) == "" {
		t.Fatal("response missing request id")
	}
	if rec.Body.String() != rec.Header().Get(HeaderRequestID) {
		t.Fatal("context and header request id mismatch")
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(HeaderRequestID, "my-id-123")
	r.ServeHTTP(rec, req)
	if rec.Body.String() != "my-id-123" {
		t.Fatalf("expected id to pass through, got %q", rec.Body.String())
	}
}

func TestAccessLogEmitsJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	l := newBufferLogger(&buf)
	r := gin.New()
	r.Use(RequestID(), AccessLog(l))
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x?a=1", nil)
	req.Header.Set("User-Agent", "test-agent")
	r.ServeHTTP(rec, req)

	line := strings.TrimSpace(buf.String())
	if line == "" {
		t.Fatal("expected log output")
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		t.Fatalf("log is not JSON: %q (%v)", line, err)
	}
	if record["path"] != "/x" {
		t.Fatalf("unexpected path: %v", record["path"])
	}
	if record["query"] != "a=1" {
		t.Fatalf("unexpected query: %v", record["query"])
	}
	if record["method"] != "GET" {
		t.Fatalf("unexpected method: %v", record["method"])
	}
}

func TestMetricsMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	p := newTestProvider(t)
	r := gin.New()
	r.Use(p.Metrics.HTTPMiddleware())
	r.GET("/ok", func(c *gin.Context) { c.Status(200) })
	r.GET("/bad", func(c *gin.Context) { c.Status(500) })

	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ok", nil))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/bad", nil))

	got, err := p.Metrics.HTTPRequestsTotal.GetMetricWithLabelValues("GET", "/ok", "200")
	if err != nil {
		t.Fatalf("counter: %v", err)
	}
	if v := readCounter(t, got); v != 3 {
		t.Fatalf("expected 3 hits, got %v", v)
	}
	got, err = p.Metrics.HTTPRequestsTotal.GetMetricWithLabelValues("GET", "/bad", "500")
	if err != nil {
		t.Fatalf("counter: %v", err)
	}
	if v := readCounter(t, got); v != 1 {
		t.Fatalf("expected 1 hit, got %v", v)
	}
}

func TestDefaultMiddlewareOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	p := newTestProvider(t)
	chain := DefaultMiddleware(p, 5*time.Second, []string{"https://app.example.com"})
	if len(chain) == 0 {
		t.Fatal("chain should not be empty")
	}
	for _, m := range chain {
		if m == nil {
			t.Fatal("nil middleware in chain")
		}
	}
}

func TestCORSMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS([]string{"https://allowed.example.com"}))
	r.GET("/x", func(c *gin.Context) { c.Status(200) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Origin", "https://allowed.example.com")
	r.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://allowed.example.com" {
		t.Fatalf("expected origin to be set, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	r.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("expected no CORS header for unknown origin")
	}

	r2 := gin.New()
	r2.Use(CORS([]string{"*"}))
	r2.GET("/x", func(c *gin.Context) { c.Status(200) })
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Origin", "https://anywhere.example.com")
	r2.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("expected wildcard CORS")
	}
}

func TestTimeoutMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Timeout(50 * time.Millisecond))
	r.GET("/slow", func(c *gin.Context) {
		select {
		case <-c.Request.Context().Done():
			return
		case <-time.After(200 * time.Millisecond):
			c.Status(200)
		}
	})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/slow", nil))
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504, got %d", rec.Code)
	}
}

func TestRecoveryMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	l := newBufferLogger(&buf)
	r := gin.New()
	r.Use(Recovery(l))
	r.GET("/boom", func(c *gin.Context) { panic("kaboom") })
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "panic recovered") {
		t.Fatalf("expected panic log, got %q", buf.String())
	}
}
