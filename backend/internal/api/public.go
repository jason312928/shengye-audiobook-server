package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"audiobook/backend/internal/books"
	"audiobook/backend/internal/controller"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/media"
	"audiobook/backend/internal/security"
	"audiobook/backend/internal/textproc"

	"github.com/gin-gonic/gin"
)

// registerPublic wires the frontend-facing routes.
func (a *API) registerPublic(r *gin.Engine) {
	api := r.Group("/api")
	api.GET("/health", a.health)
	api.GET("/version", a.version)
	api.POST("/books/preview", a.preview)
	api.POST("/jobs", a.createJob)
	api.GET("/jobs", a.listJobs)
	api.GET("/jobs/:id", a.getJob)
	api.POST("/jobs/:id/:action", a.jobAction)
	api.DELETE("/jobs/:id", a.deleteJob)
	api.GET("/jobs/:id/events", a.events)
	api.GET("/jobs/:id/segments/review", a.review)
	api.PATCH("/segments/:id/regenerate", a.regenerate)
	api.POST("/segments/:id/accept", a.accept)
	api.POST("/segments/:id/reopen", a.reopen)
	api.GET("/segments/:id/audio", a.segmentAudio)
	api.GET("/jobs/:id/outputs/:format", a.output)
	api.GET("/jobs/:id/manifest", a.manifest)
	api.GET("/voices", a.voices)
	api.POST("/voices", a.createVoice)
	api.DELETE("/voices/:id", a.deleteVoice)
	api.GET("/settings", a.settings)
	api.GET("/settings/runtime", a.runtimeSettings)
	api.PUT("/settings/runtime", a.updateRuntimeSettings)
	api.GET("/models", a.listModelProfiles)
	api.POST("/models", a.createModelProfile)
	api.PUT("/models/:id", a.updateModelProfile)
	api.DELETE("/models/:id", a.deleteModelProfile)
	api.POST("/models/:id/apply", a.applyModelProfileHandler)
	// Bookshelf
	api.GET("/bookshelf", a.listBookshelf)
	api.POST("/bookshelf", a.addToBookshelf)
	api.GET("/bookshelf/:id", a.getBookshelfBook)
	api.GET("/bookshelf/:id/cover", a.bookshelfCover)
	api.PUT("/bookshelf/:id", a.updateBookshelfBook)
	api.DELETE("/bookshelf/:id", a.deleteBookshelfBook)
	api.POST("/bookshelf/:id/create-job", a.createJobFromBookshelf)
}

func (a *API) version(c *gin.Context) {
	version := a.ServiceVersion
	if version == "" {
		version = "dev"
	}
	c.JSON(http.StatusOK, gin.H{
		"server_version":          version,
		"api_version":             1,
		"minimum_desktop_version": "0.1.0",
		"capabilities": []string{
			"bookshelf",
			"job-control",
			"segment-review",
			"audio-preview",
			"output-download",
			"runtime-settings",
			"model-profiles",
			"custom-voices",
		},
	})
}

// presets is the static catalogue of preset voices shown in the UI.
var presets = []map[string]any{
	{"id": "Vivian", "name": "Vivian", "description": "明亮、清晰的年轻女声", "native_language": "zh"},
	{"id": "Serena", "name": "Serena", "description": "温暖、柔和的年轻女声", "native_language": "zh"},
	{"id": "Uncle_Fu", "name": "傅叔", "description": "低沉、醇厚的成熟男声", "native_language": "zh"},
	{"id": "Dylan", "name": "Dylan", "description": "清晰自然的北京男声", "native_language": "zh"},
	{"id": "Eric", "name": "Eric", "description": "略带沙哑、明亮的成都男声", "native_language": "zh"},
	{"id": "Ryan", "name": "Ryan", "description": "节奏感鲜明的英语男声", "native_language": "en"},
	{"id": "Aiden", "name": "Aiden", "description": "阳光、清晰的英语男声", "native_language": "en"},
	{"id": "Ono_Anna", "name": "小野杏", "description": "自然、轻柔的日语女声", "native_language": "ja"},
	{"id": "Sohee", "name": "Sohee", "description": "温暖、情感丰富的韩语女声", "native_language": "ko"},
}

