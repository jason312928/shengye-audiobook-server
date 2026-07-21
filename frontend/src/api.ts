import type { BookPreview, BookshelfBook, BookshelfBookDetail, HealthResponse, JobDetail, JobSummary, ReviewPage, VoicesResponse } from "./types";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, init);
  if (!response.ok) {
    const payload = await response.json().catch(() => ({ detail: response.statusText })) as { detail?: string };
    throw new Error(payload.detail || `请求失败：${response.status}`);
  }
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

export interface RuntimeField {
  key: string;
  label: string;
  group: string;
  type: "int" | "float" | "bool" | "text" | "select" | "password" | "textarea";
  value: number | boolean | string;
  choices: readonly string[] | null;
  minimum: number | null;
  maximum: number | null;
  hint: string | null;
  overridden_by_env: boolean;
}

export interface RuntimeSettings {
  fields: RuntimeField[];
  config_path: string;
  groups: string[];
}

export type ModelKind = "tts" | "asr";
export type ModelProvider = "local" | "dashscope" | "openai" | "generic";

export interface ModelProfile {
  id: string;
  name: string;
  kind: ModelKind;
  role: "preset" | "clone" | "design" | "small" | "medium";
  provider: ModelProvider;
  model: string;
  api_url: string;
  api_key: string;
  fallback_local: boolean;
  local_model: string;
  local_url: string;
  request_template: string;
  response_path: string;
  extra_headers: string;
  active: boolean;
  created_at: string;
  updated_at: string;
}

export type ModelProfileInput = Omit<ModelProfile, "id" | "active" | "created_at" | "updated_at">;

export const api = {
  jobs: () => request<JobSummary[]>("/api/jobs"),
  job: (id: string) => request<JobDetail>(`/api/jobs/${id}`),
  createJob: (form: FormData) => request<JobDetail>("/api/jobs", { method: "POST", body: form }),
  previewBook: (file: File) => {
    const form = new FormData();
    form.set("file", file);
    return request<BookPreview>("/api/books/preview", { method: "POST", body: form });
  },
  action: (id: string, action: string) => request<{ status: string }>(`/api/jobs/${id}/${action}`, { method: "POST" }),
  deleteJob: (id: string) => request<void>(`/api/jobs/${id}`, { method: "DELETE" }),
  reviewSegments: (id: string, page = 1, pageSize = 10, view: "review" | "accepted" = "review") =>
    request<ReviewPage>(`/api/jobs/${id}/segments/review?page=${page}&page_size=${pageSize}&view=${view}`),
  regenerateSegment: (id: string, text: string) => request<{ status: string }>(`/api/segments/${id}/regenerate`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ text }),
  }),
  acceptSegment: (id: string) => request<{ status: string }>(`/api/segments/${id}/accept`, { method: "POST" }),
  reopenSegment: (id: string) => request<{ status: string }>(`/api/segments/${id}/reopen`, { method: "POST" }),
  voices: () => request<VoicesResponse>("/api/voices"),
  createVoice: (form: FormData) => request<unknown>("/api/voices", { method: "POST", body: form }),
  deleteVoice: (id: string) => request<void>(`/api/voices/${id}`, { method: "DELETE" }),
  health: () => request<HealthResponse>("/api/health"),
  settings: () => request<Record<string, unknown>>("/api/settings"),
  runtimeSettings: () => request<RuntimeSettings>("/api/settings/runtime"),
  updateRuntimeSettings: (values: Record<string, number | boolean | string>) =>
    request<RuntimeSettings>("/api/settings/runtime", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ values }),
    }),
  modelProfiles: () => request<{ items: ModelProfile[]; restart_required: boolean }>("/api/models"),
  createModelProfile: (profile: ModelProfileInput) => request<ModelProfile>("/api/models", {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(profile),
  }),
  updateModelProfile: (id: string, profile: ModelProfileInput) => request<ModelProfile>(`/api/models/${id}`, {
    method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(profile),
  }),
  deleteModelProfile: (id: string) => request<void>(`/api/models/${id}`, { method: "DELETE" }),
  applyModelProfile: (id: string) => request<{ restart_required: boolean }>(`/api/models/${id}/apply`, { method: "POST" }),
  // Bookshelf
  bookshelf: () => request<BookshelfBook[]>("/api/bookshelf"),
  bookshelfBook: (id: string) => request<BookshelfBookDetail>(`/api/bookshelf/${id}`),
  addToBookshelf: (form: FormData) => request<BookshelfBook>("/api/bookshelf", { method: "POST", body: form }),
  updateBookshelfBook: (id: string, body: { title?: string; author?: string; language?: string; chapters?: { position: number; title: string; text: string; included: boolean }[] }) =>
    request<BookshelfBookDetail>(`/api/bookshelf/${id}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteBookshelfBook: (id: string) => request<void>(`/api/bookshelf/${id}`, { method: "DELETE" }),
  createJobFromBookshelf: (id: string, form: FormData) => request<JobDetail>(`/api/bookshelf/${id}/create-job`, { method: "POST", body: form }),
};
