<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { api, type RuntimeField, type RuntimeSettings } from "../api";
import { usePolling } from "../composables/usePolling";
import Icon from "./Icon.vue";

const labels: Record<string, string> = {
  web: "网页服务", database: "数据库", ffmpeg: "FFmpeg", worker: "任务 worker",
  tts_model: "TTS 模型", compute_device: "计算设备", disk: "磁盘空间",
};
const health = usePolling(api.health, 5000);
const initial = usePolling(api.runtimeSettings, 60000);

const draft = ref<Record<string, RuntimeField["value"]>>({});
const saving = ref(false);
const message = ref<{ tone: "ok" | "error"; text: string } | null>(null);
const envFile = ref("");

function syncDraft(payload: RuntimeSettings | null) {
  if (!payload) return;
  envFile.value = payload.env_file;
  const next: Record<string, RuntimeField["value"]> = {};
  for (const field of payload.fields) next[field.key] = field.value;
  // Keep the user's in-progress edits if the polled payload is identical to
  // what they already have, so polling does not erase unsaved changes.
  const existing = draft.value;
  if (existing && Object.keys(existing).length) {
    for (const key of Object.keys(next)) {
      if (key in existing && !valueEquals(existing[key], next[key])) continue;
      next[key] = existing[key] ?? next[key];
    }
  }
  draft.value = next;
}

watch(() => initial.data.value as RuntimeSettings | null, syncDraft, { immediate: true });
onMounted(() => { void initial.refresh(); });

function valueEquals(a: RuntimeField["value"], b: RuntimeField["value"]) {
  return String(a) === String(b);
}

const groups = computed(() => {
  const payload = initial.data.value;
  if (!payload) return [];
  const ordered: string[] = [];
  const seen = new Set<string>();
  for (const field of payload.fields) {
    if (!seen.has(field.group)) { ordered.push(field.group); seen.add(field.group); }
  }
  return ordered;
});

const visibleFields = computed(() => {
  const fields = initial.data.value?.fields ?? [];
  const backend = String(draft.value.tts_backend ?? "local");
  const remoteKeys = new Set(["tts_api_url", "tts_api_model", "tts_api_timeout_seconds"]);
  const localKeys = new Set([
    "tts_model_preset", "tts_model_clone", "tts_model_design",
    "tts_device", "tts_dtype", "tts_attention",
  ]);
  return fields.filter((field) => {
    if (backend === "local") return !remoteKeys.has(field.key);
    return !localKeys.has(field.key);
  });
});

const fieldsByGroup = computed(() => {
  if (!initial.data.value) return new Map<string, RuntimeField[]>();
  const map = new Map<string, RuntimeField[]>();
  for (const field of visibleFields.value) {
    const list = map.get(field.group) ?? [];
    list.push(field);
    map.set(field.group, list);
  }
  return map;
});

const dirtyKeys = computed(() => {
  const payload = initial.data.value;
  if (!payload) return new Set<string>();
  const changed = new Set<string>();
  for (const field of visibleFields.value) {
    if (!valueEquals(draft.value[field.key], field.value)) changed.add(field.key);
  }
  return changed;
});

function choiceLabel(field: RuntimeField, choice: string): string {
  if (field.key !== "tts_backend") return choice;
  return {
    local: "本地 Qwen3-TTS",
    openai: "OpenAI 兼容接口",
    dashscope: "阿里云百炼 DashScope",
  }[choice] ?? choice;
}

const isDirty = computed(() => dirtyKeys.value.size > 0);

function fieldError(field: RuntimeField, raw: RuntimeField["value"]): string | null {
  if (field.type === "int") {
    const n = typeof raw === "number" ? raw : Number(raw);
    if (!Number.isFinite(n) || !Number.isInteger(n)) return `${field.label} 必须是整数`;
    if (field.minimum != null && n < field.minimum) return `${field.label} 不能小于 ${field.minimum}`;
    if (field.maximum != null && n > field.maximum) return `${field.label} 不能大于 ${field.maximum}`;
  }
  if (field.type === "float") {
    const n = typeof raw === "number" ? raw : Number(raw);
    if (!Number.isFinite(n)) return `${field.label} 必须是数字`;
    if (field.minimum != null && n < field.minimum) return `${field.label} 不能小于 ${field.minimum}`;
    if (field.maximum != null && n > field.maximum) return `${field.label} 不能大于 ${field.maximum}`;
  }
  if (field.type === "select" && field.choices) {
    if (!field.choices.includes(String(raw))) return `${field.label} 取值无效`;
  }
  if (field.type === "text" && (raw == null || String(raw).trim() === "")) {
    return `${field.label} 不能为空`;
  }
  return null;
}

const fieldErrors = computed(() => {
  const payload = initial.data.value;
  if (!payload) return new Map<string, string>();
  const errors = new Map<string, string>();
  for (const field of visibleFields.value) {
    const err = fieldError(field, draft.value[field.key]);
    if (err) errors.set(field.key, err);
  }
  return errors;
});

const canSave = computed(() => isDirty.value && fieldErrors.value.size === 0 && !saving.value);