func upload(c *gin.Context, max int64) (string, []byte, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max+1024*1024)
	file, e := c.FormFile("file")
	if e != nil {
		return "", nil, e
	}
	f, e := file.Open()
	if e != nil {
		return "", nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, max+1))
	if e != nil {
		return "", nil, e
	}
	if int64(len(raw)) > max {
		return "", nil, fmt.Errorf("文件超过上传大小限制")
	}
	return file.Filename, raw, nil
}

func (a *API) preview(c *gin.Context) {
	name, raw, e := upload(c, a.App.Config.MaxUploadMB*1024*1024)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	book, e := a.App.Preview(name, raw)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	chapters := make([]gin.H, 0, len(book.Chapters))
	for _, chapter := range book.Chapters {
		chapters = append(chapters, gin.H{"position": chapter.Position, "title": chapter.Title, "text": chapter.RawText, "included": chapter.Included})
	}
	c.JSON(200, gin.H{"title": book.Title, "author": book.Author, "language": book.Language, "chapters": chapters, "warnings": book.Warnings})
}

func (a *API) createJob(c *gin.Context) {
	name, raw, e := upload(c, a.App.Config.MaxUploadMB*1024*1024)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	options, e := controller.DecodeOptions(c.DefaultPostForm("options_json", "{}"))
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	var edits []controller.EditedChapter
	if value, ok := c.GetPostForm("chapters_json"); ok {
		decoder := json.NewDecoder(strings.NewReader(value))
		decoder.DisallowUnknownFields()
		if e = decoder.Decode(&edits); e != nil {
			detail(c, 422, e.Error())
			return
		}
	} else {
		edits = nil
	}
	over := controller.Overrides{Title: c.PostForm("title"), Author: c.PostForm("author"), Language: c.PostForm("language")}
	id, e := a.App.CreateJob(name, raw, options, over, edits)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	if e = a.App.CreateSegmentTasks(id, options); e != nil {
		detail(c, 500, e.Error())
		return
	}
	job, e := a.DB.GetJob(id)
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(201, job)
}

func (a *API) listJobs(c *gin.Context) {
	jobs, e := a.DB.ListJobs()
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, jobs)
}

func (a *API) getJob(c *gin.Context) {
	job, e := a.DB.GetJob(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, job)
}

func (a *API) jobAction(c *gin.Context) {
	action := c.Param("action")
	if action != "pause" && action != "resume" && action != "cancel" && action != "retry" {
		detail(c, 404, "未知操作")
		return
	}
	state, e := a.App.RequestAction(c.Param("id"), action)
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, gin.H{"status": state})
}

func (a *API) deleteJob(c *gin.Context) {
	dir, e := a.DB.DeleteJob(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	if _, e = security.EnsureWithin(a.App.Config.JobsDir(), dir); e != nil {
		handleErr(c, e)
		return
	}
	if e = os.RemoveAll(dir); e != nil {
		handleErr(c, e)
		return
	}
	c.Status(204)
}

func (a *API) events(c *gin.Context) {
	items, e := a.DB.Events(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, items)
}

func (a *API) review(c *gin.Context) {
	page := queryInt(c, "page", 1)
	size := queryInt(c, "page_size", 10)
	view := c.DefaultQuery("view", "review")
	if page < 1 || size < 1 || size > 50 || (view != "review" && view != "accepted") {
		detail(c, 422, "查询参数无效")
		return
	}
	result, e := a.DB.ReviewSegments(c.Param("id"), page, size, view)
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, result)
}

