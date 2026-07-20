<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { storeToRefs } from "pinia";
import { useRuntimeSettingsStore } from "../stores/runtimeSettings";
import RuntimeFieldInput from "../components/RuntimeFieldInput.vue";
import Icon from "../components/Icon.vue";

const store = useRuntimeSettingsStore();
const {
  draft, configPath, message, saving,
  dirtyKeys, canSave,
} = storeToRefs(store);
const { fieldsInGroup, dirtyInGroup, errorInGroup } = store;

type TabId = "tts" | "asr" | "task";
const activeTab = ref<TabId>("tts");

// Helper: read a value from the draft by key
function fieldVal(key: string): string | number | boolean {
  return draft.value[key] as string | number | boolean;
}
function setField(key: string, value: string | number | boolean) {
  draft.value[key] = value;
}

// ── Field sets per tab (filtered from store) ──
const ttsFields = computed(() => fieldsInGroup("TTS"));
const asrFields = computed(() => fieldsInGroup("ASR 复核"));
const taskFields = computed(() => fieldsInGroup("任务与生成"));

// Per-tab dirty / error maps so each tab knows whether to highlight itself
const ttsDirty = computed(() => dirtyInGroup("TTS"));
const asrDirty = computed(() => dirtyInGroup("ASR 复核"));
const taskDirty = computed(() => dirtyInGroup("任务与生成"));

const ttsErrors = computed(() => errorInGroup("TTS"));
const asrErrors = computed(() => errorInGroup("ASR 复核"));
const taskErrors = computed(() => errorInGroup("任务与生成"));

// TTS backend modes
const ttsBackend = computed(() => String(fieldVal("tts_backend") ?? "local"));
const asrBackend = computed(() => String(fieldVal("asr_backend") ?? "local"));

const ttsBackendOptions = [
  { id: "local", label: "本地模型", desc: "使用本地 GPU/CPU 运行 Qwen TTS", icon: "chip" as const,
    borderClass: "border-primary", bgClass: "bg-primary/5", iconBgClass: "bg-primary/10", iconTextClass: "text-primary" },
  { id: "online", label: "在线 API", desc: "DashScope / OpenAI / 通用 HTTP 模板", icon: "server" as const,
    borderClass: "border-secondary", bgClass: "bg-secondary/5", iconBgClass: "bg-secondary/10", iconTextClass: "text-secondary" },
  { id: "auto", label: "自动回落", desc: "优先在线，失败时回落本地", icon: "settings" as const,
    borderClass: "border-accent", bgClass: "bg-accent/5", iconBgClass: "bg-accent/10", iconTextClass: "text-accent" },
];

const asrBackendOptions = [
  { id: "local", label: "本地 Whisper", desc: "本机 faster-whisper 推理", icon: "chip" as const,
    borderClass: "border-info", bgClass: "bg-info/5", iconBgClass: "bg-info/10", iconTextClass: "text-info" },
  { id: "online", label: "在线 API", desc: "通用 HTTP 模板（任意第三方）", icon: "server" as const,
    borderClass: "border-secondary", bgClass: "bg-secondary/5", iconBgClass: "bg-secondary/10", iconTextClass: "text-secondary" },
  { id: "auto", label: "自动回落", desc: "优先在线，失败时回落本地", icon: "settings" as const,
    borderClass: "border-accent", bgClass: "bg-accent/5", iconBgClass: "bg-accent/10", iconTextClass: "text-accent" },
];

function ttsBackendCardClass(active: boolean, opt: { borderClass: string; bgClass: string }): string {
  return active
    ? `card cursor-pointer border-2 ${opt.borderClass} ${opt.bgClass} shadow-md`
    : "card cursor-pointer border-2 border-base-300 bg-base-100 hover:border-base-content/20";
}
function asrBackendCardClass(active: boolean, opt: { borderClass: string; bgClass: string }): string {
  return ttsBackendCardClass(active, opt);
}

