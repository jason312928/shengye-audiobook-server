<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api } from "../api";
import { routeNames } from "../router";
import type { BookPreviewChapter, BookshelfBookDetail, GenerationOptions, VoicesResponse } from "../types";
import Icon from "../components/Icon.vue";

const props = defineProps<{ bookId: string }>();

const router = useRouter();
const shelfBook = ref<BookshelfBookDetail | null>(null);
const title = ref("");
const author = ref("");
const chapters = ref<BookPreviewChapter[]>([]);
const warnings = ref<string[]>([]);
const voices = ref<VoicesResponse | null>(null);
const loading = ref(true);
const submitting = ref(false);
const error = ref<string | null>(null);
const advanced = ref(false);
const options = ref<GenerationOptions>({
  voice_mode: "preset", speaker: "Vivian", language: "auto", quality: "standard", output_formats: ["m4a", "m4b"],
  bitrate: "96k", segment_target_chars: 280, segment_max_chars: 420, pause_sentence_ms: 260,
  pause_paragraph_ms: 620, pause_chapter_ms: 1200, seed: 42,
  voice_design: "沉稳、温暖、清晰的成年女声，适合文学有声书叙述，语速自然，情绪克制",
});

const activeVoice = computed(() => {
  if (options.value.voice_mode === "preset") return voices.value?.presets.find((v) => v.id === options.value.speaker)?.description;
  if (options.value.voice_mode === "clone") return voices.value?.custom.find((v) => v.id === options.value.voice_id)?.name;
  return options.value.voice_design || "用自然语言描述想要的声音";
});
const voiceReady = computed(() =>
  options.value.voice_mode === "preset"
  || (options.value.voice_mode === "clone" && Boolean(options.value.voice_id))
  || (options.value.voice_mode === "design" && Boolean(options.value.voice_design?.trim()))
);
const includedChapters = computed(() => chapters.value.filter((c) => c.included));
const characterCount = computed(() => includedChapters.value.reduce((t, c) => t + c.text.length, 0));
const canSubmit = computed(() => includedChapters.value.length > 0 && voiceReady.value && !submitting.value);

function selectAll() { for (const c of chapters.value) c.included = true; }
function deselectAll() { for (const c of chapters.value) c.included = false; }
function normalizedLanguage(value?: string) {
  const language = value?.trim().toLowerCase() || "auto";
  if (language.startsWith("zh")) return "zh";
  if (language.startsWith("en")) return "en";
  if (language.startsWith("ja")) return "ja";
  return "auto";
}
function toggleFormat(fmt: "m4a" | "m4b", checked: boolean) {
  options.value.output_formats = checked
    ? [...options.value.output_formats, fmt]
    : options.value.output_formats.filter((f) => f !== fmt);
}

