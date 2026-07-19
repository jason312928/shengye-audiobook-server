<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api } from "../api";
import { routeNames } from "../router";
import type { BookPreviewChapter, GenerationOptions, VoicesResponse } from "../types";
import Icon from "../components/Icon.vue";

const router = useRouter();
const input = ref<HTMLInputElement>();
const file = ref<File | null>(null);
const title = ref("");
const author = ref("");
const voices = ref<VoicesResponse | null>(null);
const advanced = ref(false);
const step = ref<"setup" | "editor">("setup");
const chapters = ref<BookPreviewChapter[]>([]);
const warnings = ref<string[]>([]);
const activeChapterIndex = ref(0);
const parsing = ref(false);
const submitting = ref(false);
const error = ref<string | null>(null);
const options = ref<GenerationOptions>({
  voice_mode: "preset", speaker: "Vivian", language: "auto", quality: "standard", output_formats: ["m4a", "m4b"],
  bitrate: "96k", segment_target_chars: 280, segment_max_chars: 420, pause_sentence_ms: 260,
  pause_paragraph_ms: 620, pause_chapter_ms: 1200, seed: 42,
  voice_design: "沉稳、温暖、清晰的成年女声，适合文学有声书叙述，语速自然，情绪克制",
});

const activeVoice = computed(() => {
  if (options.value.voice_mode === "preset") return voices.value?.presets.find((voice) => voice.id === options.value.speaker)?.description;
  if (options.value.voice_mode === "clone") return voices.value?.custom.find((voice) => voice.id === options.value.voice_id)?.name;
  return options.value.voice_design || "用自然语言描述想要的声音";
});
const voiceSelectionReady = computed(() => options.value.voice_mode === "preset"
  || (options.value.voice_mode === "clone" && Boolean(options.value.voice_id))
  || (options.value.voice_mode === "design" && Boolean(options.value.voice_design?.trim())));
const activeChapter = computed(() => chapters.value[activeChapterIndex.value]);
const includedChapters = computed(() => chapters.value.filter((chapter) => chapter.included));
const characterCount = computed(() => includedChapters.value.reduce((total, chapter) => total + chapter.text.length, 0));
const editorReady = computed(() => includedChapters.value.some((chapter) => /[\p{L}\p{N}]/u.test(chapter.text)));

onMounted(() => void api.voices().then((value) => { voices.value = value; }).catch((reason: Error) => { error.value = reason.message; }));

function selectFile(next?: File) {
  if (!next) return;
  if (!/\.(txt|epub)$/i.test(next.name)) { error.value = "请选择 TXT 或 EPUB 文件"; return; }
  file.value = next;
  title.value = next.name.replace(/\.(txt|epub)$/i, "");
  author.value = "";
  chapters.value = [];
  warnings.value = [];
  step.value = "setup";
  error.value = null;
}
function toggleFormat(format: "m4a" | "m4b", checked: boolean) {
  options.value.output_formats = checked
    ? [...options.value.output_formats, format]
    : options.value.output_formats.filter((item) => item !== format);
}
async function openEditor() {
  if (!file.value) { error.value = "请先选择电子书"; return; }
  parsing.value = true;
  error.value = null;
  try {
    const preview = await api.previewBook(file.value);
    chapters.value = preview.chapters;
    warnings.value = preview.warnings;
    title.value = preview.title || title.value;
    author.value = preview.author || author.value;
    if (options.value.language === "auto" && preview.language) options.value.language = preview.language;
    activeChapterIndex.value = 0;
    step.value = "editor";
    window.scrollTo({ top: 0, behavior: "smooth" });
  } catch (reason) { error.value = reason instanceof Error ? reason.message : String(reason); }
  finally { parsing.value = false; }
}
async function submit() {
  if (!file.value || !editorReady.value) { error.value = "请至少保留一个包含正文的章节"; return; }
  submitting.value = true;
  error.value = null;
  try {
    const form = new FormData();
    form.set("file", file.value); form.set("title", title.value); form.set("author", author.value);
    form.set("language", options.value.language); form.set("options_json", JSON.stringify(options.value));
    form.set("chapters_json", JSON.stringify(chapters.value));
    const id = (await api.createJob(form)).id;
    await router.push({ name: routeNames.job, params: { id } });
  } catch (reason) { error.value = reason instanceof Error ? reason.message : String(reason); }
  finally { submitting.value = false; }
}
</script>

