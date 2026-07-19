export type JobStatus = "queued" | "running" | "pausing" | "paused" | "cancelling" | "cancelled" | "failed" | "assembling" | "completed";

export interface JobSummary {
  id: string;
  status: JobStatus;
  title: string;
  author: string;
  language: string;
  created_at: string;
  updated_at: string;
  progress: number;
  completed_segments: number;
  total_segments: number;
  current_chapter?: string;
  generated_duration_seconds: number;
  realtime_factor?: number;
  error?: string;
}

export interface GenerationOptions {
  voice_mode: "preset" | "clone" | "design";
  speaker: string;
  voice_id?: string;
  voice_design?: string;
  language: string;
  quality: "fast" | "standard" | "high";
  output_formats: Array<"m4a" | "m4b">;
  bitrate: string;
  segment_target_chars: number;
  segment_max_chars: number;
  pause_sentence_ms: number;
  pause_paragraph_ms: number;
  pause_chapter_ms: number;
  temperature?: number;
  top_p?: number;
  top_k?: number;
  repetition_penalty?: number;
  seed: number;
}

export interface BookPreviewChapter {
  position: number;
  title: string;
  text: string;
  included: boolean;
}

export interface BookPreview {
  title: string;
  author: string;
  language: string;
  chapters: BookPreviewChapter[];
  warnings: string[];
}

export interface Chapter {
  id: string;
  position: number;
  title: string;
  status: string;
  duration_seconds: number;
  total_segments: number;
  completed_segments: number;
}

export interface Output {
  format: string;
  size_bytes: number;
  duration_seconds: number;
  codec: string;
  bitrate?: number;
  sample_rate?: number;
  channels?: number;
  chapter_count: number;
}

export interface EventRow { id: number; level: string; category: string; message: string; created_at: string; }

export interface JobDetail extends JobSummary {
  options: GenerationOptions;
  source_filename: string;
  chapters: Chapter[];
  outputs: Output[];
  recent_events: EventRow[];
  retry_count: number;
  started_at?: string;
  finished_at?: string;
  estimated_remaining_seconds?: number;
}

export interface PresetVoice { id: string; name: string; description: string; native_language: string; }
export interface CustomVoice { id: string; name: string; mode: string; reference_audio_path: string; reference_text?: string; language: string; notes: string; validation_json?: string; created_at: string; }
export interface VoicesResponse { presets: PresetVoice[]; custom: CustomVoice[]; }
export interface HealthComponent { status: "ok" | "loading" | "degraded" | "unavailable"; detail: string; }
export interface HealthResponse { status: string; components: Record<string, HealthComponent>; }

export interface ReviewSegment {
  id: string;
  global_position: number;
  chapter_title: string;
  source_text: string;
  model_text: string;
  status: "failed" | "needs_review" | "accepted";
  error?: string;
  audio_path?: string;
  asr_text?: string;
  similarity?: number;
  attempts: number;
}

export interface ReviewPage {
  items: ReviewSegment[];
  page: number;
  page_size: number;
  pages: number;
  total: number;
  review_total: number;
  accepted_total: number;
}

export interface BookshelfBook {
  id: string;
  title: string;
  author: string;
  language: string;
  description: string;
  source_filename: string;
  source_kind: string;
  cover_path?: string;
  chapter_count: number;
  warnings: string[];
  created_at: string;
}

export interface BookshelfBookDetail extends BookshelfBook {
  file_path: string;
  chapters: BookPreviewChapter[];
  updated_at: string;
}
