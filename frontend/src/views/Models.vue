<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { storeToRefs } from "pinia";
import { useRuntimeSettingsStore } from "../stores/runtimeSettings";
import Icon from "../components/Icon.vue";

const store = useRuntimeSettingsStore();
const {
  draft, configPath, message, saving, visibleFields,
} = storeToRefs(store);

const activeTab = ref<"tts" | "asr">("tts");

// ── Derived field accessors ──
const fieldsByKey = computed(() => {
  const map = new Map<string, (typeof visibleFields.value)[number]>();
  for (const f of visibleFields.value) map.set(f.key, f);
  return map;
});

function fieldVal(key: string): string | number | boolean {
  return draft.value[key] as string | number | boolean;
}

function setField(key: string, value: string | number | boolean) {
  draft.value[key] = value;
}

// ── Backend state ──
const backend = computed(() => String(fieldVal("tts_backend") ?? "local"));
const isLocal = computed(() => backend.value === "local");

// ── Backend card config with static Tailwind classes ──
interface BackendOption {
  id: string;
  label: string;
  desc: string;
  icon: "chip" | "server";
  borderClass: string;
  bgClass: string;
  radioClass: string;
  iconBgClass: string;
  iconTextClass: string;
}
const backendOptions: BackendOption[] = [
  {
    id: "local", label: "本地模型", desc: "使用本地 GPU/CPU 运行 Qwen TTS", icon: "chip",
    borderClass: "border-primary", bgClass: "bg-primary/5", radioClass: "radio-primary",
    iconBgClass: "bg-primary/10", iconTextClass: "text-primary",
  },
  {
    id: "openai", label: "OpenAI 兼容", desc: "连接 OpenAI 兼容 TTS 接口", icon: "server",
    borderClass: "border-secondary", bgClass: "bg-secondary/5", radioClass: "radio-secondary",
    iconBgClass: "bg-secondary/10", iconTextClass: "text-secondary",
  },
  {
    id: "dashscope", label: "阿里百炼 DashScope", desc: "连接阿里云百炼语音服务", icon: "server",
    borderClass: "border-accent", bgClass: "bg-accent/5", radioClass: "radio-accent",
    iconBgClass: "bg-accent/10", iconTextClass: "text-accent",
  },
];

function backendCardClass(opt: BackendOption): string {
  return backend.value === opt.id
    ? `card cursor-pointer border-2 transition-all hover:shadow-md ${opt.borderClass} ${opt.bgClass}`
    : "card cursor-pointer border-2 transition-all hover:shadow-md border-base-300 bg-base-100";
}

// ── Model presets ──
interface ModelPreset {
  id: string;
  name: string;
  size: string;
  description: string;
  tags: string[];
}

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

const asrModels = [
  { id: "tiny", name: "Tiny", size: "39M", description: "最小最快，适合低资源设备", tags: ["轻量"] },
  { id: "base", name: "Base", size: "74M", description: "基础精度，日常使用", tags: ["平衡"] },
  { id: "small", name: "Small", size: "244M", description: "推荐默认，精度与速度平衡", tags: ["推荐"] },
  { id: "medium", name: "Medium", size: "769M", description: "更高精度，需要更多显存", tags: ["高精度"] },
  { id: "large-v3", name: "Large-v3", size: "1.5B", description: "最高精度，需要 GPU", tags: ["最高精度"] },
];

// ── Dirty tracking ──
const { dirtyKeys } = storeToRefs(store);

function isDirtyKey(key: string): boolean {
  return dirtyKeys.value.has(key);
}

// ── Actions ──
async function onSave() {
  await store.save();
}
function onReset() {
  store.reset();
}

// ── Model selection helpers ──
function selectPresetModel(modelId: string) { setField("tts_model_preset", modelId); }
function selectCloneModel(modelId: string) { setField("tts_model_clone", modelId); }
function selectDesignModel(modelId: string) { setField("tts_model_design", modelId); }
function selectAsrModel(modelId: string) { setField("asr_model", modelId); }
function selectAsrModelMedium(modelId: string) { setField("asr_model_medium", modelId); }

