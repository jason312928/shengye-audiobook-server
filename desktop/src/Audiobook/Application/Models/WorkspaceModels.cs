using System.Text.Json;
using System.Text.Json.Serialization;

namespace Audiobook.Application.Models;

public sealed record BookChapter(
    [property: JsonPropertyName("position")] int Position,
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("text")] string Text,
    [property: JsonPropertyName("included")] bool Included);

public sealed record BookshelfBook(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("author")] string Author,
    [property: JsonPropertyName("language")] string Language,
    [property: JsonPropertyName("description")] string Description,
    [property: JsonPropertyName("source_filename")] string SourceFilename,
    [property: JsonPropertyName("source_kind")] string SourceKind,
    [property: JsonPropertyName("cover_path")] string? CoverPath,
    [property: JsonPropertyName("chapter_count")] int ChapterCount,
    [property: JsonPropertyName("warnings")] IReadOnlyList<string> Warnings,
    [property: JsonPropertyName("created_at")] string CreatedAt);

public sealed record BookshelfBookDetail(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("author")] string Author,
    [property: JsonPropertyName("language")] string Language,
    [property: JsonPropertyName("description")] string Description,
    [property: JsonPropertyName("source_filename")] string SourceFilename,
    [property: JsonPropertyName("source_kind")] string SourceKind,
    [property: JsonPropertyName("cover_path")] string? CoverPath,
    [property: JsonPropertyName("chapter_count")] int ChapterCount,
    [property: JsonPropertyName("warnings")] IReadOnlyList<string> Warnings,
    [property: JsonPropertyName("created_at")] string CreatedAt,
    [property: JsonPropertyName("file_path")] string FilePath,
    [property: JsonPropertyName("chapters")] IReadOnlyList<BookChapter> Chapters,
    [property: JsonPropertyName("updated_at")] string UpdatedAt);

public sealed record BookUpdateRequest(
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("author")] string Author,
    [property: JsonPropertyName("language")] string Language,
    [property: JsonPropertyName("chapters")] IReadOnlyList<BookChapter> Chapters);

public sealed class GenerationOptions
{
    [JsonPropertyName("voice_mode")] public string VoiceMode { get; set; } = "preset";
    [JsonPropertyName("speaker")] public string Speaker { get; set; } = "Vivian";
    [JsonPropertyName("voice_id")] public string? VoiceId { get; set; }
    [JsonPropertyName("voice_design")] public string? VoiceDesign { get; set; } = "沉稳、温暖、清晰的成年女声，适合文学有声书叙述，语速自然，情绪克制";
    [JsonPropertyName("language")] public string Language { get; set; } = "auto";
    [JsonPropertyName("quality")] public string Quality { get; set; } = "standard";
    [JsonPropertyName("output_formats")] public List<string> OutputFormats { get; set; } = ["m4a", "m4b"];
    [JsonPropertyName("bitrate")] public string Bitrate { get; set; } = "96k";
    [JsonPropertyName("temperature")] public double? Temperature { get; set; }
    [JsonPropertyName("top_p")] public double? TopP { get; set; }
    [JsonPropertyName("top_k")] public int? TopK { get; set; }
    [JsonPropertyName("repetition_penalty")] public double? RepetitionPenalty { get; set; }
    [JsonPropertyName("seed")] public int Seed { get; set; } = 42;
    [JsonPropertyName("segment_target_chars")] public int SegmentTargetChars { get; set; } = 280;
    [JsonPropertyName("segment_max_chars")] public int SegmentMaxChars { get; set; } = 420;
    [JsonPropertyName("pause_sentence_ms")] public int PauseSentenceMs { get; set; } = 260;
    [JsonPropertyName("pause_paragraph_ms")] public int PauseParagraphMs { get; set; } = 620;
    [JsonPropertyName("pause_chapter_ms")] public int PauseChapterMs { get; set; } = 1200;
}

public sealed record JobSummary(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("author")] string Author,
    [property: JsonPropertyName("language")] string Language,
    [property: JsonPropertyName("created_at")] string CreatedAt,
    [property: JsonPropertyName("updated_at")] string UpdatedAt,
    [property: JsonPropertyName("progress")] double Progress,
    [property: JsonPropertyName("completed_segments")] int CompletedSegments,
    [property: JsonPropertyName("total_segments")] int TotalSegments,
    [property: JsonPropertyName("current_chapter")] string? CurrentChapter,
    [property: JsonPropertyName("generated_duration_seconds")] double GeneratedDurationSeconds,
    [property: JsonPropertyName("realtime_factor")] double? RealtimeFactor,
    [property: JsonPropertyName("error")] string? Error);

