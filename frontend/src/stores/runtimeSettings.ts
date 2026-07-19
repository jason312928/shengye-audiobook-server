import { defineStore } from "pinia";
import { computed, ref, watch } from "vue";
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

  const backend = computed(() => String(draft.value.tts_backend ?? "local"));
  const visibleFields = computed(() => {
    const remoteKeys = new Set(["tts_api_url", "tts_api_model", "tts_api_timeout_seconds"]);
    const localKeys = new Set([
      "tts_model_preset", "tts_model_clone", "tts_model_design",
      "tts_device", "tts_dtype", "tts_attention",
    ]);
    const isLocal = backend.value === "local";
    return fields.value.filter((field) => isLocal ? !remoteKeys.has(field.key) : !localKeys.has(field.key));
  });
  const fieldsByGroup = computed(() => {
    const map = new Map<string, RuntimeField[]>();
    for (const field of visibleFields.value) {
      const list = map.get(field.group) ?? [];
      list.push(field);
      map.set(field.group, list);
    }
    return map;
  });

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
      message.value = { tone: "ok", text: `已保存 ${Object.keys(values).length} 项到 ${payload.config_path}，重启服务后生效。` };
    } catch (reason) {
      message.value = { tone: "error", text: reason instanceof Error ? reason.message : String(reason) };
    } finally {
      saving.value = false;
    }
  }

  watch(backend, () => {
    // when switching tts_backend the visible set changes, so the dirty set
    // must be recomputed against the new field list (handled by computed)
  });

  return {
    fields, configPath, groups, draft, original, loading, error, saving, message,
    visibleFields, fieldsByGroup, dirtyKeys, fieldErrors, isDirty, canSave,
    refresh, save, reset, startPolling, stopPolling,
  };
});
