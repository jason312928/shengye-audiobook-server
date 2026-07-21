package observability

import (
	"context"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

const (
	// HeaderRequestID is the request-id header used by RequestID().
	HeaderRequestID = "X-Request-ID"

	// ContextKeyRequestID is the gin.Context key under which the
	// generated request id is stored.
	ContextKeyRequestID = "observability.request_id"
)

// RequestID reads the inbound X-Request-ID header (if any) or mints a
// new UUIDv4. The id is echoed in the response header and pushed into
// the gin context so downstream handlers can use it.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(HeaderRequestID)
		if id == "" {
			id = uuid.NewString()
		}
		c.Set(ContextKeyRequestID, id)
		c.Writer.Header().Set(HeaderRequestID, id)
		c.Next()
	}
}

// AccessLog returns a middleware that emits one structured log line
// per request. It honours the request id set by RequestID() and pulls
// any error attached via c.Error() into the log.
func AccessLog(logger *Logger) gin.HandlerFunc {
	if logger == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		raw := c.Request.URL.RawQuery
		c.Next()
		latency := time.Since(start)

		rid, _ := c.Get(ContextKeyRequestID)
		status := c.Writer.Status()
		// Health checks and metrics are machine traffic. Logging every successful
		// poll overwhelms the useful lifecycle and task messages.
		if status < http.StatusBadRequest && (path == "/api/health" || path == "/metrics") {
			return
		}
		errs := c.Errors.ByType(gin.ErrorTypePrivate | gin.ErrorTypePublic)
		fields := []zap.Field{
			zap.String("request_id", asString(rid)),
			zap.String("method", c.Request.Method),
			zap.String("path", path),
			zap.String("query", raw),
			zap.Int("status", status),
			zap.String("ip", c.ClientIP()),
			zap.String("ua", c.Request.UserAgent()),
			zap.Int("bytes", c.Writer.Size()),
			zap.Duration("latency", latency),
		}
		if len(errs) > 0 {
			msgs := make([]string, 0, len(errs))
			for _, e := range errs {
				msgs = append(msgs, e.Error())
			}
			fields = append(fields, zap.String("errors", strings.Join(msgs, "; ")))
		}
		switch {
		case status >= 500:
			logger.Error("http", fields...)
		case status >= 400:
			logger.Warn("http", fields...)
		case c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead:
			logger.Debug("http", fields...)
		default:
			logger.Info("http", fields...)
		}
	}
}

// Recovery converts panics into 500 responses and logs the stacktrace.
// Use this in place of gin.Recovery() to keep the response shape and
// log format consistent with the rest of the app.
func Recovery(logger *Logger) gin.HandlerFunc {
	if logger == nil {
		return gin.CustomRecovery(func(c *gin.Context, _ any) {
			c.AbortWithStatus(http.StatusInternalServerError)
		})
	}
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				rid, _ := c.Get(ContextKeyRequestID)
				logger.Error("panic recovered",
					zap.String("request_id", asString(rid)),
					zap.String("path", c.Request.URL.Path),
					zap.String("method", c.Request.Method),
					zap.Error(fmt.Errorf("%v", r)),
					zap.String("stack", string(debug.Stack())),
				)
				c.AbortWithStatus(http.StatusInternalServerError)
			}
		}()
		c.Next()
	}
}

// Timeout aborts requests that take longer than the given budget. It
// only affects handlers that explicitly observe the request context
// (c.Request.Context()).
func Timeout(d time.Duration) gin.HandlerFunc {
	if d <= 0 {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), d)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		if ctx.Err() == context.DeadlineExceeded && !c.Writer.Written() {
			c.AbortWithStatus(http.StatusGatewayTimeout)
		}
	}
}

// CORS is a deliberately small CORS handler. It is enabled only when
// allowOrigins is non-empty; otherwise it is a no-op.
func CORS(allowOrigins []string) gin.HandlerFunc {
	if len(allowOrigins) == 0 {
		return func(c *gin.Context) { c.Next() }
	}
	allowAll := false
	for _, o := range allowOrigins {
		if o == "*" {
			allowAll = true
		}
	}
	allowed := make(map[string]struct{}, len(allowOrigins))
	for _, o := range allowOrigins {
		if o != "*" {
			allowed[o] = struct{}{}
		}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			c.Next()
			return
		}
		if allowAll {
			c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		} else if _, ok := allowed[origin]; ok {
			c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
			c.Writer.Header().Set("Vary", "Origin")
		}
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID")
		c.Writer.Header().Set("Access-Control-Expose-Headers", "X-Request-ID")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// Tracing returns a middleware that starts a span per request. The
// span name is "<method> <route>" (e.g., "GET /api/jobs/:id"). When
// no tracer is configured it falls back to the global otel tracer.
func Tracing() gin.HandlerFunc {
	tracer := otel.Tracer("audiobook/http")
	return func(c *gin.Context) {
		route := c.FullPath()
		if route == "" {
			route = c.Request.URL.Path
		}
		spanName := c.Request.Method + " " + route
		ctx, span := tracer.Start(c.Request.Context(), spanName, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		c.Request = c.Request.WithContext(ctx)

		c.Next()

		status := c.Writer.Status()
		span.SetAttributes(
			attribute.String("http.method", c.Request.Method),
			attribute.String("http.route", route),
			attribute.String("http.target", c.Request.URL.RequestURI()),
			attribute.Int("http.status_code", status),
			attribute.Int("http.response_content_length", c.Writer.Size()),
		)
		if rid, ok := c.Get(ContextKeyRequestID); ok {
			span.SetAttributes(attribute.String("request.id", asString(rid)))
		}
		if status >= 500 {
			span.SetStatus(codes.Error, http.StatusText(status))
		} else {
			span.SetStatus(codes.Ok, "")
		}
		if len(c.Errors) > 0 {
			span.SetAttributes(attribute.String("error.summary", c.Errors.String()))
		}
	}
}

// Middleware is the ordered bundle the framework applies by default.
// Callers can replace individual items by composing their own slice
// (this is the "many middlewares" surface).
type Middleware struct {
	RequestID gin.HandlerFunc
	AccessLog gin.HandlerFunc
	Recovery  gin.HandlerFunc
	Timeout   gin.HandlerFunc
	CORS      gin.HandlerFunc
	Tracing   gin.HandlerFunc
	Metrics   gin.HandlerFunc
}

// DefaultMiddleware assembles the standard chain from a Provider.
// The returned slice can be passed straight to r.Use(...).
func DefaultMiddleware(p *Provider, timeout time.Duration, corsOrigins []string) []gin.HandlerFunc {
	if p == nil {
		return []gin.HandlerFunc{gin.Recovery()}
	}
	chain := make([]gin.HandlerFunc, 0, 8)
	chain = append(chain,
		RequestID(),
		Recovery(p.Logger),
		Tracing(),
		p.Metrics.HTTPMiddleware(),
		AccessLog(p.Logger),
		CORS(corsOrigins),
		Timeout(timeout),
	)
	return chain
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