async function save() {
  if (!canSave.value) return;
  saving.value = true;
  message.value = null;
  try {
    const values: Record<string, RuntimeField["value"]> = {};
    for (const key of dirtyKeys.value) values[key] = draft.value[key];
    const payload = await api.updateRuntimeSettings(values);
    message.value = { tone: "ok", text: `已保存 ${Object.keys(values).length} 项到 ${payload.env_file}，重启服务后生效。` };
    syncDraft(payload);
  } catch (reason) {
    message.value = { tone: "error", text: reason instanceof Error ? reason.message : String(reason) };
  } finally {
    saving.value = false;
  }
}

function reset() {
  const payload = initial.data.value;
  if (!payload) return;
  draft.value = Object.fromEntries(payload.fields.map((f) => [f.key, f.value]));
  message.value = null;
}
</script>

<template>
  <div class="page settings-page flex flex-col">
    <header class="page-header flex-wrap">
      <div>
        <h1>设置</h1>
        <p>查看系统健康、编辑运行参数并写入 .env。</p>
      </div>
    </header>
    <section>
      <div class="section-heading">
        <span>系统健康</span>
        <small>每 5 秒更新</small>
      </div>
      <div class="health-list">
        <template v-if="health.data.value">
          <div
            v-for="(component, key) in health.data.value.components"
            :key="key"
            class="health-row hover:bg-white/50 transition-colors"
          >
            <span :class="['health-icon', component.status]">
              <Icon :name="component.status === 'ok' ? 'check' : component.status === 'loading' ? 'activity' : 'alert'" />
            </span>
            <span>
              <strong>{{ labels[key] || key }}</strong>
              <small>{{ component.detail }}</small>
            </span>
            <span :class="['health-state', component.status]" class="self-center">{{ component.status }}</span>
          </div>
        </template>
        <div v-else class="empty-list">正在检查系统…</div>
      </div>
    </section>
    <section>
      <div class="section-heading">
        <span>运行参数</span>
        <small>保存后写入 .env，需重启服务生效</small>
      </div>
      <p v-if="envFile" class="runtime-env">写入位置：<code>{{ envFile }}</code></p>
      <div v-if="!initial.data.value" class="empty-list">正在加载参数…</div>
      <form v-else class="runtime-form" @submit.prevent="save">
        <div v-for="group in groups" :key="group" class="runtime-group">
          <h3 class="runtime-group-title">{{ group }}</h3>
          <div class="runtime-grid">
            <label v-for="field in fieldsByGroup.get(group)" :key="field.key" class="runtime-field">
              <span class="runtime-field-label">
                {{ field.label }}
                <em v-if="dirtyKeys.has(field.key)" class="dirty-dot" aria-label="未保存">●</em>
              </span>
              <select
                v-if="field.type === 'select'"
                v-model="draft[field.key] as string"
                class="input"
              >
                <option v-for="choice in field.choices ?? []" :key="choice" :value="choice">{{ choiceLabel(field, choice) }}</option>
              </select>
              <label v-else-if="field.type === 'bool'" class="runtime-toggle">
                <input type="checkbox" :checked="Boolean(draft[field.key])" @change="draft[field.key] = ($event.target as HTMLInputElement).checked" />
                <span>{{ draft[field.key] ? "开启" : "关闭" }}</span>
              </label>
              <input
                v-else-if="field.type === 'int'"
                v-model.number="draft[field.key] as number"
                type="number"
                step="1"
                class="input"
                :min="field.minimum ?? undefined"
                :max="field.maximum ?? undefined"
              />
              <input
                v-else-if="field.type === 'float'"
                v-model.number="draft[field.key] as number"
                type="number"
                step="0.1"
                class="input"
                :min="field.minimum ?? undefined"
                :max="field.maximum ?? undefined"
              />
              <input
                v-else
                v-model="draft[field.key] as string"
                type="text"
                class="input"
                spellcheck="false"
              />
              <small v-if="field.hint" class="runtime-hint">{{ field.hint }}</small>
              <small v-else-if="field.minimum != null || field.maximum != null" class="runtime-hint">
                范围 {{ field.minimum ?? "−∞" }} – {{ field.maximum ?? "∞" }}
              </small>
              <small v-if="fieldErrors.get(field.key)" class="runtime-error">
                {{ fieldErrors.get(field.key) }}
              </small>
            </label>
          </div>
        </div>
        <div v-if="message" :class="['runtime-message', `runtime-message-${message.tone}`]">
          <Icon :name="message.tone === 'ok' ? 'check' : 'alert'" :size="16" />{{ message.text }}
        </div>
        <div class="runtime-actions">
          <button type="button" class="secondary-button btn" :disabled="!isDirty || saving" @click="reset">
            放弃修改
          </button>
          <button type="submit" class="primary-button btn btn-primary" :disabled="!canSave">
            <Icon name="check" :size="16" />
            {{ saving ? "保存中…" : `保存 ${dirtyKeys.size} 项修改` }}
          </button>
        </div>
      </form>
    </section>
  </div>
</template>
