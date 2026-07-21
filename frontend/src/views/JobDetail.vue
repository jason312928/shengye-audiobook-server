<script setup lang="ts">
import { computed, ref } from "vue";
import { useRouter } from "vue-router";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import { routeNames } from "../router";
import type { JobStatus } from "../types";
import Icon from "../components/Icon.vue";
import SegmentReview from "../components/SegmentReview.vue";
import Status from "../components/Status.vue";

const props = defineProps<{ id: string }>();
const router = useRouter();
function back() { void router.push({ name: routeNames.tasks }); }
const { data: job, error, refresh } = usePolling(() => api.job(props.id), 2000, [() => props.id]);
const busy = ref(false);
const action = computed(() => job.value ? actionFor(job.value.status) : null);
const includedChapters = computed(() => job.value?.chapters.filter((chapter) => chapter.total_segments > 0) ?? []);

function clock(seconds?: number) { if (seconds == null) return "—"; const h = Math.floor(seconds / 3600); const m = Math.floor(seconds % 3600 / 60); const s = Math.floor(seconds % 60); return [h, m, s].map((value) => String(value).padStart(2, "0")).join(":"); }
function size(bytes: number) { return `${(bytes / 1024 / 1024).toFixed(1)} MB`; }
function actionFor(status: JobStatus) { if (status === "running") return "pause"; if (status === "paused") return "resume"; if (status === "failed" || status === "cancelled") return "retry"; return null; }
function modelName(mode: "preset" | "clone" | "design") { return mode === "clone" ? "Qwen3‑TTS Base" : mode === "design" ? "Qwen3‑TTS VoiceDesign" : "Qwen3‑TTS CustomVoice"; }
async function runAction(name: string) { busy.value = true; try { await api.action(props.id, name); await refresh(); } finally { busy.value = false; } }
</script>