public sealed record JobChapter(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("position")] int Position,
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("duration_seconds")] double DurationSeconds,
    [property: JsonPropertyName("total_segments")] int TotalSegments,
    [property: JsonPropertyName("completed_segments")] int CompletedSegments);

public sealed record JobOutput(
    [property: JsonPropertyName("format")] string Format,
    [property: JsonPropertyName("size_bytes")] long SizeBytes,
    [property: JsonPropertyName("duration_seconds")] double DurationSeconds,
    [property: JsonPropertyName("codec")] string Codec,
    [property: JsonPropertyName("bitrate")] int? Bitrate,
    [property: JsonPropertyName("sample_rate")] int? SampleRate,
    [property: JsonPropertyName("channels")] int? Channels,
    [property: JsonPropertyName("chapter_count")] int ChapterCount);

public sealed record JobEvent(
    [property: JsonPropertyName("id")] long Id,
    [property: JsonPropertyName("level")] string Level,
    [property: JsonPropertyName("category")] string Category,
    [property: JsonPropertyName("message")] string Message,
    [property: JsonPropertyName("created_at")] string CreatedAt);

public sealed record JobDetail(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("author")] string Author,
    [property: JsonPropertyName("language")] string Language,
    [property: JsonPropertyName("created_at")] string CreatedAt,
    [property: JsonPropertyName("updated_at")] string UpdatedAt,
    [property: JsonPropertyName("progress")] double Progress,
    [property: JsonPropertyName("completed_segments")] int CompletedSegments,
    [property: JsonPropertyName("total_segments")] int TotalSegments,
    [property: JsonPropertyName("current_chapter")] string? CurrentChapter,
    [property: JsonPropertyName("generated_duration_seconds")] double GeneratedDurationSeconds,
    [property: JsonPropertyName("realtime_factor")] double? RealtimeFactor,
    [property: JsonPropertyName("error")] string? Error,
    [property: JsonPropertyName("options")] GenerationOptions Options,
    [property: JsonPropertyName("source_filename")] string SourceFilename,
    [property: JsonPropertyName("chapters")] IReadOnlyList<JobChapter> Chapters,
    [property: JsonPropertyName("outputs")] IReadOnlyList<JobOutput> Outputs,
    [property: JsonPropertyName("recent_events")] IReadOnlyList<JobEvent> RecentEvents,
    [property: JsonPropertyName("retry_count")] int RetryCount,
    [property: JsonPropertyName("started_at")] string? StartedAt,
    [property: JsonPropertyName("finished_at")] string? FinishedAt,
    [property: JsonPropertyName("estimated_remaining_seconds")] double? EstimatedRemainingSeconds);

public sealed record ReviewSegment(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("global_position")] int GlobalPosition,
    [property: JsonPropertyName("chapter_title")] string ChapterTitle,
    [property: JsonPropertyName("source_text")] string SourceText,
    [property: JsonPropertyName("model_text")] string ModelText,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("error")] string? Error,
    [property: JsonPropertyName("audio_path")] string? AudioPath,
    [property: JsonPropertyName("asr_text")] string? AsrText,
    [property: JsonPropertyName("similarity")] double? Similarity,
    [property: JsonPropertyName("attempts")] int Attempts);

public sealed record ReviewPage(
    [property: JsonPropertyName("items")] IReadOnlyList<ReviewSegment> Items,
    [property: JsonPropertyName("page")] int Page,
    [property: JsonPropertyName("page_size")] int PageSize,
    [property: JsonPropertyName("pages")] int Pages,
    [property: JsonPropertyName("total")] int Total,
    [property: JsonPropertyName("review_total")] int ReviewTotal,
    [property: JsonPropertyName("accepted_total")] int AcceptedTotal);

public sealed record PresetVoice(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("description")] string Description,
    [property: JsonPropertyName("native_language")] string NativeLanguage);

public sealed record CustomVoice(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("mode")] string Mode,
    [property: JsonPropertyName("reference_audio_path")] string? ReferenceAudioPath,
    [property: JsonPropertyName("reference_text")] string? ReferenceText,
    [property: JsonPropertyName("language")] string Language,
    [property: JsonPropertyName("notes")] string Notes,
    [property: JsonPropertyName("validation_json")] string? ValidationJson,
    [property: JsonPropertyName("created_at")] string CreatedAt);

