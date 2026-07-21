package api

import (
	"audiobook/backend/internal/inference"
	"fmt"
	"net/http"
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
	// Local Python inference servers (TTS / ASR). Only reported
	// when the in-process Manager is active; in production
	// deployments where an external supervisor owns them, the
	// health probes hit the configured URLs directly.
	components["inference"] = a.inferenceHealth()
	if out, e := exec.Command("nvidia-smi", "--query-gpu=name,memory.total,memory.used,utilization.gpu", "--format=csv,noheader,nounits").Output(); e != nil {
		components["compute_device"] = gin.H{"status": "unavailable", "detail": e.Error()}
	} else {
		components["compute_device"] = gin.H{"status": "ok", "detail": strings.TrimSpace(string(out))}
	}
	if _, e := os.Stat(a.App.Config.DataDir); e != nil {
		components["disk"] = gin.H{"status": "unavailable", "detail": e.Error()}
	} else {
		components["disk"] = gin.H{"status": "ok", "detail": "数据目录可用"}
	}
	overall := "ok"
	if coreUnavailable {
		overall = "unavailable"
	}
	if w, _ := components["workers"].(gin.H); overall == "ok" && w != nil && w["status"] == "unavailable" {
		overall = "degraded"
	}
	if inf, _ := components["inference"].(gin.H); overall == "ok" && inf != nil && inf["status"] == "unavailable" {
		overall = "degraded"
	}
	c.JSON(200, gin.H{"status": overall, "components": components})
}

// inferenceHealth reports the per-service state of the in-process
// inference Manager. Externally managed services are still probed: process
// ownership and service availability are separate concerns.
func (a *API) inferenceHealth() gin.H {
	if a.Inference == nil {
		return a.externalInferenceHealth()
	}
	statuses := a.Inference.Status()
	services := make([]gin.H, 0, len(statuses))
	allOK := true
	anyStarting := false
	for _, s := range statuses {
		entry := gin.H{
			"kind":     s.Kind,
			"name":     s.DisplayName,
			"url":      s.HealthURL,
			"pid":      s.PID,
			"state":    s.State,
			"restarts": s.Restarts,
		}
		if !s.StartedAt.IsZero() {
			entry["uptime_seconds"] = int64(time.Since(s.StartedAt).Seconds())
		}
		if s.LastError != "" {
			entry["last_error"] = s.LastError
		}
		services = append(services, entry)
		switch s.State {
		case inference.StateOK:
			// fine
		case inference.StateStarting:
			anyStarting = true
		default:
			allOK = false
		}
	}
	status := "ok"
	detail := "全部本地推理服务已就绪"
	if !allOK {
		status = "unavailable"
		detail = "至少一个本地推理服务异常，请检查日志"
	} else if anyStarting {
		status = "starting"
		detail = "本地推理服务正在加载模型"
	}
	return gin.H{"status": status, "detail": detail, "services": services}
}

func (a *API) externalInferenceHealth() gin.H {
	targets := []struct {
		kind, name, baseURL string
	}{}
	if (a.App.Config.TTSBackend == "local" || a.App.Config.TTSBackend == "auto") && a.App.Config.TTSLocalURL != "" {
		targets = append(targets, struct{ kind, name, baseURL string }{"tts", "TTS 模型服务", a.App.Config.TTSLocalURL})
	}
	if a.App.Config.ASREnabled && (a.App.Config.ASRBackend == "local" || a.App.Config.ASRBackend == "auto") && a.App.Config.ASRLocalURL != "" {
		targets = append(targets, struct{ kind, name, baseURL string }{"asr", "ASR 模型服务", a.App.Config.ASRLocalURL})
	}
	if len(targets) == 0 {
		return gin.H{"status": "ok", "detail": "当前后端不需要本地推理服务", "services": []gin.H{}}
	}
	client := &http.Client{Timeout: 2 * time.Second}
	services := make([]gin.H, 0, len(targets))
	allOK := true
	for _, target := range targets {
		url := strings.TrimRight(target.baseURL, "/") + "/health"
		entry := gin.H{"kind": target.kind, "name": target.name, "url": url, "state": "unavailable"}
		resp, err := client.Get(url)
		if err != nil {
			entry["last_error"] = err.Error()
			allOK = false
		} else {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				entry["state"] = "ok"
			} else {
				entry["last_error"] = fmt.Sprintf("HTTP %d", resp.StatusCode)
				allOK = false
			}
		}
		services = append(services, entry)
	}
	if !allOK {
		return gin.H{"status": "unavailable", "detail": "外部托管的本地推理服务不可用", "services": services}
	}
	return gin.H{"status": "ok", "detail": "外部托管的本地推理服务已就绪", "services": services}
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
	} else if !a.App.Config.ASREnabled {
		a.asrReady = true
		a.asrDetail = "ASR 已按配置禁用"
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
