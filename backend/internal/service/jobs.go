package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"audiobook/backend/internal/books"
	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/model"
	"audiobook/backend/internal/security"
	"audiobook/backend/internal/textproc"
)

const cacheSchema = "segment-v3"

type Service struct {
	Config config.Config
	DB     *database.DB
}
type EditedChapter struct {
	Position int    `json:"position"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Included bool   `json:"included"`
}
type Overrides struct{ Title, Author, Language string }

func (s *Service) Preview(filename string, raw []byte) (model.Book, error) {
	safe := security.SanitizeFilename(filename, "book")
	kind, e := security.ValidateUpload(raw, safe, s.Config.MaxUploadMB*1024*1024, s.Config.MaxEPUBFiles, s.Config.MaxEPUBUnpackedMB*1024*1024)
	if e != nil {
		return model.Book{}, e
	}
	return books.Parse(safe, kind, raw)
}

func DecodeOptions(raw string) (model.GenerationOptions, error) {
	options := model.DefaultOptions()
	if strings.TrimSpace(raw) == "" {
		raw = "{}"
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&options); e != nil {
		return options, e
	}
	if options.VoiceMode != "preset" && options.VoiceMode != "clone" && options.VoiceMode != "design" {
		return options, fmt.Errorf("voice_mode 无效")
	}
	if options.Quality != "fast" && options.Quality != "standard" && options.Quality != "high" {
		return options, fmt.Errorf("quality 无效")
	}
	if options.SegmentTargetChars < 60 || options.SegmentTargetChars > 1000 || options.SegmentMaxChars < 100 || options.SegmentMaxChars > 1600 {
		return options, fmt.Errorf("分段参数超出范围")
	}
	if options.Seed < 0 {
		return options, fmt.Errorf("seed 不能小于 0")
	}
	for _, f := range options.OutputFormats {
		if f != "m4a" && f != "m4b" {
			return options, fmt.Errorf("output_formats 无效")
		}
	}
	return options, nil
}

func (s *Service) CreateJob(filename string, raw []byte, options model.GenerationOptions, over Overrides, edits []EditedChapter) (string, error) {
	if s.Config.TTSBackend != "local" && options.VoiceMode != "preset" {
		return "", fmt.Errorf("API TTS 后端目前仅支持预设音色")
	}
	safe := security.SanitizeFilename(filename, "book")
	kind, e := security.ValidateUpload(raw, safe, s.Config.MaxUploadMB*1024*1024, s.Config.MaxEPUBFiles, s.Config.MaxEPUBUnpackedMB*1024*1024)
	if e != nil {
		return "", e
	}
	book, e := books.Parse(safe, kind, raw)
	if e != nil {
		return "", e
	}
	if over.Title != "" {
		book.Title = over.Title
	}
	if over.Author != "" {
		book.Author = over.Author
	}
	if over.Language != "" {
		book.Language = over.Language
	} else if options.Language != "" && options.Language != "auto" {
		book.Language = options.Language
	}
	if options.Language == "auto" {
		options.Language = book.Language
	}
	if edits != nil {
		if e = applyEdits(&book, edits, options.Language, s.Config.MaxUploadMB*1024*1024); e != nil {
			return "", e
		}
	}
	jobID := database.NewID()
	work := filepath.Join(s.Config.JobsDir(), jobID)
	dirs := []string{"source", "text", "segments", "validation", "chapters", "output", "logs"}
	for _, d := range dirs {
		if e = os.MkdirAll(filepath.Join(work, d), 0o755); e != nil {
			os.RemoveAll(work)
			return "", e
		}
	}
	cleanup := true
	defer func() {
		if cleanup {
			os.RemoveAll(work)
		}
	}()
	sourcePath := filepath.Join(work, "source", safe)
	if e = os.WriteFile(sourcePath, raw, 0o644); e != nil {
		return "", e
	}
	var coverPath *string
	if len(book.Cover) > 0 && book.CoverExtension != "" {
		p := filepath.Join(work, "source", "cover"+book.CoverExtension)
		if e = os.WriteFile(p, book.Cover, 0o644); e != nil {
			return "", e
		}
		coverPath = &p
	}
	optionBytes, _ := json.Marshal(options)
	fingerprint := s.generationFingerprint(options)
	chaptersIn := []database.ChapterInput{}
	segmentsIn := []database.SegmentInput{}
	global := 0
	for _, chapter := range book.Chapters {
		cid := database.NewID()
		rawPath := filepath.Join(work, "text", fmt.Sprintf("%04d-raw.txt", chapter.Position))
		normPath := filepath.Join(work, "text", fmt.Sprintf("%04d-normalized.txt", chapter.Position))
		if e = os.WriteFile(rawPath, []byte(chapter.RawText), 0o644); e != nil {
			return "", e
		}
		if e = os.WriteFile(normPath, []byte(chapter.NormalizedText), 0o644); e != nil {
			return "", e
		}
		chaptersIn = append(chaptersIn, database.ChapterInput{ID: cid, Position: chapter.Position, Title: chapter.Title, Href: chapter.Href, Included: chapter.Included, RawPath: rawPath, NormalizedPath: normPath})
		if !chapter.Included {
			continue
		}
		for _, draft := range textproc.Segment(chapter.NormalizedText, options.SegmentTargetChars, options.SegmentMaxChars, options.PauseSentenceMS, options.PauseParagraphMS) {
			model := textproc.Prepare(draft.Text)
			payload := map[string]any{"text": model, "generation": fingerprint, "options": options, "normalizer": "v2-layout-aware", "cache_schema": cacheSchema}
			canonical, _ := json.Marshal(payload)
			sum := sha256.Sum256(canonical)
			segmentsIn = append(segmentsIn, database.SegmentInput{ID: database.NewID(), ChapterID: cid, Position: draft.Position, GlobalPosition: global, SourceText: draft.Text, ModelText: model, PauseAfterMS: draft.PauseAfterMS, InputHash: hex.EncodeToString(sum[:])})
			global++
		}
	}
	if len(segmentsIn) == 0 {
		return "", fmt.Errorf("书籍没有可生成的文本片段")
	}
	manifestChapters := make([]map[string]any, 0, len(book.Chapters))
	for _, chapter := range book.Chapters {
		manifestChapters = append(manifestChapters, map[string]any{"position": chapter.Position, "title": chapter.Title, "href": chapter.Href, "raw_text": chapter.RawText, "normalized_text": chapter.NormalizedText, "included": chapter.Included})
	}
	manifestBook := map[string]any{"title": book.Title, "author": book.Author, "language": book.Language, "description": book.Description, "cover_extension": nullableString(book.CoverExtension), "chapters": manifestChapters, "warnings": book.Warnings}
	manifest := map[string]any{"job_id": jobID, "source_filename": safe, "source_sha256": security.SHA256(raw), "book": manifestBook, "options": options, "model_id": s.modelID(options), "generation_fingerprint": fingerprint, "created_at": nowRFC3339(), "segment_count": len(segmentsIn)}
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")
	if e = os.WriteFile(filepath.Join(work, "manifest.json"), manifestBytes, 0o644); e != nil {
		return "", e
	}
	e = s.DB.CreateJob(database.JobInput{ID: jobID, SourceFilename: safe, SourceSHA256: security.SHA256(raw), SourceKind: kind, Title: book.Title, Author: book.Author, Language: book.Language, Description: book.Description, CoverPath: coverPath, OptionsJSON: string(optionBytes), WorkDir: work, Chapters: chaptersIn, Segments: segmentsIn})
	if e != nil {
		return "", e
	}
	for _, w := range book.Warnings {
		_ = s.DB.Event(&jobID, w, "warning", "parser", nil)
	}
	cleanup = false
	return jobID, nil
}

func applyEdits(book *model.Book, edits []EditedChapter, language string, max int64) error {
	if len(edits) != len(book.Chapters) {
		return fmt.Errorf("编辑后的章节与原书不一致，请重新解析后再试")
	}
	seen := map[int]bool{}
	var size int64
	for _, e := range edits {
		if e.Position < 0 || e.Position >= len(book.Chapters) || seen[e.Position] {
			return fmt.Errorf("编辑后的章节与原书不一致，请重新解析后再试")
		}
		seen[e.Position] = true
		size += int64(len([]byte(e.Text)))
		if size > max {
			return fmt.Errorf("编辑后的正文超过大小限制")
		}
		if strings.TrimSpace(e.Title) == "" || len([]rune(e.Title)) > 300 {
			return fmt.Errorf("章节标题无效")
		}
		c := &book.Chapters[e.Position]
		c.Title = strings.TrimSpace(e.Title)
		c.RawText = e.Text
		c.NormalizedText = textproc.Normalize(e.Text, language)
		c.Included = e.Included
	}
	return nil
}
func (s *Service) modelID(o model.GenerationOptions) string {
	if s.Config.TTSBackend != "local" {
		return "api:" + s.Config.TTSAPIModel
	}
	if o.VoiceMode == "clone" {
		return s.Config.TTSModelClone
	}
	if o.VoiceMode == "design" {
		return s.Config.TTSModelDesign
	}
	return s.Config.TTSModelPreset
}
func (s *Service) generationFingerprint(o model.GenerationOptions) map[string]any {
	model := s.modelID(o)
	voice := map[string]any{"mode": "preset", "speaker": o.Speaker}
	if o.VoiceMode == "design" {
		description := ""
		if o.VoiceDesign != nil {
			description = *o.VoiceDesign
		}
		voice = map[string]any{"mode": "design_then_clone", "description": description, "prompt_version": "voice-prompt-v1", "design_clone_version": "design-clone-v1"}
	} else if o.VoiceMode == "clone" {
		voiceID := stringPtr(o.VoiceID)
		referencePath, referenceText, referenceHash := "", "", ""
		if voiceID != "" {
			if row, err := s.DB.GetVoice(voiceID); err == nil {
				if v, ok := row["reference_audio_path"].(string); ok {
					referencePath = v
					if b, e := os.ReadFile(v); e == nil {
						referenceHash = security.SHA256(b)
					} else {
						referenceHash = "missing"
					}
				}
				if v, ok := row["reference_text"].(string); ok {
					referenceText = v
				}
			}
		}
		textSum := sha256.Sum256([]byte(referenceText))
		voice = map[string]any{"mode": "clone", "voice_id": voiceID, "reference_audio_path": referencePath, "reference_audio_sha256": referenceHash, "reference_text": referenceText, "reference_text_sha256": hex.EncodeToString(textSum[:]), "prompt_version": "voice-prompt-v1"}
	}
	result := map[string]any{"cache_schema": cacheSchema, "tts_backend": s.Config.TTSBackend, "model_id": model, "model_revision": modelRevision(model), "voice": voice}
	if s.Config.TTSBackend != "local" {
		result["api_url"] = s.Config.TTSAPIURL
	} else {
		result["qwen_tts_version"] = "0.1.1"
	}
	if o.VoiceMode == "design" {
		result["clone_model_id"] = s.Config.TTSModelClone
		result["clone_model_revision"] = modelRevision(s.Config.TTSModelClone)
	}
	return result
}
func modelRevision(ref string) string {
	info, e := os.Stat(ref)
	if e != nil || !info.IsDir() {
		return "remote:" + ref
	}
	type entry struct {
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		MtimeNS int64  `json:"mtime_ns"`
		SHA     string `json:"sha256,omitempty"`
	}
	items := []entry{}
	filepath.Walk(ref, func(p string, i os.FileInfo, e error) error {
		if e != nil || i.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(ref, p)
		x := entry{Path: filepath.ToSlash(rel), Size: i.Size(), MtimeNS: i.ModTime().UnixNano()}
		ext := strings.ToLower(filepath.Ext(p))
		if i.Size() <= 5*1024*1024 && (ext == ".json" || ext == ".txt" || ext == ".yaml" || ext == ".yml") {
			b, _ := os.ReadFile(p)
			x.SHA = security.SHA256(b)
		}
		items = append(items, x)
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	b, _ := json.Marshal(items)
	sum := sha256.Sum256(b)
	abs, _ := filepath.Abs(ref)
	return "local:" + abs + ":" + hex.EncodeToString(sum[:])
}
func stringPtr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339Nano) }
