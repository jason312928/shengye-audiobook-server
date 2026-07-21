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
const voicesLoading = ref(true);
const voicesError = ref<string | null>(null);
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

async function loadVoices() {
  voicesLoading.value = true;
  voicesError.value = null;
  try {
    voices.value = await api.voices();
    if (!voices.value.presets.some((voice) => voice.id === options.value.speaker)) {
      options.value.speaker = voices.value.presets[0]?.id || "";
    }
  } catch (e) {
    voicesError.value = e instanceof Error ? e.message : "声音列表加载失败";
  } finally {
    voicesLoading.value = false;
  }
}

onMounted(async () => {
  await loadVoices();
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
    // Chapter inclusion is owned by the bookshelf editor. Omitting
    // chapters_json makes the backend use that single saved selection.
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
      <h1 class="text-2xl font-bold tracking-tight">确认生成配置</h1>
      <p class="text-sm text-base-content/60">章节范围已从书架带入，这里只需选择声音与输出参数。</p>
    </header>

    <div class="create-layout grid grid-cols-1 lg:grid-cols-[1fr_340px] gap-6 items-start">
      <!-- ═══ Left: Saved generation scope ═══ -->
      <div class="card create-panel generation-scope overflow-hidden bg-base-100 border border-base-300 shadow-sm">
        <div class="card-body p-0">
          <div class="flex items-center justify-between gap-4 px-5 py-4 border-b border-base-300">
            <div>
              <div class="flex items-center gap-2">
                <span class="grid size-8 place-items-center rounded-full bg-primary/10 text-primary"><Icon name="check" :size="16" /></span>
                <div>
                  <h2 class="card-title text-base">生成范围已确认</h2>
                  <p class="text-xs text-base-content/50 mt-0.5">来自书架中保存的章节选择</p>
                </div>
              </div>
            </div>
            <button class="btn btn-ghost btn-sm" type="button" @click="router.push({ name: 'editBook', params: { id: props.bookId } })">修改章节</button>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 p-4 max-h-[calc(100vh-20rem)] overflow-y-auto">
            <div
              v-for="(chapter, index) in includedChapters"
              :key="chapter.position"
              class="generation-chapter flex items-center gap-3 rounded-xl border border-base-300 bg-base-200/35 px-3 py-3"
            >
              <span class="grid size-7 shrink-0 place-items-center rounded-lg bg-base-100 text-[11px] font-mono text-base-content/50">{{ index + 1 }}</span>
              <div class="min-w-0 flex-1">
                <strong class="block truncate text-sm">{{ chapter.title || `章节 ${chapter.position + 1}` }}</strong>
                <span class="text-[11px] text-base-content/45">{{ chapter.text.length.toLocaleString() }} 字</span>
              </div>
              <Icon name="check" :size="14" class="shrink-0 text-success" />
            </div>
          </div>

          <div class="flex items-center justify-between px-5 py-3 border-t border-base-300 bg-base-200/50 rounded-b-box">
            <span class="text-sm text-base-content/60">
              将生成 <strong class="font-semibold text-base-content">{{ includedChapters.length }}</strong> 章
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

            <div class="join voice-mode-switch w-full" role="tablist" aria-label="声音来源">
              <button :class="['btn btn-sm join-item flex-1', { 'btn-active btn-primary': options.voice_mode === 'preset' }]" type="button" role="tab" :aria-selected="options.voice_mode === 'preset'" @click="options.voice_mode = 'preset'">预设</button>
              <button :class="['btn btn-sm join-item flex-1', { 'btn-active btn-primary': options.voice_mode === 'design' }]" type="button" role="tab" :aria-selected="options.voice_mode === 'design'" @click="options.voice_mode = 'design'">描述</button>
              <button :class="['btn btn-sm join-item flex-1', { 'btn-active btn-primary': options.voice_mode === 'clone' }]" type="button" role="tab" :aria-selected="options.voice_mode === 'clone'" @click="options.voice_mode = 'clone'">克隆</button>
            </div>

            <div v-if="voicesLoading" class="flex items-center gap-2 py-4 text-xs text-base-content/50">
              <span class="loading loading-spinner loading-xs"></span>正在加载声音…
            </div>
            <div v-else-if="voicesError" role="alert" class="alert alert-error alert-soft py-2 text-xs">
              <span class="min-w-0 flex-1">{{ voicesError }}</span>
              <button type="button" class="btn btn-ghost btn-xs" @click="loadVoices">重试</button>
            </div>

            <!-- Presets -->
            <div v-else-if="options.voice_mode === 'preset'" class="flex flex-col gap-1 max-h-52 overflow-y-auto -mx-1 px-1" role="radiogroup" aria-label="预设声音">
              <button
                v-for="voice in voices?.presets"
                :key="voice.id"
                type="button"
                role="radio"
                :aria-checked="options.speaker === voice.id"
                :class="['btn btn-ghost h-auto min-h-0 justify-start gap-2 px-3 py-2 text-left', { 'btn-active bg-base-200 border-primary': options.speaker === voice.id }]"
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
                <Icon v-if="options.speaker === voice.id" name="check" :size="14" class="shrink-0 text-primary" />
              </button>
              <div v-if="!voices?.presets.length" class="py-4 text-center text-xs text-base-content/50">暂无可用预设声音</div>
            </div>

            <!-- Design -->
            <label v-else-if="options.voice_mode === 'design'" class="form-control">
              <div class="label"><span class="label-text text-xs">声音描述</span></div>
              <textarea v-model="options.voice_design" class="textarea textarea-bordered textarea-xs glass-field" rows="3" maxlength="500" placeholder="沉稳温暖的女声，语速自然…"></textarea>
            </label>

            <!-- Clone -->
            <div v-else class="flex flex-col gap-1" role="radiogroup" aria-label="克隆声音">
              <button
                v-for="voice in voices?.custom"
                :key="voice.id"
                type="button"
                role="radio"
                :aria-checked="options.voice_id === voice.id"
                :class="['btn btn-ghost h-auto min-h-0 justify-start px-3 py-2 text-left', { 'btn-active bg-base-200 border-primary': options.voice_id === voice.id }]"
                @click="options.voice_id = voice.id"
              >
                <Icon name="voice" :size="14" />
                <span class="min-w-0 flex-1 truncate">{{ voice.name }}</span>
                <Icon v-if="options.voice_id === voice.id" name="check" :size="14" class="shrink-0 text-primary" />
              </button>
              <p v-if="!voices?.custom.length" class="py-3 text-center text-xs text-base-content/50">暂无克隆声音，请先到声音管理添加</p>
            </div>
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

        <p class="text-[11px] text-base-content/40 text-center -mt-2">要调整章节，请返回书籍编辑页修改并保存</p>
      </aside>
    </div>
  </div>
</template>