<template>
  <div v-if="error" class="page flex flex-col gap-3">
    <button class="text-button back-button flex items-center gap-1 text-sm" @click="back">← 返回任务</button>
    <div class="inline-error alert alert-error rounded-lg">{{ error }}</div>
  </div>
  <div v-else-if="!job" class="page loading-page flex items-center justify-center text-base-content/50">正在读取任务…</div>
  <div v-else class="page detail-page flex flex-col gap-5">
    <button class="back-button flex items-center gap-1 text-sm" @click="back">← 所有任务</button>
    <header class="detail-header flex items-start gap-4 flex-wrap">
      <div class="large-cover flex-shrink-0 w-16 h-16 flex items-center justify-center rounded-xl bg-base-200">
        <Icon name="book" :size="34" />
      </div>
      <div class="detail-title flex flex-col gap-1.5 flex-1 min-w-0">
        <Status :value="job.status" />
        <h1 class="text-2xl font-bold truncate">{{ job.title }}</h1>
        <p class="text-sm text-base-content/50">{{ job.author || job.source_filename }}</p>
      </div>
      <div class="detail-actions flex items-center gap-2 flex-shrink-0">
        <button
          v-if="action"
          class="secondary-button btn glass-action flex items-center gap-1.5"
          :disabled="busy"
          @click="runAction(action)"
        >
          <Icon :name="action === 'pause' ? 'pause' : 'play'" />
          {{ action === "pause" ? "暂停" : action === "resume" ? "继续" : "重试" }}
        </button>
        <button
          v-if="['running', 'queued', 'paused', 'pausing'].includes(job.status)"
          class="btn glass-action glass-danger flex items-center gap-1.5"
          :disabled="busy"
          @click="runAction('cancel')"
        >
          <Icon name="stop" />结束任务
        </button>
      </div>
    </header>
    <section class="progress-hero card bg-base-100 p-5 flex flex-col gap-4">
      <div class="progress-title flex items-center justify-between">
        <span class="text-sm text-base-content/60">整体进度</span>
        <strong class="text-2xl font-bold">{{ Math.round(job.progress * 100) }}%</strong>
      </div>
      <div class="hero-progress progress w-full">
        <i :style="{ width: `${job.progress * 100}%` }" />
      </div>
      <div class="metric-strip grid grid-cols-2 sm:grid-cols-4 gap-3">
        <div class="flex flex-col gap-0.5">
          <span class="text-xs text-base-content/50">片段</span>
          <strong class="text-sm font-semibold">{{ job.completed_segments }} / {{ job.total_segments }}</strong>
        </div>
        <div class="flex flex-col gap-0.5">
          <span class="text-xs text-base-content/50">已生成</span>
          <strong class="text-sm font-semibold">{{ clock(job.generated_duration_seconds) }}</strong>
        </div>
        <div class="flex flex-col gap-0.5">
          <span class="text-xs text-base-content/50">处理速度</span>
          <strong class="text-sm font-semibold">{{ job.realtime_factor ? `${job.realtime_factor.toFixed(2)}x` : "—" }}</strong>
        </div>
        <div class="flex flex-col gap-0.5">
          <span class="text-xs text-base-content/50">预计剩余</span>
          <strong class="text-sm font-semibold">{{ job.estimated_remaining_seconds ? `${clock(job.estimated_remaining_seconds)}（估算）` : "—" }}</strong>
        </div>
      </div>
    </section>
    <div v-if="job.error" class="error-panel alert alert-error flex items-start gap-3 rounded-lg">
      <Icon name="alert" />
      <div>
        <strong>任务需要处理</strong>
        <p>{{ job.error }}</p>
      </div>
    </div>
    <section class="output-section flex flex-col gap-2">
      <div class="section-heading flex flex-col gap-1 mb-2">
        <span class="text-sm font-semibold">生成追溯清单</span>
        <small class="text-xs text-base-content/50">模型、版本、参考音频哈希和全部参数</small>
      </div>
      <a class="output-row flex items-center gap-3 p-3 rounded-lg border border-base-300 hover:bg-base-200 transition-colors no-underline" :href="`/api/jobs/${job.id}/manifest`">
        <span class="output-icon flex-shrink-0 w-9 h-9 flex items-center justify-center rounded-lg bg-base-200">
          <Icon name="download" />
        </span>
        <span class="flex flex-col min-w-0 flex-1">
          <strong class="text-sm font-medium text-base-content">MANIFEST.JSON</strong>
          <small class="text-xs text-base-content/50">可复现参数与严格缓存指纹</small>
        </span>
        <span class="text-xs text-primary font-medium flex-shrink-0">下载</span>
      </a>
    </section>
    <section v-if="job.outputs.length" class="output-section flex flex-col gap-2">
      <div class="section-heading flex flex-col gap-1 mb-2">
        <span class="text-sm font-semibold">生成文件</span>
        <small class="text-xs text-base-content/50">已通过 ffprobe 验证</small>
      </div>
      <a
        v-for="output in job.outputs"
        :key="output.format"
        class="output-row flex items-center gap-3 p-3 rounded-lg border border-base-300 hover:bg-base-200 transition-colors no-underline"
        :href="`/api/jobs/${job.id}/outputs/${output.format}`"
      >
        <span class="output-icon flex-shrink-0 w-9 h-9 flex items-center justify-center rounded-lg bg-base-200">
          <Icon name="download" />
        </span>
        <span class="flex flex-col min-w-0 flex-1">
          <strong class="text-sm font-medium text-base-content">{{ output.format.toUpperCase() }}</strong>
          <small class="text-xs text-base-content/50">{{ output.codec.toUpperCase() }} · {{ size(output.size_bytes) }} · {{ clock(output.duration_seconds) }} · {{ output.chapter_count }} 章</small>
        </span>
        <span class="text-xs text-primary font-medium flex-shrink-0">下载</span>
      </a>
    </section>
    <SegmentReview :job-id="job.id" :on-resolved="refresh" class="mt-1" />
    <div class="detail-grid grid grid-cols-1 lg:grid-cols-3 gap-5 mt-2">
      <section class="lg:col-span-2">
        <div class="section-heading flex flex-col gap-1 mb-2">
          <span class="text-sm font-semibold">章节</span>
          <small class="text-xs text-base-content/50">{{ job.current_chapter ? `当前：${job.current_chapter}` : `${includedChapters.length} 个章节` }}</small>
        </div>
        <div class="chapter-list flex flex-col gap-1">
          <div
            v-for="chapter in includedChapters"
            :key="chapter.id"
            class="chapter-row flex items-center gap-3 p-2 rounded-lg hover:bg-base-200 transition-colors"
          >
            <span class="chapter-number flex-shrink-0 w-7 h-7 flex items-center justify-center rounded bg-base-200 text-xs font-mono font-semibold">
              {{ String(chapter.position + 1).padStart(2, "0") }}
            </span>
            <span class="flex flex-col min-w-0 flex-1">
              <strong class="text-sm font-medium truncate">{{ chapter.title }}</strong>
              <small v-if="chapter.total_segments > 0" class="text-xs text-base-content/50">{{ chapter.completed_segments }} / {{ chapter.total_segments }} 片段</small>
            </span>
            <span v-if="chapter.total_segments > 0" class="chapter-progress progress w-24 flex-shrink-0">
              <i :style="{ width: `${(chapter.total_segments ? chapter.completed_segments / chapter.total_segments : 0) * 100}%` }" />
            </span>
          </div>
        </div>
      </section>
      <aside class="inspector card bg-base-100 p-4 flex flex-col gap-3">
        <div class="section-heading flex flex-col gap-1 mb-1">
          <span class="text-sm font-semibold">运行信息</span>
        </div>
        <dl class="flex flex-col gap-2">
          <div class="flex items-center justify-between gap-2">
            <dt class="text-xs text-base-content/50">模型</dt>
            <dd class="text-sm font-medium text-right truncate max-w-[60%]">{{ modelName(job.options.voice_mode) }}</dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-xs text-base-content/50">质量</dt>
            <dd class="text-sm font-medium text-right truncate max-w-[60%]">{{ job.options.quality }}</dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-xs text-base-content/50">声音</dt>
            <dd class="text-sm font-medium text-right truncate max-w-[60%]">
              {{ job.options.voice_mode === "design" ? job.options.voice_design : job.options.voice_mode === "clone" ? job.options.voice_id : job.options.speaker }}
            </dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-xs text-base-content/50">重试</dt>
            <dd class="text-sm font-medium text-right truncate max-w-[60%]">{{ job.retry_count }}</dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-xs text-base-content/50">开始时间</dt>
            <dd class="text-sm font-medium text-right truncate max-w-[60%]">{{ job.started_at ? new Date(job.started_at).toLocaleString("zh-CN") : "—" }}</dd>
          </div>
        </dl>
      </aside>
    </div>
    <section class="events flex flex-col gap-1 mt-2">
      <div class="section-heading flex flex-col gap-1 mb-2">
        <span class="text-sm font-semibold">运行日志</span>
        <small class="text-xs text-base-content/50">最近 {{ job.recent_events.length }} 条</small>
      </div>
      <div
        v-for="event in job.recent_events.slice(0, 30)"
        :key="event.id"
        :class="`event-row flex items-center gap-3 px-3 py-2 rounded-lg text-sm event-${event.level}`"
      >
        <span class="text-xs text-base-content/40 font-mono flex-shrink-0">{{ new Date(event.created_at).toLocaleTimeString("zh-CN") }}</span>
        <strong class="text-xs font-semibold flex-shrink-0">{{ event.category }}</strong>
        <p class="flex-1 min-w-0 truncate">{{ event.message }}</p>
      </div>
    </section>
  </div>
</template>
