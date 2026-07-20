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
	"sync"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/controller"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/lifecycle"
	"audiobook/backend/internal/queue"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Task is the subset of database.Task the worker uses.
type Task = struct {
	ID        string
	JobID     string
	Kind      string
	SubjectID string
	Payload   map[string]any
}

// Queue is the subset of queue.Manager the worker uses.
type Queue interface {
	ClaimTask(kind, driverID string) (Task, error)
	CompleteTask(id string) error
	FailTask(id, reason string, retry bool) error
}

// JobRepository abstracts the job, segment and chapter reads the
// assembler needs.
type JobRepository interface {
	GetJob(id string) (JobInfo, error)
	ChapterRows(jobID string) ([]ChapterRow, error)
	SegmentRows(jobID string) ([]SegmentRow, error)
	AddOutput(jobID string, output map[string]any) error
	CompleteChapters(jobID string, chapters []map[string]any) error
	Event(jobID *string, message, level, category string, data any) error
}

// JobInfo is the compact projection used by the assembler.
type JobInfo struct {
	ID             string
	WorkDir        string
	OptionsJSON    string
	SourceFilename string
	Title          string
	Author         string
	Language       string
	CoverPath      string
}

// ChapterRow is a single chapter's metadata.
type ChapterRow struct {
	ID       string
	Position int
	Title    string
}

// SegmentRow is the minimal projection of a segment needed for
// assembly.
type SegmentRow struct {
	ID              string
	ChapterID       string
	ChapterPosition int
	GlobalPosition  int
	AudioPath       string
	PauseAfterMS    int
	Status          string
}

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
	Jobs     *controller.Jobs
	Log      *zap.Logger
	WorkerID string
	PollMS   int
}

// Worker is the long-lived goroutine.
type Worker struct {
	opts   Options
	wg     sync.WaitGroup
	cancel context.CancelFunc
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
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.wg.Add(1)
	go w.run(ctx)
	return w
}

// Stop signals the assembler to exit.
func (w *Worker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
}