// ── Model presets (TTS) ──
interface ModelPreset { id: string; name: string; size: string; description: string; tags: string[]; }
const presetModels: ModelPreset[] = [
  { id: "Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice", name: "Qwen3-TTS CustomVoice", size: "1.7B", description: "预设声音，零样本克隆", tags: ["推荐", "中文"] },
  { id: "Qwen/Qwen3-TTS-12Hz-0.6B-CustomVoice", name: "Qwen3-TTS CustomVoice", size: "0.6B", description: "轻量预设声音", tags: ["轻量", "中文"] },
];
const cloneModels: ModelPreset[] = [
  { id: "Qwen/Qwen3-TTS-12Hz-1.7B-Base", name: "Qwen3-TTS Base", size: "1.7B", description: "基础模型，高质量声音克隆", tags: ["推荐", "克隆"] },
  { id: "Qwen/Qwen3-TTS-12Hz-0.6B-Base", name: "Qwen3-TTS Base", size: "0.6B", description: "轻量基础模型", tags: ["轻量", "克隆"] },
];
const designModels: ModelPreset[] = [
  { id: "Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign", name: "Qwen3-TTS VoiceDesign", size: "1.7B", description: "用文字描述创造声音", tags: ["推荐", "设计"] },
];

// ── Whisper models (ASR) ──
const asrModels = [
  { id: "tiny", name: "Tiny", size: "39M", description: "最小最快，适合低资源设备", tags: ["轻量"] },
  { id: "base", name: "Base", size: "74M", description: "基础精度，日常使用", tags: ["平衡"] },
  { id: "small", name: "Small", size: "244M", description: "推荐默认，精度与速度平衡", tags: ["推荐"] },
  { id: "medium", name: "Medium", size: "769M", description: "更高精度，需要更多显存", tags: ["高精度"] },
  { id: "large-v3", name: "Large-v3", size: "1.5B", description: "最高精度，需要 GPU", tags: ["最高精度"] },
];

// Custom keys handled by the model picker cards (rendered separately,
// not via the generic form to avoid double-displaying them).
const ttsPickerKeys = new Set(["tts_model_preset", "tts_model_clone", "tts_model_design", "tts_backend"]);
const asrPickerKeys = new Set(["asr_enabled", "asr_backend", "asr_model", "asr_model_medium"]);

const ttsFormFields = computed(() => ttsFields.value.filter((f) => !ttsPickerKeys.has(f.key)));
const asrFormFields = computed(() => asrFields.value.filter((f) => !asrPickerKeys.has(f.key)));

// Textareas and JSONPath / template strings should span the full grid width
// instead of being squeezed into a 1/2 column.
function isWideField(key: string, type: string): boolean {
  if (type === "textarea") return true;
  if (type === "text" && (key.endsWith("api_response_path") || key.endsWith("api_url"))) return true;
  return false;
}

// ── Actions ──
async function onSave() {
  await store.save();
}
function onReset() {
  store.reset();
}

// ── Tab dirty badges ──
function tabBadgeClass(tab: TabId): string {
  const dirty = tab === "tts" ? ttsDirty.value : tab === "asr" ? asrDirty.value : taskDirty.value;
  return dirty.size > 0 ? "badge badge-warning badge-sm" : "badge badge-ghost badge-sm";
}
function tabDirtyCount(tab: TabId): number {
  return tab === "tts" ? ttsDirty.value.size : tab === "asr" ? asrDirty.value.size : taskDirty.value.size;
}

onMounted(() => { void store.refresh(); store.startPolling(60000); });
onBeforeUnmount(() => { store.stopPolling(); });
</script>