onMounted(async () => {
  try { voices.value = await api.voices(); } catch { /* ok */ }
  try {
    shelfBook.value = await api.bookshelfBook(props.bookId);
    title.value = shelfBook.value.title;
    author.value = shelfBook.value.author;
    chapters.value = shelfBook.value.chapters;
    warnings.value = shelfBook.value.warnings;
    if (options.value.language === "auto") {
      options.value.language = normalizedLanguage(shelfBook.value.language);
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : "加载失败";
  } finally {
    loading.value = false;
  }
});

async function submit() {
  if (includedChapters.value.length === 0) { error.value = "请至少选择一个章节"; return; }
  if (!voiceReady.value) { error.value = "请选择朗读声音"; return; }
  submitting.value = true;
  error.value = null;
  try {
    const form = new FormData();
    form.set("title", title.value);
    form.set("author", author.value);
    form.set("language", options.value.language);
    form.set("options_json", JSON.stringify(options.value));
    form.set("chapters_json", JSON.stringify(chapters.value));
    const job = await api.createJobFromBookshelf(shelfBook.value!.id, form);
    await router.push({ name: routeNames.job, params: { id: job.id } });
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div v-if="loading" class="page flex items-center justify-center py-24 text-sm text-base-content/50">正在加载…</div>

  <div v-else-if="!shelfBook" class="page flex items-center justify-center py-24">
    <div class="flex flex-col items-center gap-3 text-center">
      <Icon name="alert" :size="32" class="text-base-content/30" />
      <strong class="text-base text-base-content/50">{{ error || '书籍不存在' }}</strong>
      <button class="btn btn-ghost btn-sm" @click="router.push({ name: routeNames.bookshelf })">返回书架</button>
    </div>
  </div>

  <div v-else class="page create-page">
    <!-- Header -->
    <header class="page-header flex flex-col gap-2">
      <div class="breadcrumbs text-sm">
        <ul>
          <li><a @click="router.push({ name: routeNames.bookshelf })">书架</a></li>
          <li><a @click="router.push({ name: 'editBook', params: { id: props.bookId } })">{{ title }}</a></li>
          <li>新建任务</li>
        </ul>
      </div>
      <h1 class="text-2xl font-bold tracking-tight">新建任务</h1>
      <p class="text-sm text-base-content/60">选择本次要生成的章节，配置声音与参数后提交。</p>
    </header>

    <div class="create-layout grid grid-cols-1 lg:grid-cols-[1fr_340px] gap-6 items-start">
      <!-- ═══ Left: Chapter selection ═══ -->
      <div class="card create-panel chapter-panel bg-base-100 border border-base-300 shadow-sm">
        <div class="card-body p-0">
          <!-- Header -->
          <div class="flex items-center justify-between gap-3 px-5 py-3 border-b border-base-300">
            <div>
              <h2 class="card-title text-base">选择章节</h2>
              <p class="text-xs text-base-content/50 mt-0.5">未选中的章节留在书架，可下次再生成</p>
            </div>
            <div class="glass-segmented chapter-bulk-actions" role="group" aria-label="章节批量选择">
              <button class="btn btn-sm bulk-action" type="button" @click="selectAll">全选</button>
              <button class="btn btn-sm bulk-action" type="button" @click="deselectAll">全不选</button>
            </div>
          </div>

          <!-- Chapter cards -->
          <div class="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 gap-3 p-4 max-h-[calc(100vh-18rem)] overflow-y-auto">
            <label
              v-for="(chapter, index) in chapters"
              :key="chapter.position"
              :class="['card card-compact chapter-choice border cursor-pointer transition-all', { selected: chapter.included, muted: !chapter.included }]"
            >
              <div class="card-body gap-1 p-3">
                <div class="flex items-start gap-2">
                  <input v-model="chapter.included" type="checkbox" class="checkbox checkbox-sm checkbox-primary mt-0.5 flex-shrink-0" />
                  <div class="flex flex-col min-w-0 gap-0.5">
                    <strong class="text-sm truncate">{{ chapter.title || `章节 ${index + 1}` }}</strong>
                    <span class="text-[11px] text-base-content/50">{{ chapter.text.length.toLocaleString() }} 字</span>
                  </div>
                </div>
                <p class="text-[11px] text-base-content/40 line-clamp-2 leading-relaxed pl-7">{{ chapter.text.slice(0, 100) }}{{ chapter.text.length > 100 ? '…' : '' }}</p>
              </div>
            </label>
          </div>

          <!-- Footer -->
          <div class="flex items-center justify-between px-5 py-3 border-t border-base-300 bg-base-200/50 rounded-b-box">
            <span class="text-sm text-base-content/60">
              已选 <strong class="font-semibold text-base-content">{{ includedChapters.length }}</strong> / {{ chapters.length }} 章
            </span>
            <span class="text-xs text-base-content/50 tabular-nums">{{ characterCount.toLocaleString() }} 字</span>
          </div>
        </div>
      </div>

      <!-- ═══ Right: Settings ═══ -->
      <aside class="flex flex-col gap-4 sticky top-6 max-h-[calc(100vh-6rem)] overflow-y-auto pb-2">

        <!-- Voice card -->
        <div class="card create-panel bg-base-100 border border-base-300 shadow-sm">
          <div class="card-body gap-3 p-5">
            <h3 class="card-title text-base">朗读声音</h3>

            <div class="glass-segmented voice-mode-switch w-full" role="tablist" aria-label="声音来源">
              <button :class="['btn btn-sm flex-1', { selected: options.voice_mode === 'preset' }]" type="button" role="tab" :aria-selected="options.voice_mode === 'preset'" @click="options.voice_mode = 'preset'">预设</button>
              <button :class="['btn btn-sm flex-1', { selected: options.voice_mode === 'design' }]" type="button" role="tab" :aria-selected="options.voice_mode === 'design'" @click="options.voice_mode = 'design'">描述</button>
              <button :class="['btn btn-sm flex-1', { selected: options.voice_mode === 'clone' }]" type="button" role="tab" :aria-selected="options.voice_mode === 'clone'" @click="options.voice_mode = 'clone'">克隆</button>
            </div>

            <!-- Presets -->
            <div v-if="options.voice_mode === 'preset'" class="flex flex-col gap-1 max-h-52 overflow-y-auto -mx-1 px-1">
              <button
                v-for="voice in voices?.presets"
                :key="voice.id"
                :class="['voice-option flex items-center gap-2 px-3 py-2 rounded-lg text-left cursor-pointer', { selected: options.speaker === voice.id }]"
                @click="options.speaker = voice.id"
              >
                <span class="flex-shrink-0 w-7 h-7 flex items-center justify-center rounded-full bg-base-200 text-base-content/60">
                  <Icon name="voice" :size="14" />
                </span>
                <span class="flex flex-col min-w-0">
                  <span class="text-xs font-semibold truncate">{{ voice.name }}</span>
                  <span class="text-[11px] text-base-content/50 truncate">{{ voice.description }}</span>
                </span>
                <span class="badge badge-ghost badge-xs text-[10px] ml-auto flex-shrink-0">{{ voice.native_language.toUpperCase() }}</span>
              </button>
            </div>

            <!-- Design -->
            <label v-else-if="options.voice_mode === 'design'" class="form-control">
              <div class="label"><span class="label-text text-xs">声音描述</span></div>
              <textarea v-model="options.voice_design" class="textarea textarea-bordered textarea-xs glass-field" rows="3" maxlength="500" placeholder="沉稳温暖的女声，语速自然…"></textarea>
            </label>

            <!-- Clone -->
            <label v-else class="form-control">
              <div class="label"><span class="label-text text-xs">已保存声音</span></div>
              <select v-model="options.voice_id" class="select select-bordered select-xs glass-field w-full">
                <option value="">选择已保存声音</option>
                <option v-for="voice in voices?.custom" :key="voice.id" :value="voice.id">{{ voice.name }}</option>
              </select>
            </label>
          </div>
        </div>

        <!-- Output card -->
        <div class="card create-panel bg-base-100 border border-base-300 shadow-sm">
          <div class="card-body gap-3 p-5">
            <h3 class="card-title text-base">输出参数</h3>

            <label class="form-control">
              <div class="label"><span class="label-text text-xs">语言</span></div>
              <select v-model="options.language" class="select select-bordered select-xs glass-field w-full">
                <option value="auto">自动识别</option>
                <option value="zh">中文</option>
                <option value="en">English</option>
                <option value="ja">日本語</option>
              </select>
            </label>

            <label class="form-control">
              <div class="label"><span class="label-text text-xs">质量模式</span></div>
              <select v-model="options.quality" class="select select-bordered select-xs glass-field w-full">
                <option value="fast">快速</option>
                <option value="standard">标准</option>
                <option value="high">高质量</option>
              </select>
            </label>

            <label class="form-control">
              <div class="label"><span class="label-text text-xs">AAC 码率</span></div>
              <select v-model="options.bitrate" class="select select-bordered select-xs glass-field w-full">
                <option>64k</option><option>96k</option><option>128k</option>
              </select>
            </label>

            <div class="form-control">
              <div class="label"><span class="label-text text-xs">输出格式</span></div>
              <div class="flex gap-4">
                <label v-for="fmt in (['m4a', 'm4b'] as const)" :key="fmt" class="flex items-center gap-1.5 cursor-pointer">
                  <input class="checkbox checkbox-xs checkbox-primary" type="checkbox" :checked="options.output_formats.includes(fmt)" @change="toggleFormat(fmt, ($event.target as HTMLInputElement).checked)" />
                  <span class="text-xs">{{ fmt.toUpperCase() }}</span>
                </label>
              </div>
            </div>

            <div tabindex="0" :class="['collapse collapse-arrow glass-disclosure border border-base-300', { 'collapse-open': advanced }]" @click="advanced = !advanced">
              <div class="collapse-title text-xs font-medium py-2 px-3">高级参数</div>
              <div class="collapse-content flex flex-col gap-2 px-3 pb-3 pt-0">
                <label class="form-control">
                  <div class="label"><span class="label-text text-xs">目标片段长度</span></div>
                  <input v-model.number="options.segment_target_chars" class="input input-bordered input-xs glass-field w-full" type="number" />
                </label>
                <label class="form-control">
                  <div class="label"><span class="label-text text-xs">最大片段长度</span></div>
                  <input v-model.number="options.segment_max_chars" class="input input-bordered input-xs glass-field w-full" type="number" />
                </label>
                <label class="form-control">
                  <div class="label"><span class="label-text text-xs">段落停顿（ms）</span></div>
                  <input v-model.number="options.pause_paragraph_ms" class="input input-bordered input-xs glass-field w-full" type="number" />
                </label>
                <label class="form-control">
                  <div class="label"><span class="label-text text-xs">句子停顿（ms）</span></div>
                  <input v-model.number="options.pause_sentence_ms" class="input input-bordered input-xs glass-field w-full" type="number" />
                </label>
                <label class="form-control">
                  <div class="label"><span class="label-text text-xs">随机种子</span></div>
                  <input v-model.number="options.seed" class="input input-bordered input-xs glass-field w-full" type="number" />
                </label>
              </div>
            </div>
          </div>
        </div>

        <!-- Summary card -->
        <div class="card create-panel bg-base-100 border border-base-300 shadow-sm">
          <div class="card-body gap-2 p-5">
            <div class="flex items-center justify-between">
              <span class="text-sm text-base-content/60">本次生成</span>
              <span class="summary-count badge badge-lg font-semibold">{{ includedChapters.length }} 章</span>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-sm text-base-content/60">正文字数</span>
              <span class="text-sm font-semibold tabular-nums">{{ characterCount.toLocaleString() }}</span>
            </div>
          </div>
        </div>

        <!-- Error -->
        <div v-if="error" role="alert" class="alert alert-error text-sm"><Icon name="alert" :size="16" />{{ error }}</div>

        <!-- Submit -->
        <button class="btn glass-action create-submit w-full gap-2" :disabled="!canSubmit" @click="submit">
          <Icon :name="submitting ? 'activity' : 'wave'" :size="17" />
          {{ submitting ? '创建中…' : `开始生成 ${includedChapters.length} 章` }}
        </button>

        <p v-if="chapters.length - includedChapters.length > 0" class="text-[11px] text-base-content/40 text-center -mt-2">
          未选的 {{ chapters.length - includedChapters.length }} 章留在书架，可下次再生成
        </p>
      </aside>
    </div>
  </div>
</template>
