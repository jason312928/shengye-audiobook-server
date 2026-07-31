package api

import (
	"errors"
	"strconv"
	"strings"
	"sync"

	"audiobook/backend/internal/controller"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/inference"
	"audiobook/backend/internal/observability"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// API is the shared dependency bag for every HTTP handler. Each route
// group (public) operates on this same struct. Driver-facing routes
// are gone: the TTS / ASR / Assembler workers are now in-process
// goroutines inside the same binary, so they share memory with the
// HTTP layer instead of speaking HTTP to it.
type API struct {
	DB             *database.DB
	App            *controller.Controller
	Queue          *database.Queue
	Obs            *observability.Provider
	ServiceVersion string

	// workersMu guards the in-process worker readiness bits the
	// /api/health endpoint reports. It is written exactly once at
	// boot (when main.go calls SetWorkersReady) and read on every
	// health probe, so contention is irrelevant; the mutex just
	// makes the field accesses race-free.
	workersMu       sync.Mutex
	ttsReady        bool
	asrReady        bool
	assemblerReady  bool
	ttsCount        int
	asrCount        int
	assemblerCount  int
	ttsDetail       string
	asrDetail       string
	assemblerDetail string
	settingsMu      sync.Mutex

	// Inference is the optional Manager that owns the local
	// Python inference servers. nil when the user opted out of
	// in-process lifecycle management.
	Inference *inference.Manager
}

// Dependencies is the process-wide runtime graph assembled in main. API does
// does not construct queue/controller instances of its own, so HTTP and
// background workers always operate through the same application objects.
type Dependencies struct {
	DB             *database.DB
	Controller     *controller.Controller
	Queue          *database.Queue
	Observe        *observability.Provider
	Inference      *inference.Manager
	ServiceVersion string
}

// New constructs the gin engine with the public route group wired to
// the shared API struct. There is no longer a /api/internal/* surface:
// the workers run in-process and call the database directly.
//
// The API struct is also returned so the caller (main.go) can poke
// worker-readiness flags and other runtime state without going
// through the HTTP layer.
func New(deps Dependencies) (*gin.Engine, *API) {
	cfg := deps.Controller.Config
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(observability.DefaultMiddleware(deps.Observe, 0, nil)...)
	a := &API{
		DB: deps.DB, App: deps.Controller, Queue: deps.Queue,
		Obs: deps.Observe, Inference: deps.Inference,
		ServiceVersion: deps.ServiceVersion,
	}
	a.registerPublic(r)
	a.static(r)
	if h := deps.Observe.MetricsHandler(); h != nil {
		r.GET(deps.Observe.MetricsPath(), h)
	}
	if deps.Observe != nil && deps.Observe.Logger != nil {
		deps.Observe.Logger.Info("api started",
			zap.String("host", cfg.Host),
			zap.Int("port", cfg.Port),
		)
	}
	_ = deps.DB.Event(nil, "API 服务启动", "info", "application", nil)
	return r, a
}

// detail writes a simple error payload to the response. Kept as a
// package-level helper so every handler uses the same shape.
func detail(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"detail": message})
}

// handleErr maps database sentinel errors to HTTP status codes.
func handleErr(c *gin.Context, e error) {
	if errors.Is(e, database.ErrNotFound) {
		detail(c, 404, "任务不存在")
		return
	}
	if errors.Is(e, database.ErrConflict) {
		message := e.Error()
		if i := strings.Index(message, ": "); i >= 0 {
			message = message[i+2:]
		}
		detail(c, 409, message)
		return
	}
	detail(c, 500, e.Error())
}

// queryInt parses a positive integer query parameter with a fallback.
func queryInt(c *gin.Context, key string, fallback int) int {
	v, e := strconv.Atoi(c.DefaultQuery(key, strconv.Itoa(fallback)))
	if e != nil {
		return -1
	}
	return v
}

// defaultString returns the fallback when the input is empty.
func defaultString(v, f string) string {
	if v == "" {
		return f
	}
	return v
}
