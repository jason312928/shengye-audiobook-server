// Package assembler renders the final audio outputs (m4a, m4b) for a
// completed job. The package is pure Go: every operation is an
// ffmpeg/ffprobe subprocess invocation, so it is a drop-in
// replacement for the previous Python implementation.
package assembler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/controller"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/domain"
	"audiobook/backend/internal/media"
	"audiobook/backend/internal/queue"
	"audiobook/backend/internal/taskruntime"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Task is the subset of database.Task the worker uses.
type Task = queue.Task

// Queue is the subset of queue.Manager the worker uses.
type Queue interface {
	ClaimTask(kind, workerID string) (Task, error)
	RenewTaskLease(id, workerID string) error
	CompleteTask(id string) error
	FailTask(id, reason string, retry bool) (bool, error)
}

// JobRepository abstracts the job, segment and chapter reads the
// assembler needs.
type JobRepository interface {
	GetAssemblyJob(id string) (JobInfo, error)
	AssemblyChapters(jobID string) ([]ChapterRow, error)
	AssemblySegments(jobID string) ([]SegmentRow, error)
	AddOutput(jobID string, output map[string]any) error
	CompleteChapters(jobID string, chapters []map[string]any) error
	Event(jobID *string, message, level, category string, data any) error
}

// JobInfo is the compact projection used by the assembler.
type JobInfo = database.AssemblyJob

// ChapterRow is a single chapter's metadata.
type ChapterRow = database.AssemblyChapter

// SegmentRow is the minimal projection of a segment needed for
// assembly.
type SegmentRow = database.AssemblySegment

// ChapterOut is the per-chapter summary produced by the assembly
// pipeline. It is exported so report / metadata writers can use the
// same shape as the runtime representation.
type ChapterOut struct {
	Position        int
	Title           string
	Path            string
	DurationSeconds float64
}

// Options wires the worker up.
type Options struct {
	Cfg      config.Config
	Queue    *queue.Manager
	DB       *database.DB
	Workflow *controller.Controller
	Log      *zap.Logger
	WorkerID string
	PollMS   int
}

// Worker is the long-lived goroutine.
type Worker struct {
	opts   Options
	runner *taskruntime.Runner
}

// Start spawns the assembler goroutine.
func Start(opts Options) *Worker {
	if opts.WorkerID == "" {
		opts.WorkerID = "assembler-worker-1"
	}
	if opts.PollMS <= 0 {
		opts.PollMS = 1000
	}
	w := &Worker{opts: opts}
	w.runner = taskruntime.Start(taskruntime.Options{
		Name: "Assembler", Log: opts.Log,
		PollInterval: time.Duration(opts.PollMS) * time.Millisecond,
		Tick: func(ctx context.Context) (bool, error) {
			return w.tick(ctx, opts.Queue, opts.DB)
		},
	})
	return w
}

// Stop signals the assembler to exit.
func (w *Worker) Stop() {
	if w.runner != nil {
		w.runner.Stop()
	}
}

