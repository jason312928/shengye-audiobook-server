<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { storeToRefs } from "pinia";
import { api, type ModelKind, type ModelProfile, type ModelProfileInput, type ModelProvider } from "../api";
import { useRuntimeSettingsStore } from "../stores/runtimeSettings";
import RuntimeFieldInput from "../components/RuntimeFieldInput.vue";
import Icon from "../components/Icon.vue";

const store = useRuntimeSettingsStore();
const { draft: runtimeDraft, saving: runtimeSaving, canSave, message: runtimeMessage } = storeToRefs(store);

const profiles = ref<ModelProfile[]>([]);
const loading = ref(true);
const busy = ref(false);
const search = ref("");
const kindFilter = ref<"all" | ModelKind>("all");
const editorOpen = ref(false);
const editingID = ref<string | null>(null);
const notice = ref<{ tone: "ok" | "error"; text: string } | null>(null);

const providerMeta: Record<ModelProvider, { label: string; detail: string; className: string }> = {
  local: { label: "本地 inference", detail: "由 Go 指派给 Python 推理服务", className: "badge-primary" },
  dashscope: { label: "DashScope", detail: "阿里百炼兼容接口", className: "badge-secondary" },
  openai: { label: "OpenAI 兼容", detail: "标准 Audio API 或兼容服务", className: "badge-accent" },
  generic: { label: "通用 HTTP", detail: "JSON 模板与 JSONPath 响应", className: "badge-info" },
};

const roleLabels: Record<string, string> = {
  preset: "TTS · 预设声音", clone: "TTS · 声音克隆", design: "TTS · 声音设计",
  small: "ASR · 快速复核", medium: "ASR · 深度复核",
};

function blankProfile(): ModelProfileInput {
  return {
    name: "", kind: "tts", role: "preset", provider: "local", model: "",
    api_url: "", api_key: "", fallback_local: false, local_model: "",
    local_url: "http://127.0.0.1:8791", request_template: "", response_path: "", extra_headers: "",
  };
}

const form = ref<ModelProfileInput>(blankProfile());
const roles = computed(() => form.value.kind === "tts"
  ? [{ id: "preset", label: "预设声音" }, { id: "clone", label: "声音克隆" }, { id: "design", label: "声音设计" }]
  : [{ id: "small", label: "快速复核" }, { id: "medium", label: "深度复核" }]);

watch(() => form.value.kind, (kind) => {
  if (kind === "tts" && !["preset", "clone", "design"].includes(form.value.role)) form.value.role = "preset";
  if (kind === "asr" && !["small", "medium"].includes(form.value.role)) form.value.role = "small";
  if (!editingID.value) form.value.local_url = kind === "tts" ? "http://127.0.0.1:8791" : "http://127.0.0.1:8792";
});

const filteredProfiles = computed(() => {
  const query = search.value.trim().toLowerCase();
  return profiles.value.filter((profile) => {
    if (kindFilter.value !== "all" && profile.kind !== kindFilter.value) return false;
    if (!query) return true;
    return [profile.name, profile.model, profile.provider, roleLabels[profile.role]].some((value) => value.toLowerCase().includes(query));
  });
});

const summary = computed(() => ({
  total: profiles.value.length,
  local: profiles.value.filter((profile) => profile.provider === "local").length,
  online: profiles.value.filter((profile) => profile.provider !== "local").length,
  fallback: profiles.value.filter((profile) => profile.fallback_local).length,
}));

const catalogKeys = new Set([
  "tts_backend", "tts_online_backend", "tts_api_url", "tts_api_key", "tts_api_model",
  "tts_api_request_template", "tts_api_response_path", "tts_api_extra_headers", "tts_local_url",
  "tts_model_preset", "tts_model_clone", "tts_model_design",
  "asr_enabled", "asr_backend", "asr_online_backend", "asr_api_url", "asr_api_key", "asr_api_model",
  "asr_api_request_template", "asr_api_response_path", "asr_api_extra_headers", "asr_local_url",
  "asr_model", "asr_model_medium",
]);
const advancedFields = computed(() => store.visibleFields.filter((field) => !catalogKeys.has(field.key)));

