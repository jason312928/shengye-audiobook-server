package api

import (
	"errors"
	"strconv"
	"strings"
	"sync"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/controller"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/observability"
	"audiobook/backend/internal/queue"
	"audiobook/backend/internal/service"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// API is the shared dependency bag for every HTTP handler. Each route
// group (public) operates on this same struct. Driver-facing routes
// are gone: the TTS / ASR / Assembler workers are now in-process
// goroutines inside the same binary, so they share memory with the
// HTTP layer instead of speaking HTTP to it.
type API struct {
	Cfg   config.Config
	DB    *database.DB
	Svc   *service.Service
	Queue *queue.Manager
	Jobs  *controller.Jobs
	Obs   *observability.Provider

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
}

// New constructs the gin engine with the public route group wired to
// the shared API struct. There is no longer a /api/internal/* surface:
// the workers run in-process and call the database directly.
//
// The API struct is also returned so the caller (main.go) can poke
// worker-readiness flags and other runtime state without going
// through the HTTP layer.
func New(cfg config.Config, db *database.DB, obs *observability.Provider) (*gin.Engine, *API) {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(observability.DefaultMiddleware(obs, 0, nil)...)
	q := queue.New(db)
	svc := &service.Service{Config: cfg, DB: db}
	a := &API{Cfg: cfg, DB: db, Svc: svc, Queue: q, Jobs: controller.NewJobs(cfg, db, q), Obs: obs}
	a.registerPublic(r)
	a.static(r)
	if h := obs.MetricsHandler(); h != nil {
		r.GET(obs.MetricsPath(), h)
	}
	if obs != nil && obs.Logger != nil {
		obs.Logger.Info("api started",
			zap.String("host", cfg.Host),
			zap.Int("port", cfg.Port),
		)
	}
	_ = db.Event(nil, "API 服务启动", "info", "application", nil)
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
