import type { HealthResponse, JobDetail, JobSummary, ReviewPage, VoicesResponse } from "./types";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, init);
  if (!response.ok) {
    const payload = await response.json().catch(() => ({ detail: response.statusText })) as { detail?: string };
    throw new Error(payload.detail || `请求失败：${response.status}`);
  }
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

export const api = {
  jobs: () => request<JobSummary[]>("/api/jobs"),
  job: (id: string) => request<JobDetail>(`/api/jobs/${id}`),
  createJob: (form: FormData) => request<JobDetail>("/api/jobs", { method: "POST", body: form }),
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
};