function fieldValue(key: string): string | number | boolean {
  return runtimeDraft.value[key] as string | number | boolean;
}

function setRuntimeField(key: string, value: string | number | boolean) {
  runtimeDraft.value[key] = value;
}

function isActive(profile: ModelProfile): boolean {
  return profile.active;
}

async function loadProfiles() {
  loading.value = true;
  try {
    const result = await api.modelProfiles();
    profiles.value = result.items ?? [];
  } catch (reason) {
    notice.value = { tone: "error", text: reason instanceof Error ? reason.message : String(reason) };
  } finally {
    loading.value = false;
  }
}

function openCreate() {
  editingID.value = null;
  form.value = blankProfile();
  editorOpen.value = true;
}

function openEdit(profile: ModelProfile) {
  editingID.value = profile.id;
  const { id: _id, ...input } = profile;
  form.value = { ...input };
  editorOpen.value = true;
}

async function saveProfile() {
  busy.value = true;
  notice.value = null;
  try {
    if (editingID.value) await api.updateModelProfile(editingID.value, form.value);
    else await api.createModelProfile(form.value);
    editorOpen.value = false;
    notice.value = { tone: "ok", text: editingID.value ? "模型配置已更新。" : "模型已添加到列表。" };
    await loadProfiles();
  } catch (reason) {
    notice.value = { tone: "error", text: reason instanceof Error ? reason.message : String(reason) };
  } finally {
    busy.value = false;
  }
}

async function applyProfile(profile: ModelProfile) {
  busy.value = true;
  notice.value = null;
  try {
    await api.applyModelProfile(profile.id);
    await loadProfiles();
    notice.value = { tone: "ok", text: `已启用「${profile.name}」，重启服务后生效。` };
  } catch (reason) {
    notice.value = { tone: "error", text: reason instanceof Error ? reason.message : String(reason) };
  } finally {
    busy.value = false;
  }
}

async function removeProfile(profile: ModelProfile) {
  if (!window.confirm(`删除模型「${profile.name}」？当前运行配置不会被清除。`)) return;
  busy.value = true;
  try {
    await api.deleteModelProfile(profile.id);
    profiles.value = profiles.value.filter((item) => item.id !== profile.id);
    notice.value = { tone: "ok", text: "模型已从列表删除。" };
  } catch (reason) {
    notice.value = { tone: "error", text: reason instanceof Error ? reason.message : String(reason) };
  } finally {
    busy.value = false;
  }
}

onMounted(async () => {
  await Promise.all([loadProfiles(), store.refresh()]);
  store.startPolling(60000);
});
onBeforeUnmount(() => store.stopPolling());
</script>