public sealed record VoicesResponse(
    [property: JsonPropertyName("presets")] IReadOnlyList<PresetVoice> Presets,
    [property: JsonPropertyName("custom")] IReadOnlyList<CustomVoice> Custom);

public sealed record RuntimeField(
    [property: JsonPropertyName("key")] string Key,
    [property: JsonPropertyName("label")] string Label,
    [property: JsonPropertyName("group")] string Group,
    [property: JsonPropertyName("type")] string Type,
    [property: JsonPropertyName("value")] JsonElement Value,
    [property: JsonPropertyName("choices")] IReadOnlyList<string>? Choices,
    [property: JsonPropertyName("minimum")] double? Minimum,
    [property: JsonPropertyName("maximum")] double? Maximum,
    [property: JsonPropertyName("hint")] string? Hint,
    [property: JsonPropertyName("overridden_by_env")] bool OverriddenByEnvironment);

public sealed record RuntimeSettings(
    [property: JsonPropertyName("fields")] IReadOnlyList<RuntimeField> Fields,
    [property: JsonPropertyName("config_path")] string ConfigPath,
    [property: JsonPropertyName("groups")] IReadOnlyList<string> Groups,
    [property: JsonPropertyName("restart_required")] bool RestartRequired);

public sealed record RuntimeSettingsUpdate(
    [property: JsonPropertyName("values")] Dictionary<string, JsonElement> Values);

public sealed class ModelProfileInput
{
    [JsonPropertyName("name")] public string Name { get; set; } = string.Empty;
    [JsonPropertyName("kind")] public string Kind { get; set; } = "tts";
    [JsonPropertyName("role")] public string Role { get; set; } = "preset";
    [JsonPropertyName("provider")] public string Provider { get; set; } = "local";
    [JsonPropertyName("model")] public string Model { get; set; } = string.Empty;
    [JsonPropertyName("api_url")] public string ApiUrl { get; set; } = string.Empty;
    [JsonPropertyName("api_key")] public string ApiKey { get; set; } = string.Empty;
    [JsonPropertyName("fallback_local")] public bool FallbackLocal { get; set; }
    [JsonPropertyName("local_model")] public string LocalModel { get; set; } = string.Empty;
    [JsonPropertyName("local_url")] public string LocalUrl { get; set; } = "http://127.0.0.1:8791";
    [JsonPropertyName("request_template")] public string RequestTemplate { get; set; } = string.Empty;
    [JsonPropertyName("response_path")] public string ResponsePath { get; set; } = string.Empty;
    [JsonPropertyName("extra_headers")] public string ExtraHeaders { get; set; } = string.Empty;
}

public sealed record ModelProfile(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("kind")] string Kind,
    [property: JsonPropertyName("role")] string Role,
    [property: JsonPropertyName("provider")] string Provider,
    [property: JsonPropertyName("model")] string Model,
    [property: JsonPropertyName("api_url")] string ApiUrl,
    [property: JsonPropertyName("api_key")] string ApiKey,
    [property: JsonPropertyName("fallback_local")] bool FallbackLocal,
    [property: JsonPropertyName("local_model")] string LocalModel,
    [property: JsonPropertyName("local_url")] string LocalUrl,
    [property: JsonPropertyName("request_template")] string RequestTemplate,
    [property: JsonPropertyName("response_path")] string ResponsePath,
    [property: JsonPropertyName("extra_headers")] string ExtraHeaders,
    [property: JsonPropertyName("active")] bool Active,
    [property: JsonPropertyName("created_at")] string CreatedAt,
    [property: JsonPropertyName("updated_at")] string UpdatedAt)
{
    public ModelProfileInput ToInput() => new()
    {
        Name = Name, Kind = Kind, Role = Role, Provider = Provider, Model = Model,
        ApiUrl = ApiUrl, ApiKey = ApiKey, FallbackLocal = FallbackLocal,
        LocalModel = LocalModel, LocalUrl = LocalUrl, RequestTemplate = RequestTemplate,
        ResponsePath = ResponsePath, ExtraHeaders = ExtraHeaders,
    };
}

public sealed record ModelProfilesResponse(
    [property: JsonPropertyName("items")] IReadOnlyList<ModelProfile> Items,
    [property: JsonPropertyName("restart_required")] bool RestartRequired);