onMounted(() => { void store.refresh(); store.startPolling(60000); });
onBeforeUnmount(() => { store.stopPolling(); });
</script>

<template>
  <div class="page flex flex-col gap-8 pb-12">

    <!-- ═══ Header ═══ -->
    <header class="flex items-start justify-between gap-6 flex-wrap">
      <div>
        <h1 class="text-3xl font-bold tracking-tight">模型选择</h1>
        <p class="mt-2 text-sm text-base-content/60">
          选择 TTS 合成后端和 ASR 复核模型，配置后保存生效。
          <span v-if="configPath" class="ml-2 badge badge-ghost badge-xs font-mono">{{ configPath }}</span>
        </p>
      </div>
      <div class="flex gap-3">
        <button class="btn btn-outline btn-sm" :disabled="dirtyKeys.size === 0 || saving" @click="onReset">
          <Icon name="chevron" :size="14" class="rotate-180" /> 放弃修改
        </button>
        <button class="btn btn-primary btn-sm gap-2" :disabled="dirtyKeys.size === 0 || saving" @click="onSave">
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
    <div role="tablist" class="tabs tabs-bordered tabs-lg">
      <a
        role="tab"
        :class="['tab', { 'tab-active': activeTab === 'tts' }]"
        @click="activeTab = 'tts'"
      >
        <Icon name="voice" :size="18" />&nbsp;TTS 语音合成
      </a>
      <a
        role="tab"
        :class="['tab', { 'tab-active': activeTab === 'asr' }]"
        @click="activeTab = 'asr'"
      >
        <Icon name="wave" :size="18" />&nbsp;ASR 语音复核
      </a>
    </div>

    <!-- ════════════════════════════════════════════
         TTS Tab
         ════════════════════════════════════════════ -->
    <div v-show="activeTab === 'tts'" class="flex flex-col gap-10">

      <!-- ── Backend Selector ── -->
      <section>
        <h2 class="text-lg font-semibold mb-4">TTS 后端</h2>
        <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
          <label
            v-for="opt in backendOptions"
            :key="opt.id"
            :class="backendCardClass(opt)"
          >
            <div class="card-body p-5 gap-3">
              <div class="flex items-center gap-3">
                <input
                  type="radio"
                  name="tts_backend"
                  :value="opt.id"
                  :checked="backend === opt.id"
                  :class="['radio', opt.radioClass]"
                  @change="setField('tts_backend', opt.id)"
                />
                <div :class="['grid size-10 place-items-center rounded-full', opt.iconBgClass, opt.iconTextClass]">
                  <Icon :name="opt.icon" :size="19" />
                </div>
                <div>
                  <strong class="text-sm block">{{ opt.label }}</strong>
                  <span class="text-xs text-base-content/50">{{ opt.desc }}</span>
                </div>
              </div>
              <div v-if="isDirtyKey('tts_backend')" class="badge badge-warning badge-xs gap-1 self-end">
                <Icon name="activity" :size="10" /> 已修改
              </div>
            </div>
          </label>
        </div>
      </section>

      <!-- ── Local: Model Cards ── -->
      <section v-if="isLocal">
        <h2 class="text-lg font-semibold mb-5">本地模型</h2>

        <!-- Preset Voice Model -->
        <div class="card bg-base-100 border border-base-300 shadow-sm mb-8">
          <div class="card-body gap-5 p-6">
            <div class="flex items-center gap-2">
              <div class="grid size-8 place-items-center rounded-full bg-primary/10 text-primary">
                <Icon name="voice" :size="16" />
              </div>
              <h3 class="card-title text-base">预设声音模型</h3>
              <span v-if="isDirtyKey('tts_model_preset')" class="badge badge-warning badge-xs">已修改</span>
            </div>
            <p class="text-xs text-base-content/50">用于预设声音合成，支持零样本声音克隆</p>
            <div class="flex flex-wrap gap-3">
              <button
                v-for="m in presetModels"
                :key="m.id"
                :class="['btn btn-sm', fieldVal('tts_model_preset') === m.id ? 'btn-primary' : 'btn-outline']"
                @click="selectPresetModel(m.id)"
              >
                {{ m.name }} <span class="badge badge-xs">{{ m.size }}</span>
              </button>
            </div>
            <div class="divider my-1"></div>
            <label class="form-control w-full max-w-lg">
              <span class="label-text text-xs font-medium text-base-content/70 mb-1.5">自定义 HuggingFace 模型 ID</span>
              <input
                :value="fieldVal('tts_model_preset')"
                type="text"
                class="input input-bordered input-sm font-mono text-xs"
                @input="setField('tts_model_preset', ($event.target as HTMLInputElement).value)"
              />
              <div class="label">
                <span class="label-text-alt text-base-content/40">输入 HuggingFace 仓库路径，如 <code class="text-[11px]">org/model-name</code></span>
              </div>
            </label>
          </div>
        </div>

        <!-- Clone Voice Model -->
        <div class="card bg-base-100 border border-base-300 shadow-sm mb-8">
          <div class="card-body gap-5 p-6">
            <div class="flex items-center gap-2">
              <div class="grid size-8 place-items-center rounded-full bg-secondary/10 text-secondary">
                <Icon name="wave" :size="16" />
              </div>
              <h3 class="card-title text-base">声音克隆模型</h3>
              <span v-if="isDirtyKey('tts_model_clone')" class="badge badge-warning badge-xs">已修改</span>
            </div>
            <p class="text-xs text-base-content/50">用于声音克隆，上传参考音频即可复制音色</p>
            <div class="flex flex-wrap gap-3">
              <button
                v-for="m in cloneModels"
                :key="m.id"
                :class="['btn btn-sm', fieldVal('tts_model_clone') === m.id ? 'btn-secondary' : 'btn-outline']"
                @click="selectCloneModel(m.id)"
              >
                {{ m.name }} <span class="badge badge-xs">{{ m.size }}</span>
              </button>
            </div>
            <div class="divider my-1"></div>
            <label class="form-control w-full max-w-lg">
              <span class="label-text text-xs font-medium text-base-content/70 mb-1.5">自定义 HuggingFace 模型 ID</span>
              <input
                :value="fieldVal('tts_model_clone')"
                type="text"
                class="input input-bordered input-sm font-mono text-xs"
                @input="setField('tts_model_clone', ($event.target as HTMLInputElement).value)"
              />
              <div class="label">
                <span class="label-text-alt text-base-content/40">输入 HuggingFace 仓库路径，如 <code class="text-[11px]">org/model-name</code></span>
              </div>
            </label>
          </div>
        </div>

        <!-- Voice Design Model -->
        <div class="card bg-base-100 border border-base-300 shadow-sm mb-8">
          <div class="card-body gap-5 p-6">
            <div class="flex items-center gap-2">
              <div class="grid size-8 place-items-center rounded-full bg-accent/10 text-accent">
                <Icon name="settings" :size="16" />
              </div>
              <h3 class="card-title text-base">声音设计模型</h3>
              <span v-if="isDirtyKey('tts_model_design')" class="badge badge-warning badge-xs">已修改</span>
            </div>
            <p class="text-xs text-base-content/50">用自然语言描述声音特征，AI 生成对应音色</p>
            <div class="flex flex-wrap gap-3">
              <button
                v-for="m in designModels"
                :key="m.id"
                :class="['btn btn-sm', fieldVal('tts_model_design') === m.id ? 'btn-accent' : 'btn-outline']"
                @click="selectDesignModel(m.id)"
              >
                {{ m.name }} <span class="badge badge-xs">{{ m.size }}</span>
              </button>
            </div>
            <div class="divider my-1"></div>
            <label class="form-control w-full max-w-lg">
              <span class="label-text text-xs font-medium text-base-content/70 mb-1.5">自定义 HuggingFace 模型 ID</span>
              <input
                :value="fieldVal('tts_model_design')"
                type="text"
                class="input input-bordered input-sm font-mono text-xs"
                @input="setField('tts_model_design', ($event.target as HTMLInputElement).value)"
              />
              <div class="label">
                <span class="label-text-alt text-base-content/40">输入 HuggingFace 仓库路径，如 <code class="text-[11px]">org/model-name</code></span>
              </div>
            </label>
          </div>
        </div>

        <!-- Device & Precision -->
        <div class="card bg-base-100 border border-base-300 shadow-sm">
          <div class="card-body gap-6 p-6">
            <h3 class="card-title text-base">
              <Icon name="chip" :size="18" />&nbsp;计算设置
            </h3>
            <div class="grid gap-5 sm:grid-cols-3">
              <!-- Device -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">计算设备</span></div>
                <input
                  :value="fieldVal('tts_device')"
                  type="text"
                  class="input input-bordered w-full font-mono text-sm"
                  placeholder="cuda:0 / cpu"
                  @input="setField('tts_device', ($event.target as HTMLInputElement).value)"
                />
                <div class="label">
                  <span class="label-text-alt text-base-content/50">cuda:0 使用 GPU | cpu 使用 CPU</span>
                </div>
              </label>

              <!-- Dtype -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">计算精度</span></div>
                <select
                  :value="fieldVal('tts_dtype')"
                  class="select select-bordered w-full"
                  @change="setField('tts_dtype', ($event.target as HTMLSelectElement).value)"
                >
                  <option value="float16">float16（推荐）</option>
                  <option value="bfloat16">bfloat16</option>
                  <option value="float32">float32（高精度）</option>
                </select>
                <div class="label">
                  <span class="label-text-alt text-base-content/50">float16 显存更省，float32 更精确</span>
                </div>
              </label>

              <!-- Attention -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">Attention 实现</span></div>
                <select
                  :value="fieldVal('tts_attention')"
                  class="select select-bordered w-full"
                  @change="setField('tts_attention', ($event.target as HTMLSelectElement).value)"
                >
                  <option value="sdpa">sdpa（推荐）</option>
                  <option value="flash_attention_2">flash_attention_2</option>
                  <option value="eager">eager（兼容）</option>
                </select>
                <div class="label">
                  <span class="label-text-alt text-base-content/50">sdpa 通用，flash_attention_2 更快</span>
                </div>
              </label>
            </div>
          </div>
        </div>
      </section>

      <!-- ── Remote: API Config ── -->
      <section v-if="!isLocal && fieldsByKey.has('tts_api_url')">
        <h2 class="text-lg font-semibold mb-5">远程 API 配置</h2>
        <div class="card bg-base-100 border border-base-300 shadow-sm">
          <div class="card-body gap-6 p-6">
            <div class="grid gap-5 sm:grid-cols-2">
              <!-- API URL -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">API 地址</span></div>
                <input
                  :value="fieldVal('tts_api_url')"
                  type="text"
                  class="input input-bordered w-full font-mono text-sm"
                  placeholder="https://api.openai.com/v1"
                  @input="setField('tts_api_url', ($event.target as HTMLInputElement).value)"
                />
                <div class="label">
                  <span class="label-text-alt text-base-content/50">OpenAI 兼容接口的 Base URL</span>
                </div>
              </label>

              <!-- API Model -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">模型名称</span></div>
                <input
                  :value="fieldVal('tts_api_model')"
                  type="text"
                  class="input input-bordered w-full font-mono text-sm"
                  placeholder="tts-1 / gpt-4o-mini-tts"
                  @input="setField('tts_api_model', ($event.target as HTMLInputElement).value)"
                />
                <div class="label">
                  <span class="label-text-alt text-base-content/50">远程 API 使用的 TTS 模型名称</span>
                </div>
              </label>

              <!-- API Timeout -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">请求超时（秒）</span></div>
                <input
                  :value="fieldVal('tts_api_timeout_seconds')"
                  type="number"
                  class="input input-bordered w-full"
                  min="1"
                  max="3600"
                  step="1"
                  @input="setField('tts_api_timeout_seconds', Number(($event.target as HTMLInputElement).value))"
                />
                <div class="label">
                  <span class="label-text-alt text-base-content/50">远程模型响应等待时间</span>
                </div>
              </label>
            </div>

            <!-- API Key hint -->
            <div class="alert alert-info">
              <Icon name="alert" :size="16" />
              <span>
                API Key 通过环境变量 <code class="badge badge-sm">AUDIOBOOK_TTS_API_KEY</code> 设置，
                不在页面中显示。请在启动命令或 .env 文件中配置。
              </span>
            </div>
          </div>
        </div>
      </section>

      <!-- ── Model tips ── -->
      <div class="alert bg-base-200 border border-base-300 text-sm">
        <Icon name="check" :size="16" class="text-success" />
        <div>
          <strong>提示：</strong>
          模型文件较大，首次使用会自动从 HuggingFace 下载到
          <code class="badge badge-ghost badge-xs">model_cache</code> 目录。
          推荐使用 1.7B 模型获得最佳音质，0.6B 模型适合显存有限的设备。
        </div>
      </div>
    </div>

    <!-- ════════════════════════════════════════════
         ASR Tab
         ════════════════════════════════════════════ -->
    <div v-show="activeTab === 'asr'" class="flex flex-col gap-10">

      <!-- ── ASR Enable Toggle ── -->
      <section>
        <div class="card bg-base-100 border border-base-300 shadow-sm">
          <div class="card-body">
            <div class="flex items-center justify-between">
              <div class="flex items-center gap-3">
                <div class="grid size-10 place-items-center rounded-full bg-info/10 text-info">
                  <Icon name="wave" :size="20" />
                </div>
                <div>
                  <h3 class="font-semibold">ASR 语音复核</h3>
                  <p class="text-xs text-base-content/50">生成后自动用语音识别校对，标记质量可疑的段落</p>
                </div>
              </div>
              <input
                type="checkbox"
                class="toggle toggle-info toggle-lg"
                :checked="Boolean(fieldVal('asr_enabled'))"
                @change="setField('asr_enabled', ($event.target as HTMLInputElement).checked)"
              />
            </div>
          </div>
        </div>
      </section>

      <!-- ── ASR Models ── -->
      <section v-if="fieldVal('asr_enabled')">
        <h2 class="text-lg font-semibold mb-4">Whisper 模型选择</h2>

        <!-- Small model (default) -->
        <div class="card bg-base-100 border border-base-300 shadow-sm mb-8">
          <div class="card-body gap-5 p-6">
            <h3 class="card-title text-base">
              <Icon name="chip" :size="18" />&nbsp;小模型（日常复核）
            </h3>
            <p class="text-xs text-base-content/50">用于快速复核，速度优先。建议使用 Small 平衡精度与性能。</p>
            <div class="flex flex-wrap gap-3">
              <button
                v-for="m in asrModels"
                :key="m.id"
                :class="['btn btn-sm gap-2', fieldVal('asr_model') === m.id ? 'btn-info' : 'btn-outline']"
                @click="selectAsrModel(m.id)"
              >
                {{ m.name }}
                <span class="badge badge-xs" :class="fieldVal('asr_model') === m.id ? '' : 'badge-ghost'">{{ m.size }}</span>
                <span v-if="fieldVal('asr_model') === m.id" class="text-[10px] opacity-70">✓</span>
              </button>
            </div>
          </div>
        </div>

        <!-- Medium model (secondary) -->
        <div class="card bg-base-100 border border-base-300 shadow-sm mb-8">
          <div class="card-body gap-5 p-6">
            <h3 class="card-title text-base">
              <Icon name="chip" :size="18" />&nbsp;中模型（精细复核）
            </h3>
            <p class="text-xs text-base-content/50">用于更精细的质量复核，精度更高但更慢。可配置与小模型不同。</p>
            <div class="flex flex-wrap gap-3">
              <button
                v-for="m in asrModels"
                :key="'medium-' + m.id"
                :class="['btn btn-sm gap-2', fieldVal('asr_model_medium') === m.id ? 'btn-info' : 'btn-outline']"
                @click="selectAsrModelMedium(m.id)"
              >
                {{ m.name }}
                <span class="badge badge-xs" :class="fieldVal('asr_model_medium') === m.id ? '' : 'badge-ghost'">{{ m.size }}</span>
                <span v-if="fieldVal('asr_model_medium') === m.id" class="text-[10px] opacity-70">✓</span>
              </button>
            </div>
          </div>
        </div>

        <!-- ASR compute settings -->
        <div class="card bg-base-100 border border-base-300 shadow-sm">
          <div class="card-body gap-6 p-6">
            <h3 class="card-title text-base">
              <Icon name="settings" :size="18" />&nbsp;ASR 计算设置
            </h3>
            <div class="grid gap-5 sm:grid-cols-3">
              <!-- Device -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">计算设备</span></div>
                <select
                  :value="fieldVal('asr_device')"
                  class="select select-bordered w-full"
                  @change="setField('asr_device', ($event.target as HTMLSelectElement).value)"
                >
                  <option value="cpu">CPU</option>
                  <option value="cuda">CUDA (GPU)</option>
                </select>
              </label>

              <!-- Compute type -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">计算类型</span></div>
                <input
                  :value="fieldVal('asr_compute_type')"
                  type="text"
                  class="input input-bordered w-full font-mono text-sm"
                  @input="setField('asr_compute_type', ($event.target as HTMLInputElement).value)"
                />
                <div class="label"><span class="label-text-alt text-base-content/50">int8 / float16 / float32</span></div>
              </label>

              <!-- CPU threads -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">CPU 线程数</span></div>
                <input
                  :value="fieldVal('asr_cpu_threads')"
                  type="number"
                  class="input input-bordered w-full"
                  min="0"
                  max="64"
                  step="1"
                  @input="setField('asr_cpu_threads', Number(($event.target as HTMLInputElement).value))"
                />
              </label>
            </div>

            <div class="divider my-0"></div>

            <div class="grid gap-5 sm:grid-cols-2">
              <!-- Small beam -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">小模型 Beam Size</span></div>
                <input
                  :value="fieldVal('asr_small_beam_size')"
                  type="number"
                  class="input input-bordered w-full"
                  min="1"
                  max="10"
                  step="1"
                  @input="setField('asr_small_beam_size', Number(($event.target as HTMLInputElement).value))"
                />
                <div class="label"><span class="label-text-alt text-base-content/50">beam=1 最快，beam=5 更准</span></div>
              </label>

              <!-- Medium beam -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">中模型 Beam Size</span></div>
                <input
                  :value="fieldVal('asr_medium_beam_size')"
                  type="number"
                  class="input input-bordered w-full"
                  min="1"
                  max="10"
                  step="1"
                  @input="setField('asr_medium_beam_size', Number(($event.target as HTMLInputElement).value))"
                />
              </label>
            </div>

            <div class="divider my-0"></div>

            <div class="grid gap-5 sm:grid-cols-2">
              <!-- Accept similarity -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">接受相似度阈值</span></div>
                <input
                  :value="fieldVal('asr_accept_similarity')"
                  type="number"
                  class="input input-bordered w-full"
                  min="0"
                  max="1"
                  step="0.01"
                  @input="setField('asr_accept_similarity', Number(($event.target as HTMLInputElement).value))"
                />
                <div class="label"><span class="label-text-alt text-base-content/50">高于此值自动接受（默认 0.78）</span></div>
              </label>

              <!-- Short phonetic -->
              <label class="form-control w-full">
                <div class="label"><span class="label-text font-medium">短句语音相似度</span></div>
                <input
                  :value="fieldVal('asr_short_phonetic_similarity')"
                  type="number"
                  class="input input-bordered w-full"
                  min="0"
                  max="1"
                  step="0.01"
                  @input="setField('asr_short_phonetic_similarity', Number(($event.target as HTMLInputElement).value))"
                />
                <div class="label"><span class="label-text-alt text-base-content/50">短句更高的阈值（默认 0.88）</span></div>
              </label>
            </div>
          </div>
        </div>
      </section>

      <!-- ASR disabled state -->
      <div v-else class="flex flex-col items-center justify-center gap-4 py-16 border-2 border-dashed border-base-300 rounded-box">
        <div class="grid size-16 place-items-center rounded-full bg-base-200 text-base-content/25">
          <Icon name="wave" :size="28" />
        </div>
        <span class="text-base-content/40 font-medium">ASR 语音复核已关闭</span>
        <span class="text-xs text-base-content/30">开启后可选择 Whisper 模型进行质量复核</span>
      </div>
    </div>

  </div>
</template>