<template>
  <div class="page flex flex-col gap-6 pb-12">

    <!-- ═══ Header ═══ -->
    <header class="flex items-start justify-between gap-6 flex-wrap">
      <div>
        <h1 class="text-3xl font-bold tracking-tight">模型设置</h1>
        <p class="mt-2 text-sm text-base-content/60">
          配置 TTS / ASR 后端、模型、worker 数量、第三方 API 与任务参数。
          <span v-if="configPath" class="ml-2 badge badge-ghost badge-sm font-mono">{{ configPath }}</span>
        </p>
      </div>
      <div class="flex gap-2">
        <button class="btn btn-outline btn-sm" :disabled="dirtyKeys.size === 0 || saving" @click="onReset">
          <Icon name="chevron" :size="14" class="rotate-180" /> 放弃修改
        </button>
        <button class="btn btn-primary btn-sm gap-2" :disabled="!canSave" @click="onSave">
          <Icon name="check" :size="15" />
          {{ saving ? "保存中…" : `保存 ${dirtyKeys.size} 项修改` }}
        </button>
      </div>
    </header>

    <!-- ═══ Save feedback ═══ -->
    <div v-if="message" :class="['alert', message.tone === 'ok' ? 'alert-success' : 'alert-error']">
      <Icon :name="message.tone === 'ok' ? 'check' : 'alert'" :size="16" />
      <span>{{ message.text }}</span>
    </div>

    <!-- ═══ Tab bar ═══ -->
    <div role="tablist" class="tabs tabs-bordered">
      <a
        v-for="tab in (['tts', 'asr', 'task'] as const)"
        :key="tab"
        role="tab"
        :class="['tab gap-2', { 'tab-active': activeTab === tab }]"
        @click="activeTab = tab"
      >
        <Icon :name="tab === 'tts' ? 'voice' : tab === 'asr' ? 'wave' : 'tasks'" :size="16" />
        {{ tab === "tts" ? "TTS 语音合成" : tab === "asr" ? "ASR 语音复核" : "任务与生成" }}
        <span :class="tabBadgeClass(tab)">{{ tabDirtyCount(tab) }}</span>
      </a>
    </div>

    <!-- ════════════════════════════════════════════
         TTS Tab
         ════════════════════════════════════════════ -->
    <section v-show="activeTab === 'tts'" class="flex flex-col gap-6">

      <!-- Backend Selector -->
      <div class="card bg-base-100 border border-base-300">
        <div class="card-body gap-4 p-5">
          <div class="flex items-center gap-2">
            <div class="grid size-8 place-items-center rounded-full bg-primary/10 text-primary">
              <Icon name="voice" :size="16" />
            </div>
            <h2 class="card-title text-base">TTS 后端</h2>
          </div>
          <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
            <label
              v-for="opt in ttsBackendOptions"
              :key="opt.id"
              :class="ttsBackendCardClass(ttsBackend === opt.id, opt)"
            >
              <div class="card-body p-4 gap-3 items-stretch">
                <div class="flex items-center gap-3">
                  <div :class="['grid size-9 place-items-center rounded-full shrink-0', opt.iconBgClass, opt.iconTextClass]">
                    <Icon :name="opt.icon" :size="17" />
                  </div>
                  <div class="min-w-0 flex-1">
                    <strong class="text-sm block leading-tight">{{ opt.label }}</strong>
                    <span class="text-xs text-base-content/50 block mt-0.5">{{ opt.desc }}</span>
                  </div>
                </div>
              </div>
            </label>
          </div>
        </div>
      </div>

      <!-- Local: Model Picker -->
      <div v-if="ttsBackend !== 'online'" class="card bg-base-100 border border-base-300">
        <div class="card-body gap-4 p-5">
          <div class="flex items-center gap-2">
            <div class="grid size-8 place-items-center rounded-full bg-primary/10 text-primary">
              <Icon name="model" :size="16" />
            </div>
            <h2 class="card-title text-base">本地模型</h2>
          </div>
          <p class="text-xs text-base-content/50 -mt-2">所有模型文件首次使用会自动从 HuggingFace 下载到 <code class="badge badge-ghost badge-xs font-mono">model_cache</code> 目录。</p>

          <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
            <!-- Preset Voice Model -->
            <div class="rounded-box border border-base-300 bg-base-200/40 p-4 flex flex-col gap-3">
              <div class="flex items-center gap-2">
                <div class="grid size-7 place-items-center rounded-full bg-primary/10 text-primary">
                  <Icon name="voice" :size="14" />
                </div>
                <h3 class="text-sm font-semibold">预设声音模型</h3>
              </div>
              <p class="text-[11px] text-base-content/50 leading-snug">用于预设声音合成，支持零样本声音克隆</p>
              <div class="flex flex-wrap gap-2">
                <button
                  v-for="m in presetModels"
                  :key="m.id"
                  :class="['btn btn-xs gap-1', fieldVal('tts_model_preset') === m.id ? 'btn-primary' : 'btn-outline']"
                  @click="setField('tts_model_preset', m.id)"
                >
                  {{ m.name }} <span class="badge badge-xs badge-ghost">{{ m.size }}</span>
                </button>
              </div>
              <input
                :value="fieldVal('tts_model_preset')"
                type="text"
                class="input input-bordered input-xs font-mono text-[11px] w-full"
                placeholder="org/model-name"
                @change="setField('tts_model_preset', ($event.target as HTMLInputElement).value)"
              />
            </div>

            <!-- Clone Voice Model -->
            <div class="rounded-box border border-base-300 bg-base-200/40 p-4 flex flex-col gap-3">
              <div class="flex items-center gap-2">
                <div class="grid size-7 place-items-center rounded-full bg-secondary/10 text-secondary">
                  <Icon name="wave" :size="14" />
                </div>
                <h3 class="text-sm font-semibold">声音克隆模型</h3>
              </div>
              <p class="text-[11px] text-base-content/50 leading-snug">用于声音克隆，上传参考音频即可复制音色</p>
              <div class="flex flex-wrap gap-2">
                <button
                  v-for="m in cloneModels"
                  :key="m.id"
                  :class="['btn btn-xs gap-1', fieldVal('tts_model_clone') === m.id ? 'btn-secondary' : 'btn-outline']"
                  @click="setField('tts_model_clone', m.id)"
                >
                  {{ m.name }} <span class="badge badge-xs badge-ghost">{{ m.size }}</span>
                </button>
              </div>
              <input
                :value="fieldVal('tts_model_clone')"
                type="text"
                class="input input-bordered input-xs font-mono text-[11px] w-full"
                placeholder="org/model-name"
                @change="setField('tts_model_clone', ($event.target as HTMLInputElement).value)"
              />
            </div>

            <!-- Voice Design Model -->
            <div class="rounded-box border border-base-300 bg-base-200/40 p-4 flex flex-col gap-3">
              <div class="flex items-center gap-2">
                <div class="grid size-7 place-items-center rounded-full bg-accent/10 text-accent">
                  <Icon name="settings" :size="14" />
                </div>
                <h3 class="text-sm font-semibold">声音设计模型</h3>
              </div>
              <p class="text-[11px] text-base-content/50 leading-snug">用自然语言描述声音特征，AI 生成对应音色</p>
              <div class="flex flex-wrap gap-2">
                <button
                  v-for="m in designModels"
                  :key="m.id"
                  :class="['btn btn-xs gap-1', fieldVal('tts_model_design') === m.id ? 'btn-accent' : 'btn-outline']"
                  @click="setField('tts_model_design', m.id)"
                >
                  {{ m.name }} <span class="badge badge-xs badge-ghost">{{ m.size }}</span>
                </button>
              </div>
              <input
                :value="fieldVal('tts_model_design')"
                type="text"
                class="input input-bordered input-xs font-mono text-[11px] w-full"
                placeholder="org/model-name"
                @change="setField('tts_model_design', ($event.target as HTMLInputElement).value)"
              />
            </div>
          </div>
        </div>
      </div>

      <!-- Generic form: all other TTS fields -->
      <div v-if="ttsFormFields.length" class="card bg-base-100 border border-base-300">
        <div class="card-body gap-4 p-5">
          <div class="flex items-center gap-2">
            <div :class="['grid size-8 place-items-center rounded-full', ttsBackend === 'online' ? 'bg-secondary/10 text-secondary' : ttsBackend === 'auto' ? 'bg-accent/10 text-accent' : 'bg-primary/10 text-primary']">
              <Icon :name="ttsBackend === 'online' ? 'server' : 'chip'" :size="16" />
            </div>
            <h2 class="card-title text-base">
              {{ ttsBackend === "local" ? "本地推理设置" : ttsBackend === "online" ? "在线 API 设置" : "运行时设置" }}
            </h2>
          </div>
          <div class="grid gap-4 md:grid-cols-2">
            <RuntimeFieldInput
              v-for="field in ttsFormFields"
              :key="field.key"
              :field="field"
              :value="fieldVal(field.key)"
              :error="ttsErrors.get(field.key) ?? null"
              :wide="isWideField(field.key, field.type)"
              @change="(v) => setField(field.key, v)"
            />
          </div>
        </div>
      </div>
    </section>

    <!-- ════════════════════════════════════════════
         ASR Tab
         ════════════════════════════════════════════ -->
    <section v-show="activeTab === 'asr'" class="flex flex-col gap-6">

      <!-- ASR Enable Toggle -->
      <div class="card bg-base-100 border border-base-300">
        <div class="card-body p-5">
          <div class="flex items-center justify-between gap-4">
            <div class="flex items-center gap-3 min-w-0">
              <div class="grid size-10 place-items-center rounded-full bg-info/10 text-info shrink-0">
                <Icon name="wave" :size="18" />
              </div>
              <div class="min-w-0">
                <h3 class="font-semibold">ASR 语音复核</h3>
                <p class="text-xs text-base-content/50 mt-0.5">生成后自动用语音识别校对，标记质量可疑的段落</p>
              </div>
            </div>
            <input
              type="checkbox"
              class="toggle toggle-info"
              :checked="Boolean(fieldVal('asr_enabled'))"
              @change="setField('asr_enabled', ($event.target as HTMLInputElement).checked)"
            />
          </div>
        </div>
      </div>

      <div v-if="!fieldVal('asr_enabled')" class="flex flex-col items-center justify-center gap-3 py-12 border-2 border-dashed border-base-300 rounded-box">
        <div class="grid size-14 place-items-center rounded-full bg-base-200 text-base-content/25">
          <Icon name="wave" :size="24" />
        </div>
        <span class="text-sm text-base-content/50 font-medium">ASR 语音复核已关闭</span>
        <span class="text-xs text-base-content/40">开启后可在下方配置 Whisper 模型或第三方 API</span>
      </div>

      <template v-else>
        <!-- ASR Backend Selector -->
        <div class="card bg-base-100 border border-base-300">
          <div class="card-body gap-4 p-5">
            <div class="flex items-center gap-2">
              <div class="grid size-8 place-items-center rounded-full bg-info/10 text-info">
                <Icon name="server" :size="16" />
              </div>
              <h2 class="card-title text-base">ASR 后端</h2>
            </div>
            <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
              <label
                v-for="opt in asrBackendOptions"
                :key="opt.id"
                :class="asrBackendCardClass(asrBackend === opt.id, opt)"
              >
                <div class="card-body p-4 gap-3 items-stretch">
                  <div class="flex items-center gap-3">
                    <div :class="['grid size-9 place-items-center rounded-full shrink-0', opt.iconBgClass, opt.iconTextClass]">
                      <Icon :name="opt.icon" :size="17" />
                    </div>
                    <div class="min-w-0 flex-1">
                      <strong class="text-sm block leading-tight">{{ opt.label }}</strong>
                      <span class="text-xs text-base-content/50 block mt-0.5">{{ opt.desc }}</span>
                    </div>
                  </div>
                </div>
              </label>
            </div>
          </div>
        </div>

        <!-- ASR Local: Model Picker -->
        <div v-if="asrBackend !== 'online'" class="card bg-base-100 border border-base-300">
          <div class="card-body gap-4 p-5">
            <div class="flex items-center gap-2">
              <div class="grid size-8 place-items-center rounded-full bg-info/10 text-info">
                <Icon name="chip" :size="16" />
              </div>
              <h2 class="card-title text-base">Whisper 模型选择</h2>
            </div>
            <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
              <div class="rounded-box border border-base-300 bg-base-200/40 p-4 flex flex-col gap-3">
                <div class="flex items-center gap-2">
                  <div class="grid size-7 place-items-center rounded-full bg-info/10 text-info">
                    <Icon name="chip" :size="14" />
                  </div>
                  <h3 class="text-sm font-semibold">小模型（日常复核）</h3>
                </div>
                <p class="text-[11px] text-base-content/50 leading-snug">用于快速复核，速度优先。建议使用 Small 平衡精度与性能。</p>
                <div class="flex flex-wrap gap-2">
                  <button
                    v-for="m in asrModels"
                    :key="m.id"
                    :class="['btn btn-xs gap-1', fieldVal('asr_model') === m.id ? 'btn-info' : 'btn-outline']"
                    @click="setField('asr_model', m.id)"
                  >
                    {{ m.name }}
                    <span class="badge badge-xs badge-ghost">{{ m.size }}</span>
                  </button>
                </div>
              </div>

              <div class="rounded-box border border-base-300 bg-base-200/40 p-4 flex flex-col gap-3">
                <div class="flex items-center gap-2">
                  <div class="grid size-7 place-items-center rounded-full bg-info/10 text-info">
                    <Icon name="chip" :size="14" />
                  </div>
                  <h3 class="text-sm font-semibold">中模型（精细复核）</h3>
                </div>
                <p class="text-[11px] text-base-content/50 leading-snug">用于更精细的质量复核，精度更高但更慢。可配置与小模型不同。</p>
                <div class="flex flex-wrap gap-2">
                  <button
                    v-for="m in asrModels"
                    :key="'medium-' + m.id"
                    :class="['btn btn-xs gap-1', fieldVal('asr_model_medium') === m.id ? 'btn-info' : 'btn-outline']"
                    @click="setField('asr_model_medium', m.id)"
                  >
                    {{ m.name }}
                    <span class="badge badge-xs badge-ghost">{{ m.size }}</span>
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Generic form: all other ASR fields -->
        <div v-if="asrFormFields.length" class="card bg-base-100 border border-base-300">
          <div class="card-body gap-4 p-5">
            <div class="flex items-center gap-2">
              <div :class="['grid size-8 place-items-center rounded-full', asrBackend === 'online' ? 'bg-secondary/10 text-secondary' : asrBackend === 'auto' ? 'bg-accent/10 text-accent' : 'bg-info/10 text-info']">
                <Icon :name="asrBackend === 'online' ? 'server' : 'chip'" :size="16" />
              </div>
              <h2 class="card-title text-base">
                {{ asrBackend === "local" ? "本地推理设置" : asrBackend === "online" ? "在线 API 设置" : "运行时设置" }}
              </h2>
            </div>
            <div class="grid gap-4 md:grid-cols-2">
              <RuntimeFieldInput
                v-for="field in asrFormFields"
                :key="field.key"
                :field="field"
                :value="fieldVal(field.key)"
                :error="asrErrors.get(field.key) ?? null"
                :wide="isWideField(field.key, field.type)"
                @change="(v) => setField(field.key, v)"
              />
            </div>
          </div>
        </div>
      </template>
    </section>

    <!-- ════════════════════════════════════════════
         Task Tab
         ════════════════════════════════════════════ -->
    <section v-show="activeTab === 'task'" class="flex flex-col gap-6">
      <div>
        <h2 class="text-lg font-semibold">任务与生成</h2>
        <p class="text-sm text-base-content/60 mt-1">这些参数控制任务队列、上传限制、输出编码与响度目标。</p>
      </div>
      <div v-if="taskFields.length" class="card bg-base-100 border border-base-300">
        <div class="card-body gap-4 p-5">
          <div class="grid gap-4 md:grid-cols-2">
            <RuntimeFieldInput
              v-for="field in taskFields"
              :key="field.key"
              :field="field"
              :value="fieldVal(field.key)"
              :error="taskErrors.get(field.key) ?? null"
              :wide="isWideField(field.key, field.type)"
              @change="(v) => setField(field.key, v)"
            />
          </div>
        </div>
      </div>
    </section>

  </div>
</template>