func (w *Worker) run(ctx context.Context) {
	defer w.wg.Done()
	rq := &runtimeQueue{m: w.opts.Queue}
	rr := &runtimeRepo{db: w.opts.DB}
	w.opts.Log.Info("Assembler worker started", zap.String("id", w.opts.WorkerID))
	ticker := time.NewTicker(time.Duration(w.opts.PollMS) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		worked, err := w.tick(ctx, rq, rr)
		if err != nil {
			w.opts.Log.Warn("Assembler tick error", zap.Error(err))
		}
		if !worked {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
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
	if err := w.processOne(task, rq, rr); err != nil {
		w.opts.Log.Warn("Assembler task failed", zap.String("task", task.ID), zap.Error(err))
		_ = rq.FailTask(task.ID, err.Error(), false)
	}
	return true, nil
}

func (w *Worker) processOne(task Task, rq Queue, rr JobRepository) error {
	job, err := rr.GetJob(task.JobID)
	if err != nil {
		return fmt.Errorf("读取任务失败: %w", err)
	}
	segments, err := rr.SegmentRows(task.JobID)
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
	_ = w.opts.Jobs.SetJobStatus(task.JobID, string(lifecycle.JobAssembling), nil)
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
	chapters, _ := rr.ChapterRows(task.JobID)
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
			if err := addTailSilence(it.AudioPath, target, it.PauseAfterMS); err != nil {
				return fmt.Errorf("片段 %d 末尾静音失败: %w", it.GlobalPosition, err)
			}
			prepared = append(prepared, target)
		}
		chapterPath := filepath.Join(chapterDir, fmt.Sprintf("%04d.flac", pos))
		if err := concatFiles(prepared, chapterPath); err != nil {
			return fmt.Errorf("章节 %d 拼接失败: %w", pos, err)
		}
		dur, err := probeDuration(chapterPath)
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
	if err := concatFiles(chapterPaths, fullLossless); err != nil {
		return fmt.Errorf("总拼接失败: %w", err)
	}
	normalized := filepath.Join(outputDir, "book-normalized.flac")
	measured, err := loudnorm(fullLossless, normalized, w.opts.Cfg.LoudnessLUFS, w.opts.Cfg.TruePeakDB)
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
		if err := encodeFinal(normalized, metadataPath, job, target, bitrate); err != nil {
			return fmt.Errorf("编码 %s 失败: %w", format, err)
		}
		probe, err := ffprobe(target)
		if err != nil {
			return fmt.Errorf("探测输出 %s 失败: %w", format, err)
		}
		audio := pickAudioStream(probe)
		chapters, _ := probe["chapters"].([]any)
		dur, _ := strconv.ParseFloat(fmt.Sprint(probe["format"].(map[string]any)["duration"]), 64)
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
	if err := w.opts.Jobs.SetJobStatus(task.JobID, string(lifecycle.JobCompleted), nil); err != nil {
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

func runFFmpeg(args ...string) error {
	cmd := exec.Command("ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg %s: %s: %w", strings.Join(args[:3], " "), string(out), err)
	}
	return nil
}

func runFFmpegTimeout(timeout time.Duration, args ...string) error {
	cmd := exec.Command("ffmpeg", args...)
	timer := time.AfterFunc(timeout, func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	defer timer.Stop()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg %s: %s: %w", strings.Join(args[:3], " "), string(out), err)
	}
	return nil
}

func concatFiles(paths []string, dest string) error {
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
	return runFFmpeg("-hide_banner", "-loglevel", "error", "-y",
		"-f", "concat", "-safe", "0", "-i", manifest,
		"-c:a", "flac", dest)
}

func addTailSilence(src, dest string, milliseconds int) error {
	dur := fmt.Sprintf("%.3f", float64(maxInt(milliseconds, 0))/1000.0)
	return runFFmpeg("-hide_banner", "-loglevel", "error", "-y",
		"-i", src,
		"-af", "aresample=24000,aformat=sample_fmts=s16:channel_layouts=mono,apad=pad_dur="+dur,
		"-c:a", "flac", dest)
}

func probeDuration(path string) (float64, error) {
	out, err := exec.Command("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path).Output()
	if err != nil {
		return 0, err
	}
	var r struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return 0, err
	}
	return strconv.ParseFloat(r.Format.Duration, 64)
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

var loudnormJSON = regexp.MustCompile(`\{\s*"input_i".*?\}`)

func loudnorm(src, dest string, lufs, truePeak float64) (map[string]any, error) {
	common := fmt.Sprintf("I=%.1f:TP=%.1f:LRA=7", lufs, truePeak)
	first := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", src,
		"-af", "loudnorm="+common+":print_format=json", "-f", "null", "-")
	out, _ := first.CombinedOutput()
	_ = first.Run()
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
	if err := runFFmpegTimeout(2*time.Hour, "-hide_banner", "-loglevel", "error", "-y",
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

func encodeFinal(normalized, metadata string, job JobInfo, target, bitrate string) error {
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
	return runFFmpegTimeout(2*time.Hour, args...)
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

// ── runtime adapters ─────────────────────────────────────────────────

type runtimeQueue struct{ m *queue.Manager }

func (q *runtimeQueue) ClaimTask(kind, driverID string) (Task, error) {
	row, err := q.m.ClaimTask(kind, driverID)
	if err != nil {
		return Task{}, err
	}
	return Task{
		ID: row.ID, JobID: row.JobID, Kind: row.Kind,
		SubjectID: row.SubjectID, Payload: row.Payload(),
	}, nil
}
func (q *runtimeQueue) CompleteTask(id string) error { return q.m.CompleteTask(id) }
func (q *runtimeQueue) FailTask(id, reason string, retry bool) error {
	return q.m.FailTask(id, reason, retry)
}

type runtimeRepo struct{ db *database.DB }

func (r *runtimeRepo) GetJob(id string) (JobInfo, error) {
	// We need the work_dir, options_json, cover_path and the basic
	// metadata in one shot. The model.GetJob already does most of
	// this for the API; we read a slim projection here.
	type row struct {
		WorkDir        string
		OptionsJSON    string
		SourceFilename string
		Title          string
		Author         string
		Language       string
		CoverPath      *string
	}
	var r0 row
	if err := r.db.Table("jobs").
		Select("work_dir, options_json, source_filename, title, author, language, cover_path").
		Where("id = ?", id).
		Scan(&r0).Error; err != nil {
		return JobInfo{}, err
	}
	ji := JobInfo{
		ID:             id,
		WorkDir:        r0.WorkDir,
		OptionsJSON:    r0.OptionsJSON,
		SourceFilename: r0.SourceFilename,
		Title:          r0.Title,
		Author:         r0.Author,
		Language:       r0.Language,
	}
	if r0.CoverPath != nil {
		ji.CoverPath = *r0.CoverPath
	}
	return ji, nil
}
func (r *runtimeRepo) ChapterRows(jobID string) ([]ChapterRow, error) {
	type row struct {
		ID       string
		Position int
		Title    string
	}
	var rows []row
	if err := r.db.Table("chapters").Select("id, position, title").Where("job_id = ?", jobID).Order("position").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ChapterRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChapterRow{ID: r.ID, Position: r.Position, Title: r.Title})
	}
	return out, nil
}
func (r *runtimeRepo) SegmentRows(jobID string) ([]SegmentRow, error) {
	type row struct {
		ID              string
		ChapterID       string
		GlobalPosition  int
		AudioPath       *string
		PauseAfterMS    int
		Status          string
		ChapterPosition int
	}
	var rows []row
	if err := r.db.Table("segments s").
		Select("s.id, s.chapter_id, s.global_position, s.audio_path, s.pause_after_ms, s.status, c.position AS chapter_position").
		Joins("JOIN chapters c ON c.id = s.chapter_id").
		Where("s.job_id = ?", jobID).
		Order("s.global_position").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]SegmentRow, 0, len(rows))
	for _, r := range rows {
		sr := SegmentRow{
			ID: r.ID, ChapterID: r.ChapterID, GlobalPosition: r.GlobalPosition,
			PauseAfterMS: r.PauseAfterMS, Status: r.Status, ChapterPosition: r.ChapterPosition,
		}
		if r.AudioPath != nil {
			sr.AudioPath = *r.AudioPath
		}
		out = append(out, sr)
	}
	return out, nil
}
func (r *runtimeRepo) AddOutput(jobID string, output map[string]any) error {
	return r.db.AddOutput(jobID, output)
}
func (r *runtimeRepo) CompleteChapters(jobID string, chapters []map[string]any) error {
	return r.db.CompleteChapters(jobID, chapters)
}
func (r *runtimeRepo) Event(jobID *string, message, level, category string, data any) error {
	return r.db.Event(jobID, message, level, category, data)
}
