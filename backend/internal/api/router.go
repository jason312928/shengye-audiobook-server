package api

import (
	"errors"
	"strconv"
	"strings"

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
// group (public/internal) operates on this same struct.
type API struct {
	Cfg   config.Config
	DB    *database.DB
	Svc   *service.Service
	Queue *queue.Manager
	Jobs  *controller.Jobs
	Obs   *observability.Provider
}

// New constructs the gin engine with public and internal route groups
// wired to the shared API struct. Public routes mirror the previous
// /api/* surface area; internal routes are the new driver-facing
// endpoints under /api/internal/*.
func New(cfg config.Config, db *database.DB, obs *observability.Provider) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(observability.DefaultMiddleware(obs, 0, nil)...)
	q := queue.New(db)
	svc := &service.Service{Config: cfg, DB: db}
	a := &API{Cfg: cfg, DB: db, Svc: svc, Queue: q, Jobs: controller.NewJobs(cfg, db, q), Obs: obs}
	a.registerPublic(r)
	a.registerInternal(r)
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
	return r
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