<template>
  <div class="page flex flex-col gap-6 pb-14">
    <header class="flex flex-wrap items-start justify-between gap-5">
      <div>
        <div class="mb-2 flex items-center gap-2 text-xs font-semibold uppercase tracking-[0.18em] text-primary">
          <Icon name="model" :size="14" /> Inference catalog
        </div>
        <h1 class="text-3xl font-bold tracking-tight">模型列表</h1>
        <p class="mt-2 max-w-2xl text-sm text-base-content/60">集中管理本地、DashScope、OpenAI 兼容和通用 HTTP 模型，并为在线模型配置本地回落。</p>
      </div>
      <button class="btn btn-primary btn-sm gap-2" @click="openCreate">
        <Icon name="add" :size="16" /> 添加模型
      </button>
    </header>

    <div v-if="notice" :class="['alert text-sm', notice.tone === 'ok' ? 'alert-success' : 'alert-error']">
      <Icon :name="notice.tone === 'ok' ? 'check' : 'alert'" :size="16" />
      <span>{{ notice.text }}</span>
    </div>

    <section class="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <div v-for="item in [
        { label: '全部模型', value: summary.total, icon: 'model' as const },
        { label: '本地推理', value: summary.local, icon: 'chip' as const },
        { label: '在线 API', value: summary.online, icon: 'server' as const },
        { label: '本地回落', value: summary.fallback, icon: 'settings' as const },
      ]" :key="item.label" class="rounded-box border border-base-300 bg-base-100 p-4">
        <div class="flex items-center justify-between text-base-content/50"><span class="text-xs">{{ item.label }}</span><Icon :name="item.icon" :size="15" /></div>
        <div class="mt-2 text-2xl font-bold tabular-nums">{{ item.value }}</div>
      </div>
    </section>

    <section class="card border border-base-300 bg-base-100">
      <div class="card-body gap-4 p-4 md:p-5">
        <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
          <div role="tablist" class="tabs tabs-boxed w-fit">
            <button v-for="option in [{ id: 'all', label: '全部' }, { id: 'tts', label: 'TTS' }, { id: 'asr', label: 'ASR' }]" :key="option.id"
              role="tab" :class="['tab h-8', { 'tab-active': kindFilter === option.id }]" @click="kindFilter = option.id as 'all' | ModelKind">{{ option.label }}</button>
          </div>
          <label class="input input-bordered input-sm flex w-full items-center gap-2 md:w-72">
            <Icon name="settings" :size="14" class="opacity-40" />
            <input v-model="search" class="grow" placeholder="搜索名称、模型 ID 或接入方式" />
          </label>
        </div>

        <div v-if="loading" class="grid min-h-56 place-items-center"><span class="loading loading-spinner loading-md text-primary"></span></div>
        <div v-else-if="filteredProfiles.length === 0" class="grid min-h-56 place-items-center rounded-box border border-dashed border-base-300 text-center">
          <div><Icon name="model" :size="28" class="mx-auto mb-3 opacity-25" /><p class="font-medium">没有匹配的模型</p><p class="mt-1 text-xs text-base-content/50">调整筛选条件，或添加一个新的模型连接。</p></div>
        </div>
        <div v-else class="overflow-x-auto rounded-box border border-base-300">
          <table class="table table-sm">
            <thead><tr><th>模型</th><th>用途</th><th>接入方式</th><th>路由</th><th class="text-right">操作</th></tr></thead>
            <tbody>
              <tr v-for="profile in filteredProfiles" :key="profile.id" class="hover">
                <td class="min-w-64">
                  <div class="flex items-start gap-3">
                    <div :class="['mt-0.5 grid size-9 shrink-0 place-items-center rounded-xl', profile.kind === 'tts' ? 'bg-primary/10 text-primary' : 'bg-info/10 text-info']"><Icon :name="profile.kind === 'tts' ? 'voice' : 'wave'" :size="17" /></div>
                    <div class="min-w-0"><div class="flex items-center gap-2"><strong class="truncate">{{ profile.name }}</strong><span v-if="isActive(profile)" class="badge badge-success badge-xs">当前</span></div><code class="mt-1 block max-w-80 truncate text-[11px] text-base-content/50">{{ profile.model }}</code></div>
                  </div>
                </td>
                <td><span class="badge badge-ghost badge-sm whitespace-nowrap">{{ roleLabels[profile.role] }}</span></td>
                <td><span :class="['badge badge-sm whitespace-nowrap', providerMeta[profile.provider].className]">{{ providerMeta[profile.provider].label }}</span></td>
                <td class="min-w-44 text-xs text-base-content/60">
                  <span v-if="profile.provider === 'local'">直接调用本地 inference</span>
                  <span v-else-if="profile.fallback_local" class="inline-flex items-center gap-1"><span>{{ providerMeta[profile.provider].label }}</span><Icon name="chevron" :size="12" /><span>本地回落</span></span>
                  <span v-else>仅在线 API</span>
                </td>
                <td><div class="flex justify-end gap-1 whitespace-nowrap"><button class="btn btn-ghost btn-xs" @click="openEdit(profile)">编辑</button><button class="btn btn-ghost btn-xs text-error" :disabled="busy || profile.active" :title="profile.active ? '请先启用同用途的其他模型' : ''" @click="removeProfile(profile)">删除</button><button class="btn btn-outline btn-primary btn-xs" :disabled="busy || isActive(profile)" @click="applyProfile(profile)">{{ isActive(profile) ? '已启用' : '启用' }}</button></div></td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <details class="collapse collapse-arrow border border-base-300 bg-base-100">
      <summary class="collapse-title flex items-center gap-2 font-semibold"><Icon name="settings" :size="16" />推理运行参数</summary>
      <div class="collapse-content">
        <p class="mb-4 text-xs text-base-content/50">设备、精度、并发数、超时和质量阈值等高级参数。模型与接入路由请在上方列表管理。</p>
        <div class="grid gap-4 md:grid-cols-2">
          <RuntimeFieldInput v-for="field in advancedFields" :key="field.key" :field="field" :value="fieldValue(field.key)" :error="store.fieldErrors.get(field.key) ?? null" :wide="field.type === 'textarea'" @change="(value) => setRuntimeField(field.key, value)" />
        </div>
        <div class="mt-5 flex items-center justify-end gap-3"><span v-if="runtimeMessage" :class="runtimeMessage.tone === 'ok' ? 'text-success' : 'text-error'" class="text-xs">{{ runtimeMessage.text }}</span><button class="btn btn-primary btn-sm" :disabled="!canSave" @click="store.save()">{{ runtimeSaving ? '保存中…' : '保存运行参数' }}</button></div>
      </div>
    </details>

    <div v-if="editorOpen" class="modal modal-open" role="dialog" aria-modal="true">
      <div class="modal-box max-h-[90vh] max-w-4xl p-0">
        <form @submit.prevent="saveProfile">
          <div class="flex items-start justify-between gap-4 border-b border-base-300 p-5 md:px-6"><div><h2 class="text-lg font-bold">{{ editingID ? '编辑模型' : '添加模型' }}</h2><p class="mt-1 text-xs leading-relaxed text-base-content/50">保存为可复用连接，随后在列表中启用。</p></div><button type="button" class="btn btn-circle btn-ghost btn-sm shrink-0" aria-label="关闭" @click="editorOpen = false">✕</button></div>
          <div class="max-h-[68vh] space-y-6 overflow-y-auto p-5 md:p-6">
            <section class="rounded-2xl border border-base-300 bg-base-200/30 p-4 md:p-5">
              <div class="mb-5">
                <h3 class="text-sm font-semibold">基础信息</h3>
                <p class="mt-1 text-xs leading-relaxed text-base-content/50">用于在模型列表中识别模型，并限定它承担的业务角色。</p>
              </div>
              <div class="grid gap-x-5 gap-y-5 md:grid-cols-2">
                <label class="flex min-w-0 flex-col gap-2 md:col-span-2"><span class="text-xs font-semibold text-base-content/75">显示名称</span><input v-model.trim="form.name" required maxlength="100" class="input input-bordered input-sm w-full" placeholder="例如：Qwen 在线旁白" /></label>
                <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">用途</span><select v-model="form.kind" class="select select-bordered select-sm w-full"><option value="tts">TTS 语音合成</option><option value="asr">ASR 语音复核</option></select></label>
                <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">模型角色</span><select v-model="form.role" class="select select-bordered select-sm w-full"><option v-for="role in roles" :key="role.id" :value="role.id">{{ role.label }}</option></select></label>
              </div>
            </section>

            <section class="rounded-2xl border border-base-300 bg-base-200/30 p-4 md:p-5">
              <div class="mb-5">
                <h3 class="text-sm font-semibold">接入配置</h3>
                <p class="mt-1 text-xs leading-relaxed text-base-content/50">选择请求链路，并填写该链路实际使用的模型和服务地址。</p>
              </div>
              <div class="grid gap-x-5 gap-y-5 md:grid-cols-2">
                <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">接入方式</span><select v-model="form.provider" class="select select-bordered select-sm w-full"><option v-for="(meta, id) in providerMeta" :key="id" :value="id">{{ meta.label }}</option></select><span class="min-h-8 text-[11px] leading-relaxed text-base-content/50">{{ providerMeta[form.provider].detail }}</span></label>
                <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">{{ form.provider === 'local' ? '本地模型 ID / 路径' : '远程模型 ID' }}</span><input v-model.trim="form.model" required class="input input-bordered input-sm w-full font-mono text-xs" placeholder="org/model-name" /></label>

                <template v-if="form.provider === 'local'">
                  <label class="flex min-w-0 flex-col gap-2 md:col-span-2"><span class="text-xs font-semibold text-base-content/75">本地 inference 地址</span><input v-model.trim="form.local_url" class="input input-bordered input-sm w-full font-mono text-xs" placeholder="http://127.0.0.1:8791" /></label>
                </template>
                <template v-else>
                  <label class="flex min-w-0 flex-col gap-2 md:col-span-2"><span class="text-xs font-semibold text-base-content/75">API 地址</span><input v-model.trim="form.api_url" required type="url" class="input input-bordered input-sm w-full font-mono text-xs" placeholder="https://api.example.com/v1" /></label>
                  <label class="flex min-w-0 flex-col gap-2 md:col-span-2"><span class="text-xs font-semibold text-base-content/75">API Key（可留空使用环境变量）</span><input v-model="form.api_key" type="password" autocomplete="off" class="input input-bordered input-sm w-full font-mono text-xs" placeholder="sk-…" /></label>
                  <template v-if="form.provider === 'generic'">
                    <label class="flex min-w-0 flex-col gap-2 md:col-span-2"><span class="text-xs font-semibold text-base-content/75">JSON 请求模板</span><textarea v-model="form.request_template" required rows="4" class="textarea textarea-bordered w-full font-mono text-xs" placeholder='{"model":"${api_model}","text":"${text}"}'></textarea></label>
                    <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">响应 JSONPath</span><input v-model.trim="form.response_path" required class="input input-bordered input-sm w-full font-mono text-xs" placeholder="$.data.audio" /></label>
                    <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">附加请求头</span><input v-model="form.extra_headers" class="input input-bordered input-sm w-full font-mono text-xs" placeholder="X-Tenant: audiobook" /></label>
                  </template>
                  <label class="flex min-w-0 flex-col rounded-xl border border-base-300 bg-base-100 p-4 md:col-span-2"><span class="flex items-center justify-between gap-5"><span class="min-w-0"><strong class="block text-sm">在线失败时回落本地</strong><span class="mt-1.5 block text-xs leading-relaxed text-base-content/50">使用现有 auto dispatcher，在线请求失败后改用本地 inference。</span></span><input v-model="form.fallback_local" type="checkbox" class="toggle toggle-primary shrink-0" /></span></label>
                  <template v-if="form.fallback_local">
                    <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">回落模型 ID</span><input v-model.trim="form.local_model" required class="input input-bordered input-sm w-full font-mono text-xs" placeholder="org/local-model" /></label>
                    <label class="flex min-w-0 flex-col gap-2"><span class="text-xs font-semibold text-base-content/75">本地 inference 地址</span><input v-model.trim="form.local_url" class="input input-bordered input-sm w-full font-mono text-xs" :placeholder="form.kind === 'tts' ? 'http://127.0.0.1:8791' : 'http://127.0.0.1:8792'" /></label>
                  </template>
                </template>
              </div>
            </section>
          </div>
          <div class="modal-action m-0 border-t border-base-300 p-5 md:px-6"><button type="button" class="btn btn-ghost btn-sm" @click="editorOpen = false">取消</button><button class="btn btn-primary btn-sm" :disabled="busy"><span v-if="busy" class="loading loading-spinner loading-xs"></span>{{ editingID ? '保存修改' : '添加模型' }}</button></div>
        </form>
      </div>
      <button class="modal-backdrop" aria-label="关闭" @click="editorOpen = false">close</button>
    </div>
  </div>
</template>