func (w *Worker) tick(ctx context.Context, rq Queue, rr JobRepository) (bool, error) {
	task, err := rq.ClaimTask(database.TaskKindAssemble, w.opts.WorkerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	stopLease := taskruntime.KeepAlive(ctx, time.Duration(database.TaskLeaseSeconds/3)*time.Second,
		func() error { return rq.RenewTaskLease(task.ID, w.opts.WorkerID) }, w.opts.Log)
	processErr := w.processOne(task, rq, rr)
	stopLease()
	var bookkeepingErr error
	if processErr != nil {
		w.opts.Log.Warn("Assembler task failed", zap.String("task", task.ID), zap.Error(processErr))
		retrying, err := rq.FailTask(task.ID, processErr.Error(), true)
		if err != nil {
			bookkeepingErr = fmt.Errorf("record assembler task failure: %w", err)
		} else if !retrying {
			if err := w.opts.Workflow.SetJobStatus(task.JobID, string(domain.JobFailed), strPtr(processErr.Error())); err != nil {
				bookkeepingErr = errors.Join(bookkeepingErr, fmt.Errorf("record assembler job failure: %w", err))
			}
		}
	}
	if err := w.opts.Workflow.SettleControl(task.JobID); err != nil {
		bookkeepingErr = errors.Join(bookkeepingErr, fmt.Errorf("settle job control: %w", err))
	}
	return true, bookkeepingErr
}

func (w *Worker) processOne(task Task, rq Queue, rr JobRepository) error {
	job, err := rr.GetAssemblyJob(task.JobID)
	if err != nil {
		return fmt.Errorf("读取任务失败: %w", err)
	}
	segments, err := rr.AssemblySegments(task.JobID)
	if err != nil {
		return fmt.Errorf("读取片段失败: %w", err)
	}
	if len(segments) == 0 {
		return fmt.Errorf("任务 %s 没有可合并片段", task.JobID)
	}
	for _, seg := range segments {
		if seg.Status != "completed" && seg.Status != "accepted" {
			return fmt.Errorf("仍有未完成片段（%s 状态 %s），不能合并", seg.ID, seg.Status)
		}
		if seg.AudioPath == "" {
			return fmt.Errorf("片段 %s 缺少音频路径", seg.ID)
		}
	}
	// Mark the job as assembling so the UI reflects the new state.
	if err := w.opts.Workflow.SetJobStatus(task.JobID, string(domain.JobAssembling), nil); err != nil {
		return fmt.Errorf("标记任务合并状态失败: %w", err)
	}
	_ = rr.Event(&task.JobID, "开始合并章节与编码最终输出", "info", "audio", nil)

	workDir := job.WorkDir
	preparedDir := filepath.Join(workDir, "segments", "prepared")
	chapterDir := filepath.Join(workDir, "chapters")
	outputDir := filepath.Join(workDir, "output")
	for _, d := range []string{preparedDir, chapterDir, outputDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	// Group segments by chapter position.
	grouped := map[int][]SegmentRow{}
	chapterTitles := map[int]string{}
	chapters, _ := rr.AssemblyChapters(task.JobID)
	for _, c := range chapters {
		chapterTitles[c.Position] = c.Title
	}
	for _, seg := range segments {
		grouped[seg.ChapterPosition] = append(grouped[seg.ChapterPosition], seg)
	}
	positions := make([]int, 0, len(grouped))
	for p := range grouped {
		positions = append(positions, p)
	}
	sort.Ints(positions)

	chapterList := make([]ChapterOut, 0, len(positions))
	for _, pos := range positions {
		items := grouped[pos]
		sort.Slice(items, func(i, j int) bool {
			return items[i].GlobalPosition < items[j].GlobalPosition
		})
		prepared := make([]string, 0, len(items))
		for _, it := range items {
			target := filepath.Join(preparedDir, fmt.Sprintf("%08d.flac", it.GlobalPosition))
			if err := w.addTailSilence(it.AudioPath, target, it.PauseAfterMS); err != nil {
				return fmt.Errorf("片段 %d 末尾静音失败: %w", it.GlobalPosition, err)
			}
			prepared = append(prepared, target)
		}
		chapterPath := filepath.Join(chapterDir, fmt.Sprintf("%04d.flac", pos))
		if err := w.concatFiles(prepared, chapterPath); err != nil {
			return fmt.Errorf("章节 %d 拼接失败: %w", pos, err)
		}
		dur, err := media.Duration(chapterPath)
		if err != nil {
			return fmt.Errorf("探测章节时长失败: %w", err)
		}
		chapterList = append(chapterList, ChapterOut{
			Position:        pos,
			Title:           chapterTitles[pos],
			Path:            chapterPath,
			DurationSeconds: dur,
		})
	}
	chapterPaths := make([]string, 0, len(chapterList))
	for _, c := range chapterList {
		chapterPaths = append(chapterPaths, c.Path)
	}
	fullLossless := filepath.Join(outputDir, "book-lossless.flac")
	if err := w.concatFiles(chapterPaths, fullLossless); err != nil {
		return fmt.Errorf("总拼接失败: %w", err)
	}
	normalized := filepath.Join(outputDir, "book-normalized.flac")
	measured, err := w.loudnorm(fullLossless, normalized, w.opts.Cfg.LoudnessLUFS, w.opts.Cfg.TruePeakDB)
	if err != nil {
		return fmt.Errorf("响度归一化失败: %w", err)
	}
	metadataPath := filepath.Join(outputDir, "chapters.ffmeta")
	if err := writeFFMeta(job, chapterList, metadataPath); err != nil {
		return fmt.Errorf("写章节元数据失败: %w", err)
	}

	formats := []string{"m4a", "m4b"}
	var optsMap map[string]any
	_ = json.Unmarshal([]byte(job.OptionsJSON), &optsMap)
	if v, ok := optsMap["output_formats"].([]any); ok {
		formats = formats[:0]
		for _, f := range v {
			if s, ok := f.(string); ok {
				formats = append(formats, s)
			}
		}
	}
	bitrate := w.opts.Cfg.AACBitrate
	if b, ok := optsMap["bitrate"].(string); ok && b != "" {
		bitrate = b
	}
	stem := strings.TrimSuffix(job.SourceFilename, filepath.Ext(job.SourceFilename))
	outputs := make([]map[string]any, 0, len(formats))
	for _, format := range formats {
		target := filepath.Join(outputDir, fmt.Sprintf("%s.%s", stem, format))
		if err := w.encodeFinal(normalized, metadataPath, job, target, bitrate); err != nil {
			return fmt.Errorf("编码 %s 失败: %w", format, err)
		}
		probe, err := ffprobe(target)
		if err != nil {
			return fmt.Errorf("探测输出 %s 失败: %w", format, err)
		}
		audio := pickAudioStream(probe)
		chapters, _ := probe["chapters"].([]any)
		formatInfo, _ := probe["format"].(map[string]any)
		dur, _ := strconv.ParseFloat(fmt.Sprint(formatInfo["duration"]), 64)
		bitrateVal, _ := strconv.Atoi(fmt.Sprint(audio["bit_rate"]))
		outputs = append(outputs, map[string]any{
			"format":           format,
			"path":             target,
			"size_bytes":       fileSize(target),
			"duration_seconds": dur,
			"codec":            fmt.Sprint(audio["codec_name"]),
			"bitrate":          bitrateVal,
			"sample_rate":      intFromAny(audio["sample_rate"]),
			"channels":         intFromAny(audio["channels"]),
			"chapter_count":    len(chapters),
		})
	}
	report := map[string]any{
		"source_lossless":     fullLossless,
		"normalized_lossless": normalized,
		"loudnorm_first_pass": measured,
		"chapters":            chapterListForReport(chapterList),
		"outputs":             outputs,
	}
	reportPath := filepath.Join(outputDir, "generation-report.json")
	if err := writeJSON(reportPath, report); err != nil {
		return fmt.Errorf("写报告失败: %w", err)
	}
	for _, out := range outputs {
		out["report_path"] = reportPath
		if err := rr.AddOutput(task.JobID, out); err != nil {
			return err
		}
	}
	chapReports := make([]map[string]any, 0, len(chapterList))
	for _, c := range chapterList {
		chapReports = append(chapReports, map[string]any{
			"position":         c.Position,
			"path":             c.Path,
			"duration_seconds": c.DurationSeconds,
		})
	}
	if err := rr.CompleteChapters(task.JobID, chapReports); err != nil {
		return err
	}
	if err := w.opts.Workflow.SetJobStatus(task.JobID, string(domain.JobCompleted), nil); err != nil {
		return err
	}
	_ = rr.Event(&task.JobID, "任务完成", "info", "job", nil)
	return rq.CompleteTask(task.ID)
}

func chapterListForReport(list []ChapterOut) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		out = append(out, map[string]any{
			"position":         c.Position,
			"title":            c.Title,
			"path":             c.Path,
			"duration_seconds": c.DurationSeconds,
		})
	}
	return out
}

