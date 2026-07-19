package api

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"audiobook/backend/internal/queue"

	"github.com/gin-gonic/gin"
)

// health aggregates the status of every subsystem the API depends on:
// database, ffmpeg, drivers (via the new task-queue heartbeat table),
// GPU, and disk. The "worker" component now reads from
// queue.ListActiveDrivers instead of the legacy worker-heartbeat.json
// file.
func (a *API) health(c *gin.Context) {
	components := gin.H{"web": gin.H{"status": "ok", "detail": "Gin 正常"}}
	coreUnavailable := false
	if e := a.DB.SQL().Ping(); e != nil {
		components["database"] = gin.H{"status": "unavailable", "detail": e.Error()}
		coreUnavailable = true
	} else {
		components["database"] = gin.H{"status": "ok", "detail": "SQLite 正常"}
	}
	if out, e := exec.Command("ffmpeg", "-version").Output(); e != nil {
		components["ffmpeg"] = gin.H{"status": "unavailable", "detail": e.Error()}
		coreUnavailable = true
	} else {
		components["ffmpeg"] = gin.H{"status": "ok", "detail": strings.Split(string(out), "\n")[0]}
	}
	drivers, e := a.Queue.ListActiveDrivers()
	if e != nil {
		components["drivers"] = gin.H{"status": "unavailable", "detail": e.Error()}
		coreUnavailable = true
	} else {
		components["drivers"] = gin.H{
			"status":  statusForDrivers(drivers),
			"detail":  fmt.Sprintf("活跃 driver %d 个", len(drivers)),
			"entries": renderDrivers(drivers),
		}
	}
	if out, e := exec.Command("nvidia-smi", "--query-gpu=name,memory.total,memory.used,utilization.gpu", "--format=csv,noheader,nounits").Output(); e != nil {
		components["compute_device"] = gin.H{"status": "unavailable", "detail": e.Error()}
	} else {
		components["compute_device"] = gin.H{"status": "ok", "detail": strings.TrimSpace(string(out))}
	}
	if _, e := os.Stat(a.Cfg.DataDir); e != nil {
		components["disk"] = gin.H{"status": "unavailable", "detail": e.Error()}
	} else {
		components["disk"] = gin.H{"status": "ok", "detail": "数据目录可用"}
	}
	overall := "ok"
	if coreUnavailable {
		overall = "unavailable"
	} else if len(drivers) == 0 {
		overall = "degraded"
	}
	c.JSON(200, gin.H{"status": overall, "components": components})
}

func statusForDrivers(d []queue.Driver) string {
	if len(d) == 0 {
		return "unavailable"
	}
	return "ok"
}

func renderDrivers(d []queue.Driver) []gin.H {
	out := make([]gin.H, 0, len(d))
	for _, item := range d {
		var kinds []string
		if item.Kinds != "" {
			_ = json.Unmarshal([]byte(item.Kinds), &kinds)
		}
		out = append(out, gin.H{
			"id":        item.ID,
			"kinds":     kinds,
			"version":   nullableValue(item.Version),
			"device":    nullableValue(item.Device),
			"last_seen": formatAge(item.LastSeenAt),
		})
	}
	return out
}

// nullableValue is the *string -> "" helper used by every JSON
// renderer. Replaces the previous sql.NullString adapter.
func nullableValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// formatAge returns a human-readable "Xs / Xm / Xh" age from an
// RFC3339Nano timestamp. Returns "-" when the timestamp is empty or
// malformed.
func formatAge(ts string) string {
	if ts == "" {
		return "-"
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return "-"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%.0fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%.0fm", d.Minutes())
	default:
		return fmt.Sprintf("%.0fh", d.Hours())
	}
}
