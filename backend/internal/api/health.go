package api

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// health aggregates the status of every subsystem the API depends on:
// database, ffmpeg, the in-process workers, GPU, and disk. The
// "worker" component used to query the drivers table for heartbeats;
// now the workers are goroutines inside the same binary, so health
// just confirms they were started.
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
	// Workers are in-process. The boot probe stored a "ready" event
	// when each worker started; if any is missing we mark the
	// component as unavailable so the UI can warn before a job is
	// submitted.
	components["workers"] = a.workerHealth()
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
	}
	if w, _ := components["workers"].(gin.H); w != nil && w["status"] == "unavailable" {
		overall = "degraded"
	}
	c.JSON(200, gin.H{"status": overall, "components": components})
}

// workerHealth reports the in-process worker status. The function is
// called from health; the actual readiness state is set by main.go via
// SetWorkersReady.
func (a *API) workerHealth() gin.H {
	a.workersMu.Lock()
	defer a.workersMu.Unlock()
	ready := a.ttsReady && a.asrReady && a.assemblerReady
	stages := gin.H{
		"tts":       workerStageStatus(a.ttsReady, a.ttsDetail),
		"asr":       workerStageStatus(a.asrReady, a.asrDetail),
		"assembler": workerStageStatus(a.assemblerReady, a.assemblerDetail),
	}
	out := gin.H{
		"stages": stages,
		"detail": fmt.Sprintf("tts=%d asr=%d assembler=%d", a.ttsCount, a.asrCount, a.assemblerCount),
	}
	if ready {
		out["status"] = "ok"
	} else {
		out["status"] = "unavailable"
	}
	return out
}

// workerHealth is wrapped by the previous function so it can be
// called with `a` as receiver. Extracted for testability.
func workerStageStatus(ready bool, detail string) gin.H {
	if ready {
		return gin.H{"status": "ok", "detail": detail}
	}
	return gin.H{"status": "starting", "detail": detail}
}

// SetWorkersReady records which worker stages have been started and
// how many goroutines each one spawned. Called from main.go right
// after Start() returns for every stage.
func (a *API) SetWorkersReady(tts, asr, assembler int) {
	a.workersMu.Lock()
	defer a.workersMu.Unlock()
	if tts > 0 {
		a.ttsReady = true
		a.ttsCount = tts
		a.ttsDetail = fmt.Sprintf("已启动 %d 个 TTS worker", tts)
	}
	if asr > 0 {
		a.asrReady = true
		a.asrCount = asr
		a.asrDetail = fmt.Sprintf("已启动 %d 个 ASR worker", asr)
	}
	if assembler > 0 {
		a.assemblerReady = true
		a.assemblerCount = assembler
		a.assemblerDetail = fmt.Sprintf("已启动 %d 个 Assembler worker", assembler)
	}
}

// SetWorkerDetail overrides a stage's detail message. Used by
// integration code that wants to surface the dispatch mode (e.g.
// "online / dashscope" vs "local / qwen3-tts") without exposing the
// field-count API to main.go.
func (a *API) SetWorkerDetail(stage, detail string) {
	a.workersMu.Lock()
	defer a.workersMu.Unlock()
	switch stage {
	case "tts":
		a.ttsDetail = detail
	case "asr":
		a.asrDetail = detail
	case "assembler":
		a.assemblerDetail = detail
	}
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