// ── ffmpeg helpers ────────────────────────────────────────────────────

func (w *Worker) runFFmpeg(args ...string) error {
	return w.runFFmpegRetry(false, 0, args...)
}

func (w *Worker) runFFmpegTimeout(timeout time.Duration, args ...string) error {
	return w.runFFmpegRetry(true, timeout, args...)
}

func (w *Worker) runFFmpegRetry(withTimeout bool, timeout time.Duration, args ...string) error {
	maxRetries := w.opts.Cfg.FFmpegMaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	retryBase := time.Duration(w.opts.Cfg.FFmpegRetryBaseMs) * time.Millisecond
	if retryBase <= 0 {
		retryBase = time.Second
	}
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			delay := retryBase * time.Duration(1<<(attempt-1))
			w.opts.Log.Warn("ffmpeg 失败，重试中",
				zap.Int("attempt", attempt),
				zap.Int("maxRetries", maxRetries),
				zap.Duration("delay", delay),
				zap.Error(lastErr))
			time.Sleep(delay)
		}
		cmd := exec.Command("ffmpeg", args...)
		var timer *time.Timer
		if withTimeout && timeout > 0 {
			timer = time.AfterFunc(timeout, func() {
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			})
		}
		out, err := cmd.CombinedOutput()
		if timer != nil {
			timer.Stop()
		}
		if err == nil {
			return nil
		}
		lastErr = fmt.Errorf("ffmpeg %s: %s: %w", headArgs(args), string(out), err)
	}
	return fmt.Errorf("ffmpeg 重试 %d 次后仍失败: %w", maxRetries, lastErr)
}

func headArgs(args []string) string {
	n := len(args)
	if n > 3 {
		n = 3
	}
	return strings.Join(args[:n], " ")
}