<template>
  <div v-if="step === 'setup'" class="page create-page">
    <header class="page-header flex flex-col gap-1">
      <div>
        <h1 class="text-2xl font-bold tracking-tight">新建任务</h1>
        <p class="text-sm text-base-content/60">上传电子书，选择声音和参数，下一步可检查并编辑整本正文。</p>
      </div>
    </header>
    <div class="create-layout grid grid-cols-1 lg:grid-cols-[1fr_280px] gap-6 items-start">
      <section class="form-column card bg-base-100 border border-base-300 shadow-sm flex flex-col gap-6 p-6">
        <button :class="['drop-zone flex flex-col items-center justify-center gap-2 p-8 border-2 border-dashed rounded-xl cursor-pointer transition-colors', { 'has-file': file }]" @click="input?.click()" @dragover.prevent @drop.prevent="selectFile($event.dataTransfer?.files[0])">
          <input ref="input" type="file" accept=".txt,.epub,text/plain,application/epub+zip" hidden @change="selectFile(($event.target as HTMLInputElement).files?.[0])" />
          <span class="drop-icon text-base-content/40"><Icon :name="file ? 'book' : 'upload'" :size="26" /></span>
          <strong class="text-lg font-semibold">{{ file ? file.name : "上传电子书" }}</strong>
          <span class="text-sm text-base-content/50">{{ file ? `${(file.size / 1024 / 1024).toFixed(2)} MB · 点击更换` : "拖放或选择 TXT / EPUB，最大 500 MB" }}</span>
        </button>

        <div class="form-section flex flex-col gap-3">
          <div class="section-heading flex flex-col gap-0.5">
            <span class="text-sm font-semibold uppercase tracking-wider text-base-content/70">书籍信息</span>
            <small class="text-xs text-base-content/50">解析后会读取 EPUB 元数据，仍可在这里覆盖</small>
          </div>
          <div class="field-grid grid grid-cols-2 gap-4">
            <label class="flex flex-col gap-1 text-sm font-medium">
              书名
              <input v-model="title" class="input" placeholder="上传后自动填写" />
            </label>
            <label class="flex flex-col gap-1 text-sm font-medium">
              作者
              <input v-model="author" class="input" placeholder="可选" />
            </label>
          </div>
        </div>

        <div class="form-section flex flex-col gap-3">
          <div class="section-heading flex flex-col gap-0.5">
            <span class="text-sm font-semibold uppercase tracking-wider text-base-content/70">朗读声音</span>
            <small class="text-xs text-base-content/50">{{ activeVoice || "选择官方预设、设计声音或已保存的克隆声音" }}</small>
          </div>
          <div class="segmented join">
            <button :class="{ selected: options.voice_mode === 'preset' }" @click="options.voice_mode = 'preset'">官方预设</button>
            <button :class="{ selected: options.voice_mode === 'design' }" @click="options.voice_mode = 'design'">描述声音</button>
            <button :class="{ selected: options.voice_mode === 'clone' }" @click="options.voice_mode = 'clone'">我的声音</button>
          </div>
          <div v-if="options.voice_mode === 'preset'" class="voice-list flex flex-col gap-1">
            <button v-for="voice in voices?.presets" :key="voice.id" :class="['voice-row flex items-center gap-3 px-3 py-2 rounded-lg transition-colors cursor-pointer', { selected: options.speaker === voice.id }]" @click="options.speaker = voice.id">
              <span class="voice-avatar"><Icon name="voice" :size="16" /></span>
              <span class="flex flex-col min-w-0">
                <strong class="text-sm truncate">{{ voice.name }}</strong>
                <small class="text-xs text-base-content/50 truncate">{{ voice.description }}</small>
              </span>
              <span class="language-code text-xs text-base-content/40 ml-auto flex-shrink-0">{{ voice.native_language.toUpperCase() }}</span>
            </button>
          </div>
          <label v-else-if="options.voice_mode === 'design'" class="flex flex-col gap-1 text-sm font-medium">
            声音描述
            <textarea v-model="options.voice_design" class="textarea" rows="4" maxlength="500" placeholder="例如：沉稳温暖的成年女声，语速自然，适合文学叙述"></textarea>
          </label>
          <select v-else v-model="options.voice_id" class="select" aria-label="已保存声音">
            <option value="">选择已保存声音</option>
            <option v-for="voice in voices?.custom" :key="voice.id" :value="voice.id">{{ voice.name }}</option>
          </select>
        </div>

        <div class="form-section flex flex-col gap-3">
          <div class="section-heading flex flex-col gap-0.5">
            <span class="text-sm font-semibold uppercase tracking-wider text-base-content/70">生成设置</span>
          </div>
          <div class="field-grid three grid grid-cols-3 gap-4">
            <label class="flex flex-col gap-1 text-sm font-medium">
              语言
              <select v-model="options.language" class="select">
                <option value="auto">自动识别</option>
                <option value="zh">中文</option>
                <option value="en">English</option>
                <option value="ja">日本語</option>
              </select>
            </label>
            <label class="flex flex-col gap-1 text-sm font-medium">
              质量模式
              <select v-model="options.quality" class="select">
                <option value="fast">快速</option>
                <option value="standard">标准</option>
                <option value="high">高质量</option>
              </select>
            </label>
            <label class="flex flex-col gap-1 text-sm font-medium">
              AAC 码率
              <select v-model="options.bitrate" class="select">
                <option>64k</option>
                <option>96k</option>
                <option>128k</option>
              </select>
            </label>
          </div>
          <div class="format-toggle flex items-center gap-4">
            <span class="text-sm font-medium">输出格式</span>
            <label v-for="format in (['m4a', 'm4b'] as const)" :key="format" class="flex items-center gap-1.5 text-sm cursor-pointer">
              <input class="checkbox checkbox-primary" type="checkbox" :checked="options.output_formats.includes(format)" @change="toggleFormat(format, ($event.target as HTMLInputElement).checked)" />
              {{ format.toUpperCase() }}
            </label>
          </div>
          <button class="disclosure flex items-center gap-1 text-sm text-base-content/60 hover:text-base-content transition-colors" @click="advanced = !advanced">
            高级参数
            <span :class="{ rotated: advanced }"><Icon name="chevron" :size="16" /></span>
          </button>
          <div v-if="advanced" class="advanced-grid grid grid-cols-2 gap-4 pt-2">
            <label class="flex flex-col gap-1 text-sm font-medium">
              目标片段长度
              <input v-model.number="options.segment_target_chars" class="input" type="number" />
            </label>
            <label class="flex flex-col gap-1 text-sm font-medium">
              最大片段长度
              <input v-model.number="options.segment_max_chars" class="input" type="number" />
            </label>
            <label class="flex flex-col gap-1 text-sm font-medium">
              段落停顿（ms）
              <input v-model.number="options.pause_paragraph_ms" class="input" type="number" />
            </label>
            <label class="flex flex-col gap-1 text-sm font-medium">
              随机种子
              <input v-model.number="options.seed" class="input" type="number" />
            </label>
          </div>
        </div>
        <div v-if="error" class="inline-error alert alert-error flex items-center gap-2 rounded-lg">
          <Icon name="alert" :size="18" />{{ error }}
        </div>
        <button class="primary-button submit btn btn-primary w-full flex items-center justify-center gap-2" :disabled="parsing || !file || !voiceSelectionReady || options.output_formats.length === 0" @click="openEditor">
          {{ parsing ? "正在解析正文…" : "下一步：编辑文案" }}<Icon name="chevron" :size="17" />
        </button>
      </section>
      <aside class="readiness-rail card bg-base-100 border border-base-300 shadow-sm flex flex-col gap-5 p-6">
        <h2 class="text-lg font-semibold">生成流程</h2>
        <div class="rail-row flex items-center gap-3 px-3 py-2 rounded-lg">
          <span class="text-xs text-base-content/40 font-mono w-5">1</span>
          <strong class="text-sm font-medium text-base-content/60">选择书籍与声音</strong>
        </div>
        <div class="rail-row active flex items-center gap-3 px-3 py-2 rounded-lg">
          <span class="text-xs text-base-content/40 font-mono w-5">2</span>
          <strong class="text-sm font-medium text-base-content/60">检查并编辑正文</strong>
        </div>
        <div class="rail-row flex items-center gap-3 px-3 py-2 rounded-lg">
          <span class="text-xs text-base-content/40 font-mono w-5">3</span>
          <strong class="text-sm font-medium text-base-content/60">后台生成音频</strong>
        </div>
        <p class="text-xs text-base-content/50 leading-relaxed pt-1 border-t border-base-300">编辑只会改变实际用于朗读和分段的文案，上传的原始文件仍会保留，方便后续追溯。</p>
      </aside>
    </div>
  </div>

  <div v-else class="page editor-page">
    <header class="page-header editor-page-header flex flex-col md:flex-row md:justify-between md:items-start gap-4">
      <div class="flex flex-col gap-1">
        <button class="back-link flex items-center gap-1 text-sm text-base-content/60 hover:text-base-content transition-colors" @click="step = 'setup'">
          <span aria-hidden="true">←</span> 返回生成设置
        </button>
        <h1 class="text-2xl font-bold tracking-tight">编辑朗读文案</h1>
        <p class="text-sm text-base-content/60">逐章检查实际送入语音模型的正文。段落和标点会影响停顿与语气。</p>
      </div>
      <div class="editor-file flex items-center gap-2 text-sm bg-base-200 px-4 py-2 rounded-lg">
        <Icon name="book" :size="18" />
        <span class="flex flex-col min-w-0">
          <strong class="truncate">{{ title }}</strong>
          <small class="text-xs text-base-content/50 truncate">{{ file?.name }}</small>
        </span>
      </div>
    </header>
    <div class="editor-layout grid grid-cols-1 lg:grid-cols-[240px_1fr_280px] gap-6 items-start">
      <aside class="chapter-sidebar card bg-base-100 border border-base-300 shadow-sm flex flex-col p-4 max-h-[calc(100vh-12rem)] overflow-y-auto" aria-label="书籍章节">
        <div class="chapter-sidebar-head flex items-center justify-between mb-3">
          <span class="text-sm font-semibold uppercase tracking-wider text-base-content/70">章节</span>
          <small class="text-xs text-base-content/50">
            {{ includedChapters.length }} / {{ chapters.length }} 已启用
          </small>
        </div>
        <div class="chapter-list flex flex-col gap-1">
          <div v-for="(chapter, index) in chapters" :key="chapter.position" :class="['chapter-item flex items-center gap-2 px-2 py-1.5 rounded-lg transition-colors', { active: activeChapterIndex === index, excluded: !chapter.included }]">
            <button class="flex items-center gap-2 text-left min-w-0 flex-1" @click="activeChapterIndex = index">
              <span class="text-xs text-base-content/40 font-mono w-7 flex-shrink-0">{{ String(index + 1).padStart(2, '0') }}</span>
              <strong class="text-sm truncate flex-1">{{ chapter.title || `章节 ${index + 1}` }}</strong>
              <small class="text-xs text-base-content/40 flex-shrink-0">{{ chapter.text.length.toLocaleString() }} 字</small>
            </button>
            <label class="chapter-toggle flex items-center gap-1 cursor-pointer flex-shrink-0" :title="chapter.included ? '从生成中排除' : '加入生成'">
              <input v-model="chapter.included" type="checkbox" />
              <span class="text-xs">{{ chapter.included ? "朗读" : "跳过" }}</span>
            </label>
          </div>
        </div>
      </aside>

      <section v-if="activeChapter" class="text-editor card bg-base-100 border border-base-300 shadow-sm flex flex-col gap-4 p-6">
        <div class="editor-toolbar flex items-center justify-between gap-4">
          <label class="flex items-center gap-2 flex-1 min-w-0">
            <span class="text-sm font-medium flex-shrink-0">章节标题</span>
            <input v-model="activeChapter.title" class="input flex-1 min-w-0" maxlength="300" />
          </label>
          <span class="text-sm text-base-content/50 flex-shrink-0">{{ activeChapter.text.length.toLocaleString() }} 字</span>
        </div>
        <label class="manuscript-label flex flex-col gap-1.5 flex-1 min-h-0">
          <span class="text-sm font-medium">朗读正文</span>
          <textarea v-model="activeChapter.text" class="manuscript-textarea flex-1 min-h-[400px] resize-none font-mono text-sm leading-relaxed" spellcheck="false" aria-label="朗读正文"></textarea>
        </label>
        <div class="editor-hint flex items-center gap-1.5 text-xs text-base-content/50">
          <Icon name="check" :size="16" />
          <span>修改会在提交时重新规范化并分段；空行保留为段落停顿。</span>
        </div>
      </section>

      <aside class="editor-summary card bg-base-100 border border-base-300 shadow-sm flex flex-col gap-5 p-6">
        <h2 class="text-lg font-semibold">生成前确认</h2>
        <div class="summary-stat flex items-center justify-between py-1">
          <span class="text-sm text-base-content/60">朗读章节</span>
          <strong class="text-sm font-semibold">{{ includedChapters.length }}</strong>
        </div>
        <div class="summary-stat flex items-center justify-between py-1 border-t border-base-200">
          <span class="text-sm text-base-content/60">正文总字数</span>
          <strong class="text-sm font-semibold">{{ characterCount.toLocaleString() }}</strong>
        </div>
        <div class="summary-stat flex items-center justify-between py-1 border-t border-base-200">
          <span class="text-sm text-base-content/60">输出格式</span>
          <strong class="text-sm font-semibold">{{ options.output_formats.map((item) => item.toUpperCase()).join(' + ') }}</strong>
        </div>
        <div v-if="warnings.length" class="preview-warnings flex flex-col gap-1 p-3 rounded-lg bg-warning/10 text-sm">
          <strong class="text-xs font-semibold uppercase tracking-wider">解析提示</strong>
          <p v-for="warning in warnings" :key="warning" class="text-sm">{{ warning }}</p>
        </div>
        <div v-if="error" class="inline-error alert alert-error flex items-center gap-2 rounded-lg">
          <Icon name="alert" :size="18" />{{ error }}
        </div>
        <button class="primary-button btn btn-primary w-full flex items-center justify-center gap-2" :disabled="submitting || !editorReady" @click="submit">
          {{ submitting ? "正在创建任务…" : "确认并开始生成" }}<Icon name="chevron" :size="17" />
        </button>
        <button class="secondary-button btn w-full" :disabled="submitting" @click="step = 'setup'">
          返回修改设置
        </button>
        <p class="submit-note text-xs text-base-content/40 text-center leading-relaxed">
          提交后任务会在服务器后台持续运行，关闭页面不会中断。
        </p>
      </aside>
    </div>
  </div>
</template>
