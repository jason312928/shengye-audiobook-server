import { defineStore } from "pinia";
import { computed, ref } from "vue";
import { api, type RuntimeField, type RuntimeSettings } from "@/api";

export const useRuntimeSettingsStore = defineStore("runtimeSettings", () => {
  const fields = ref<RuntimeField[]>([]);
  const configPath = ref<string>("");
  const draft = ref<Record<string, RuntimeField["value"]>>({});
  const original = ref<Record<string, RuntimeField["value"]>>({});
  const groups = ref<string[]>([]);
  const loading = ref(false);
  const error = ref<string | null>(null);
  const saving = ref(false);
  const message = ref<{ tone: "ok" | "error"; text: string } | null>(null);
  let pollTimer: number | undefined;

  // Provider/model routing now lives in the database-backed model catalogue.
  // Runtime settings contains only advanced execution parameters, so every
  // returned field is directly visible without backend-dependent filtering.
  const visibleFields = computed(() => fields.value);
  const fieldsByGroup = computed(() => {
    const map = new Map<string, RuntimeField[]>();
    for (const field of visibleFields.value) {
      const list = map.get(field.group) ?? [];
      list.push(field);
      map.set(field.group, list);
    }
    return map;
  });
  // Convenience helpers for pages that only need a single group
  // (e.g. the Models page renders TTS / ASR / 任务与生成 as tabs).
  function fieldsInGroup(group: string): RuntimeField[] {
    return fieldsByGroup.value.get(group) ?? [];
  }
  function dirtyInGroup(group: string): Set<string> {
    const keys = new Set<string>();
    for (const f of fieldsInGroup(group)) {
      if (!equals(draft.value[f.key], original.value[f.key])) keys.add(f.key);
    }
    return keys;
  }
  function errorInGroup(group: string): Map<string, string> {
    const out = new Map<string, string>();
    for (const f of fieldsInGroup(group)) {
      const err = fieldError(f, draft.value[f.key]);
      if (err) out.set(f.key, err);
    }
    return out;
  }

  function applyPayload(payload: RuntimeSettings) {
    fields.value = payload.fields;
    configPath.value = payload.config_path;
    groups.value = payload.groups;
    const nextDraft: Record<string, RuntimeField["value"]> = {};
    const nextOriginal: Record<string, RuntimeField["value"]> = {};
    for (const field of payload.fields) {
      nextOriginal[field.key] = field.value;
      if (field.key in draft.value && !equals(draft.value[field.key], field.value)) {
        nextDraft[field.key] = draft.value[field.key];
      } else {
        nextDraft[field.key] = field.value;
      }
    }
    draft.value = nextDraft;
    original.value = nextOriginal;
  }

  function equals(a: RuntimeField["value"], b: RuntimeField["value"]) { return String(a) === String(b); }

  const dirtyKeys = computed(() => {
    const changed = new Set<string>();
    for (const field of visibleFields.value) {
      if (!equals(draft.value[field.key], original.value[field.key])) changed.add(field.key);
    }
    return changed;
  });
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
    // password / textarea allow empty (e.g. api_key "" → use env var).
    if (field.type === "text" && (raw == null || String(raw).trim() === "")) {
      return `${field.label} 不能为空`;
    }
    return null;
  }
  const fieldErrors = computed(() => {
    const errors = new Map<string, string>();
    for (const field of visibleFields.value) {
      const err = fieldError(field, draft.value[field.key]);
      if (err) errors.set(field.key, err);
    }
    return errors;
  });
  const canSave = computed(() => isDirty.value && fieldErrors.value.size === 0 && !saving.value);

  async function refresh() {
    loading.value = true;
    try {
      applyPayload(await api.runtimeSettings());
      error.value = null;
    } catch (reason) {
      error.value = reason instanceof Error ? reason.message : String(reason);
    } finally {
      loading.value = false;
    }
  }

  function startPolling(intervalMs = 60000) {
    stopPolling();
    pollTimer = window.setInterval(() => { void refresh(); }, intervalMs);
  }
  function stopPolling() {
    if (pollTimer != null) { window.clearInterval(pollTimer); pollTimer = undefined; }
  }

  function reset() {
    const next: Record<string, RuntimeField["value"]> = {};
    for (const field of fields.value) next[field.key] = original.value[field.key] ?? field.value;
    draft.value = next;
    message.value = null;
  }

  async function save() {
    if (!canSave.value) return;
    saving.value = true;
    message.value = null;
    try {
      const values: Record<string, RuntimeField["value"]> = {};
      for (const key of dirtyKeys.value) values[key] = draft.value[key];
      const payload = await api.updateRuntimeSettings(values);
      applyPayload(payload);
      message.value = { tone: "ok", text: `已将 ${Object.keys(values).length} 项运行参数保存到数据库，重启服务后生效。` };
    } catch (reason) {
      message.value = { tone: "error", text: reason instanceof Error ? reason.message : String(reason) };
    } finally {
      saving.value = false;
    }
  }

  return {
    fields, configPath, groups, draft, original, loading, error, saving, message,
    visibleFields, fieldsByGroup, fieldsInGroup, dirtyInGroup, errorInGroup,
    dirtyKeys, fieldErrors, isDirty, canSave,
    refresh, save, reset, startPolling, stopPolling,
  };
});