func (w *Worker) concatFiles(paths []string, dest string) error {
	manifest := dest + ".concat.txt"
	lines := make([]string, 0, len(paths))
	for _, p := range paths {
		abs, _ := filepath.Abs(p)
		lines = append(lines, "file '"+strings.ReplaceAll(abs, "'", "'\\''")+"'")
	}
	if err := os.WriteFile(manifest, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	defer os.Remove(manifest)
	return w.runFFmpeg("-hide_banner", "-loglevel", "error", "-y",
		"-f", "concat", "-safe", "0", "-i", manifest,
		"-c:a", "flac", dest)
}

func (w *Worker) addTailSilence(src, dest string, milliseconds int) error {
	dur := fmt.Sprintf("%.3f", float64(maxInt(milliseconds, 0))/1000.0)
	return w.runFFmpeg("-hide_banner", "-loglevel", "error", "-y",
		"-i", src,
		"-af", "aresample=24000,aformat=sample_fmts=s16:channel_layouts=mono,apad=pad_dur="+dur,
		"-c:a", "flac", dest)
}

func ffprobe(path string) (map[string]any, error) {
	out, err := exec.Command("ffprobe", "-v", "error", "-show_streams", "-show_format", "-show_chapters", "-of", "json", path).Output()
	if err != nil {
		return nil, err
	}
	var r map[string]any
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, err
	}
	return r, nil
}

func pickAudioStream(probe map[string]any) map[string]any {
	streams, _ := probe["streams"].([]any)
	for _, s := range streams {
		sm, _ := s.(map[string]any)
		if sm["codec_type"] == "audio" {
			return sm
		}
	}
	return map[string]any{}
}

var loudnormJSON = regexp.MustCompile(`(?s)\{\s*"input_i".*?\}`)

func (w *Worker) loudnorm(src, dest string, lufs, truePeak float64) (map[string]any, error) {
	common := fmt.Sprintf("I=%.1f:TP=%.1f:LRA=7", lufs, truePeak)
	// 第一遍仅测响度，也用重试包装（速度快，重试成本低）
	var out []byte
	var firstErr error
	maxRetries := w.opts.Cfg.FFmpegMaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	retryBase := time.Duration(w.opts.Cfg.FFmpegRetryBaseMs) * time.Millisecond
	if retryBase <= 0 {
		retryBase = time.Second
	}
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(retryBase * time.Duration(1<<(attempt-1)))
		}
		first := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", src,
			"-af", "loudnorm="+common+":print_format=json", "-f", "null", "-")
		out, firstErr = first.CombinedOutput()
		if firstErr == nil {
			break
		}
	}
	matches := loudnormJSON.FindAll(out, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("loudnorm first pass failed: %s", string(out))
	}
	measured := map[string]any{}
	if err := json.Unmarshal(matches[len(matches)-1], &measured); err != nil {
		return nil, fmt.Errorf("parse loudnorm output: %w", err)
	}
	filter := fmt.Sprintf("loudnorm=%s:measured_I=%v:measured_TP=%v:measured_LRA=%v:measured_thresh=%v:offset=%v:linear=true:print_format=summary",
		common,
		measured["input_i"], measured["input_tp"], measured["input_lra"], measured["input_thresh"], measured["target_offset"],
	)
	if err := w.runFFmpegTimeout(2*time.Hour, "-hide_banner", "-loglevel", "error", "-y",
		"-i", src, "-af", filter, "-ar", "24000", "-ac", "1", "-c:a", "flac", dest); err != nil {
		return nil, err
	}
	return measured, nil
}

func writeFFMeta(job JobInfo, chapters []ChapterOut, path string) error {
	lines := []string{
		";FFMETADATA1",
		"title=" + escMeta(job.Title),
		"artist=" + escMeta(job.Author),
		"language=" + escMeta(job.Language),
	}
	cursor := 0
	for _, c := range chapters {
		dur := int(c.DurationSeconds * 1000)
		lines = append(lines, "[CHAPTER]", "TIMEBASE=1/1000",
			fmt.Sprintf("START=%d", cursor),
			fmt.Sprintf("END=%d", cursor+dur),
			"title="+escMeta(c.Title))
		cursor += dur
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func escMeta(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `=`, `\=`, `;`, `\;`, `#`, `\#`, "\n", " ")
	return r.Replace(s)
}

func (w *Worker) encodeFinal(normalized, metadata string, job JobInfo, target, bitrate string) error {
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", normalized,
		"-i", metadata,
	}
	if job.CoverPath != "" && fileExists(job.CoverPath) {
		args = append(args, "-i", job.CoverPath)
		args = append(args, "-map", "0:a", "-map", "2:v", "-c:v", "copy", "-disposition:v", "attached_pic")
	} else {
		args = append(args, "-map", "0:a")
	}
	args = append(args,
		"-map_metadata", "1", "-map_chapters", "1",
		"-c:a", "aac", "-b:a", bitrate,
		"-movflags", "+faststart",
		"-metadata", "title="+job.Title,
		"-metadata", "artist="+job.Author,
		"-metadata", "language="+job.Language,
		target,
	)
	return w.runFFmpegTimeout(2*time.Hour, args...)
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func writeJSON(path string, data any) error {
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func intFromAny(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		i, _ := strconv.Atoi(x)
		return i
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func strPtr(value string) *string { return &value }