func (a *API) regenerate(c *gin.Context) {
	var body struct {
		Text string `json:"text"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if len([]rune(body.Text)) > 5000 {
		detail(c, 422, "文本超过长度限制")
		return
	}
	current, e := a.DB.GetSegment(c.Param("id"))
	if e != nil {
		detail(c, 404, "片段不存在")
		return
	}
	prepared := textproc.Prepare(body.Text)
	payload := fmt.Sprintf("manual-v2\x00%s\x00%v\x00%s\x00%s", current["job_id"], current["global_position"], current["source_text"], prepared)
	sum := sha256.Sum256([]byte(payload))
	job, e := a.App.RegenerateSegment(c.Param("id"), prepared, hex.EncodeToString(sum[:]))
	if e != nil {
		handleErr(c, e)
		return
	}
	action := "已修改并重新排队"
	if !textproc.IsSpeakable(prepared) {
		action = "改为纯停顿并重新排队"
	}
	_ = a.DB.Event(&job, fmt.Sprintf("片段 %v %s", current["global_position"], action), "info", "job", nil)
	c.JSON(200, gin.H{"status": "queued"})
}

func (a *API) accept(c *gin.Context) {
	job, e := a.App.AcceptSegment(c.Param("id"))
	if e != nil {
		if errors.Is(e, database.ErrNotFound) {
			detail(c, 404, "片段不存在")
		} else {
			handleErr(c, e)
		}
		return
	}
	_ = a.DB.Event(&job, "人工接受当前片段", "info", "quality", nil)
	c.JSON(200, gin.H{"status": "accepted"})
}

func (a *API) reopen(c *gin.Context) {
	job, e := a.App.ReopenSegment(c.Param("id"))
	if e != nil {
		if errors.Is(e, database.ErrNotFound) {
			detail(c, 404, "片段不存在")
		} else {
			handleErr(c, e)
		}
		return
	}
	_ = a.DB.Event(&job, "已撤销人工接受，片段重新进入复核", "info", "quality", nil)
	c.JSON(200, gin.H{"status": "needs_review"})
}

func (a *API) segmentAudio(c *gin.Context) {
	segment, e := a.DB.GetSegment(c.Param("id"))
	if e != nil || segment["audio_path"] == nil {
		detail(c, 404, "片段音频不存在")
		return
	}
	job, e := a.DB.GetJob(segment["job_id"].(string))
	if e != nil {
		detail(c, 404, "片段音频不存在")
		return
	}
	p, e := security.EnsureWithin(job.WorkDir, segment["audio_path"].(string))
	if e != nil {
		detail(c, 404, "片段音频不存在")
		return
	}
	c.FileAttachment(p, filepath.Base(p))
}

func (a *API) output(c *gin.Context) {
	job, e := a.DB.GetJob(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	for _, item := range job.Outputs {
		if item["format"] == c.Param("format") {
			p, e := security.EnsureWithin(job.WorkDir, item["path"].(string))
			if e != nil {
				break
			}
			c.Header("Content-Type", "audio/mp4")
			c.FileAttachment(p, filepath.Base(p))
			return
		}
	}
	detail(c, 404, "输出不存在")
}

func (a *API) manifest(c *gin.Context) {
	job, e := a.DB.GetJob(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	p, e := security.EnsureWithin(job.WorkDir, filepath.Join(job.WorkDir, "manifest.json"))
	if e != nil {
		detail(c, 404, "生成清单不存在")
		return
	}
	if _, e = os.Stat(p); e != nil {
		detail(c, 404, "生成清单不存在")
		return
	}
	c.FileAttachment(p, c.Param("id")+"-manifest.json")
}

func (a *API) voices(c *gin.Context) {
	custom, e := a.DB.ListVoices()
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, gin.H{"presets": presets, "custom": custom})
}

func (a *API) createVoice(c *gin.Context) {
	name, raw, e := upload(c, 100*1024*1024)
	if e != nil {
		detail(c, 422, "参考音频不可用："+e.Error())
		return
	}
	voiceName := strings.TrimSpace(c.PostForm("name"))
	if voiceName == "" || len([]rune(voiceName)) > 100 {
		detail(c, 422, "参考音频不可用：名称无效")
		return
	}
	id := database.NewID()
	dir := filepath.Join(a.App.Config.VoicesDir(), id)
	if e = os.MkdirAll(dir, 0o755); e != nil {
		handleErr(c, e)
		return
	}
	defer func() {
		if e != nil {
			os.RemoveAll(dir)
		}
	}()
	staged := filepath.Join(dir, security.SanitizeFilename(name, "reference"))
	if e = os.WriteFile(staged, raw, 0o644); e != nil {
		detail(c, 422, "参考音频不可用："+e.Error())
		return
	}
	standard := filepath.Join(dir, "reference.flac")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-i", staged, "-ar", "24000", "-ac", "1", "-c:a", "flac", standard)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		e = runErr
		detail(c, 422, "参考音频不可用："+string(out))
		return
	}
	duration, probeErr := media.Duration(standard)
	if probeErr != nil || duration < 3 || duration > 60 {
		e = fmt.Errorf("duration")
		detail(c, 422, "参考音频不可用：参考音频时长需为 3–60 秒，建议 10–30 秒")
		return
	}
	validation := gin.H{"duration_seconds": duration, "sample_rate": 24000, "channels": 1}
	e = a.DB.CreateVoice(id, voiceName, standard, c.PostForm("reference_text"), defaultString(c.PostForm("language"), "auto"), c.PostForm("notes"), validation)
	if e != nil {
		detail(c, 422, "参考音频不可用："+e.Error())
		return
	}
	os.Remove(staged)
	c.JSON(201, gin.H{"id": id, "name": voiceName, "mode": "clone", "reference_audio_path": standard, "reference_text": c.PostForm("reference_text"), "language": defaultString(c.PostForm("language"), "auto"), "notes": c.PostForm("notes"), "validation": validation})
}

func (a *API) deleteVoice(c *gin.Context) {
	audio, e := a.DB.DeleteVoice(c.Param("id"))
	if e != nil {
		if errors.Is(e, database.ErrNotFound) {
			detail(c, 404, "声音不存在")
		} else {
			handleErr(c, e)
		}
		return
	}
	if audio != "" {
		p, e := security.EnsureWithin(a.App.Config.VoicesDir(), audio)
		if e == nil {
			_ = os.RemoveAll(filepath.Dir(p))
		}
	}
	c.Status(204)
}

// ── Bookshelf handlers ────────────────────────────────────────────────

func (a *API) listBookshelf(c *gin.Context) {
	books, e := a.DB.ListBooks()
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, books)
}

func (a *API) addToBookshelf(c *gin.Context) {
	name, raw, e := upload(c, a.App.Config.MaxUploadMB*1024*1024)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	safe := security.SanitizeFilename(name, "book")
	kind, e := security.ValidateUpload(raw, safe, a.App.Config.MaxUploadMB*1024*1024, a.App.Config.MaxEPUBFiles, a.App.Config.MaxEPUBUnpackedMB*1024*1024)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	book, e := books.Parse(safe, kind, raw)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	// Honour user overrides from form fields.
	if v := strings.TrimSpace(c.PostForm("title")); v != "" {
		book.Title = v
	}
	if v := strings.TrimSpace(c.PostForm("author")); v != "" {
		book.Author = v
	}
	if v := strings.TrimSpace(c.PostForm("language")); v != "" {
		book.Language = v
	}

	id := database.NewID()
	dir := filepath.Join(a.App.Config.BookshelfDir(), id)
	if e = os.MkdirAll(dir, 0o755); e != nil {
		handleErr(c, e)
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			os.RemoveAll(dir)
		}
	}()

	// Persist the source file.
	storedPath := filepath.Join(dir, safe)
	if e = os.WriteFile(storedPath, raw, 0o644); e != nil {
		detail(c, 422, e.Error())
		return
	}

	// Persist cover if present.
	var coverPath *string
	if len(book.Cover) > 0 && book.CoverExtension != "" {
		p := filepath.Join(dir, "cover"+book.CoverExtension)
		if e = os.WriteFile(p, book.Cover, 0o644); e != nil {
			detail(c, 422, e.Error())
			return
		}
		coverPath = &p
	}

	// Serialise chapters for storage.
	chaptersOut := make([]map[string]any, 0, len(book.Chapters))
	for _, ch := range book.Chapters {
		chaptersOut = append(chaptersOut, map[string]any{
			"position": ch.Position, "title": ch.Title,
			"text": ch.RawText, "included": ch.Included,
		})
	}
	chaptersJSON, _ := json.Marshal(chaptersOut)
	warningsJSON, _ := json.Marshal(book.Warnings)

	e = a.DB.CreateBook(database.BookshelfBookInput{
		ID: id, Title: book.Title, Author: book.Author,
		Language: book.Language, Description: book.Description,
		SourceFilename: safe, SourceSHA256: security.SHA256(raw),
		SourceKind: kind, CoverPath: coverPath, FilePath: storedPath,
		ChaptersJSON: string(chaptersJSON), WarningsJSON: string(warningsJSON),
	})
	if e != nil {
		detail(c, 500, e.Error())
		return
	}
	cleanup = false

	c.JSON(201, map[string]any{
		"id": id, "title": book.Title, "author": book.Author,
		"language": book.Language, "source_kind": kind,
		"chapter_count": len(book.Chapters), "warnings": book.Warnings,
	})
}

func (a *API) getBookshelfBook(c *gin.Context) {
	book, e := a.DB.GetBook(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, book)
}

func (a *API) bookshelfCover(c *gin.Context) {
	book, e := a.DB.GetBook(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	cp, _ := book["cover_path"].(*string)
	if cp == nil || *cp == "" {
		detail(c, 404, "该书无封面")
		return
	}
	p, e := security.EnsureWithin(a.App.Config.BookshelfDir(), *cp)
	if e != nil {
		detail(c, 404, "封面文件不存在")
		return
	}
	if _, e = os.Stat(p); e != nil {
		detail(c, 404, "封面文件不存在")
		return
	}
	ext := strings.ToLower(filepath.Ext(p))
	ct := "image/jpeg"
	switch ext {
	case ".png":
		ct = "image/png"
	case ".gif":
		ct = "image/gif"
	case ".webp":
		ct = "image/webp"
	case ".svg":
		ct = "image/svg+xml"
	}
	c.Header("Cache-Control", "public, max-age=86400")
	c.Header("Content-Type", ct)
	c.File(p)
}

func (a *API) updateBookshelfBook(c *gin.Context) {
	var body struct {
		Title    string                   `json:"title"`
		Author   string                   `json:"author"`
		Language string                   `json:"language"`
		Chapters []map[string]interface{} `json:"chapters"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	existing, e := a.DB.GetBook(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	// Merge title / author / language if provided.
	title := defaultString(body.Title, existing["title"].(string))
	author := defaultString(body.Author, existing["author"].(string))
	language := defaultString(body.Language, existing["language"].(string))

	chaptersOut := body.Chapters
	if chaptersOut == nil {
		// Keep existing chapters when not provided.
		if existing["chapters"] != nil {
			if arr, ok := existing["chapters"].([]map[string]any); ok {
				chaptersOut = arr
			}
		}
	}
	chaptersJSON, _ := json.Marshal(chaptersOut)
	warningsJSON, _ := json.Marshal(existing["warnings"])

	if e = a.DB.UpdateBook(
		c.Param("id"),
		title,
		author,
		language,
		string(chaptersJSON),
		string(warningsJSON),
	); e != nil {
		handleErr(c, e)
		return
	}
	updated, e := a.DB.GetBook(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, updated)
}

func (a *API) deleteBookshelfBook(c *gin.Context) {
	filePath, coverPath, e := a.DB.DeleteBook(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	// Remove on-disk directory.
	dir := filepath.Dir(filePath)
	if _, ee := security.EnsureWithin(a.App.Config.BookshelfDir(), dir); ee == nil {
		_ = os.RemoveAll(dir)
	}
	_ = coverPath // kept for consistency; cleaned up via dir removal.
	c.Status(204)
}

func (a *API) createJobFromBookshelf(c *gin.Context) {
	bookEntry, e := a.DB.GetBook(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	filePath, _ := bookEntry["file_path"].(string)
	raw, e := os.ReadFile(filePath)
	if e != nil {
		detail(c, 422, "书架文件不可读")
		return
	}
	options, e := controller.DecodeOptions(c.DefaultPostForm("options_json", "{}"))
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	var edits []controller.EditedChapter
	if value, ok := c.GetPostForm("chapters_json"); ok {
		decoder := json.NewDecoder(strings.NewReader(value))
		decoder.DisallowUnknownFields()
		if e = decoder.Decode(&edits); e != nil {
			detail(c, 422, e.Error())
			return
		}
	} else {
		// Build edits from stored chapters when the caller did not send them.
		if chs, ok := bookEntry["chapters"].([]map[string]any); ok {
			for _, ch := range chs {
				pos, _ := ch["position"].(float64)
				title, _ := ch["title"].(string)
				text, _ := ch["text"].(string)
				inc, _ := ch["included"].(bool)
				edits = append(edits, controller.EditedChapter{
					Position: int(pos), Title: title, Text: text, Included: inc,
				})
			}
		}
	}

	filename := bookEntry["source_filename"].(string)
	over := controller.Overrides{
		Title:    defaultString(c.PostForm("title"), bookEntry["title"].(string)),
		Author:   defaultString(c.PostForm("author"), bookEntry["author"].(string)),
		Language: defaultString(c.PostForm("language"), bookEntry["language"].(string)),
	}
	id, e := a.App.CreateJob(filename, raw, options, over, edits)
	if e != nil {
		detail(c, 422, e.Error())
		return
	}
	if e = a.App.CreateSegmentTasks(id, options); e != nil {
		detail(c, 500, e.Error())
		return
	}
	job, e := a.DB.GetJob(id)
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(201, job)
}
