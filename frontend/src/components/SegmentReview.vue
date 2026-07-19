<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import type { ReviewSegment } from "../types";

const props = defineProps<{ jobId: string; onResolved: () => Promise<void> }>();
const REVIEW_PAGE_SIZE = 10;
const SPEAKABLE_TEXT = /[\p{L}\p{N}]/u;
const view = ref<"review" | "accepted">("review");
const page = ref(1);
const drafts = ref<Record<string, string>>({});
const busy = ref<string>();
const actionError = ref<string>();
const lastAccepted = ref<ReviewSegment>();
const { data, error: pollingError, refresh } = usePolling(
  () => api.reviewSegments(props.jobId, page.value, REVIEW_PAGE_SIZE, view.value),
  3000,
  [() => props.jobId, page, view],
);
const segments = computed(() => data.value?.items ?? []);
const visible = computed(() => !(data.value && data.value.review_total === 0 && data.value.accepted_total === 0 && !actionError.value && !pollingError.value));

watch(data, (next) => {
  if (!next) return;
  for (const row of next.items) drafts.value[row.id] ??= row.model_text;
  if (next.pages > 0 && page.value > next.pages) page.value = next.pages;
});
function setView(next: "review" | "accepted") { view.value = next; page.value = 1; }
function speakable(segment: ReviewSegment) { return SPEAKABLE_TEXT.test(drafts.value[segment.id] ?? segment.model_text); }
async function resolve(segment: ReviewSegment, action: "accept" | "regenerate" | "reopen") {
  busy.value = segment.id;
  actionError.value = undefined;
  try {
    if (action === "accept") { await api.acceptSegment(segment.id); lastAccepted.value = segment; }
    else if (action === "reopen") { await api.reopenSegment(segment.id); lastAccepted.value = undefined; setView("review"); }
    else await api.regenerateSegment(segment.id, drafts.value[segment.id] ?? segment.model_text);
    await refresh();
    await props.onResolved();
  } catch (reason) { actionError.value = reason instanceof Error ? reason.message : "操作失败"; }
  finally { busy.value = undefined; }
}
</script>

<template>
  <section v-if="visible" class="review-section pb-6" aria-labelledby="review-heading">
    <div class="section-heading mb-4 flex items-center justify-between"><span id="review-heading">异常片段复核</span><small>每 3 秒自动更新</small></div>
    <div class="review-toolbar tabs tabs-box mb-4" role="tablist" aria-label="复核片段分类"><button :class="{ active: view === 'review' }" role="tab" :aria-selected="view === 'review'" @click="setView('review')">待处理 {{ data?.review_total ?? 0 }}</button><button :class="{ active: view === 'accepted' }" role="tab" :aria-selected="view === 'accepted'" @click="setView('accepted')">已人工接受 {{ data?.accepted_total ?? 0 }}</button></div>
    <div v-if="lastAccepted" class="undo-banner alert mb-4 flex items-center justify-between"><span>已接受片段 {{ lastAccepted.global_position + 1 }}</span><button :disabled="busy === lastAccepted.id" @click="resolve(lastAccepted, 'reopen')">撤销并重新处理</button></div>
    <div v-if="actionError || pollingError" class="inline-error alert alert-error mb-4">{{ actionError || pollingError }}</div>
    <div v-if="!segments.length" class="review-empty py-8 text-center text-sm text-gray-500">{{ view === "review" ? "当前没有待处理片段" : "还没有人工接受的片段" }}</div>
    <div class="review-list space-y-4"><article v-for="segment in segments" :key="segment.id" class="review-card card p-4 shadow-sm">
      <header class="mb-3 flex items-center justify-between"><div><strong>片段 {{ segment.global_position + 1 }}</strong><small>{{ segment.chapter_title }} · 已尝试 {{ segment.attempts }} 次</small></div><span class="review-state">{{ segment.status === "accepted" ? "已人工接受" : segment.status === "needs_review" ? "需要复核" : "失败" }}</span></header>
      <p v-if="segment.error" class="review-error mb-3">{{ segment.error }}</p>
      <audio v-if="segment.audio_path" controls preload="none" :src="`/api/segments/${segment.id}/audio`" class="mb-3 w-full"></audio>
      <p v-if="segment.asr_text" class="asr-result mb-3"><span>识别结果</span>{{ segment.asr_text }}{{ segment.similarity != null ? `（相似度 ${Math.round(segment.similarity * 100)}%）` : "" }}</p>
      <div class="source-text mb-3"><span>原始片段</span><p>{{ segment.source_text || "（空白）" }}</p></div>
      <label class="mb-3 block"><span>实际朗读文本（可用同音字修正多音字读法）</span><textarea v-model="drafts[segment.id]" class="textarea" rows="4"></textarea></label>
      <p v-if="!speakable(segment)" class="silence-hint mb-3">此片段将只保留停顿，不调用 TTS 或 Whisper。</p>
      <footer class="flex flex-wrap gap-2"><button v-if="segment.status === 'accepted'" class="secondary-button btn" :disabled="busy === segment.id" @click="resolve(segment, 'reopen')">撤销接受</button><button v-else-if="segment.audio_path" class="secondary-button btn" :disabled="busy === segment.id" @click="resolve(segment, 'accept')">接受当前音频</button><button class="primary-button btn btn-primary" :disabled="busy === segment.id" @click="resolve(segment, 'regenerate')">{{ speakable(segment) ? "修改并重新生成" : "保存为停顿" }}</button></footer>
    </article></div>
    <nav v-if="data && data.pages > 1" class="review-pagination join mt-4 flex items-center justify-center" aria-label="异常片段分页"><button :disabled="page <= 1 || Boolean(busy)" @click="page = Math.max(1, page - 1)">上一页</button><span>第 {{ data.page }} / {{ data.pages }} 页 · 共 {{ data.total }} 个</span><button :disabled="page >= data.pages || Boolean(busy)" @click="page += 1">下一页</button></nav>
  </section>
</template>
