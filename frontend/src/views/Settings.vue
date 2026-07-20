<script setup lang="ts">
import { onBeforeUnmount, onMounted } from "vue";
import { storeToRefs } from "pinia";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import { useRuntimeSettingsStore } from "../stores/runtimeSettings";
import Icon from "../components/Icon.vue";

const labels: Record<string, string> = {
  web: "网页服务", database: "数据库", ffmpeg: "FFmpeg", worker: "任务 Worker",
  tts_model: "TTS 模型", compute_device: "计算设备", disk: "磁盘空间",
};

/** Icon per component key */
function componentIcon(key: string): "wave" | "database" | "activity" | "chip" | "disk" | "settings" {
  if (key === "web") return "wave";
  if (key === "database") return "database";
  if (key === "worker" || key === "ffmpeg") return "activity";
  if (key === "compute_device") return "chip";
  if (key === "disk") return "disk";
  return "settings";
}

/** DaisyUI badge class by health status */
function badgeClass(status: string): string {
  switch (status) {
    case "ok": return "badge-success";
    case "loading": return "badge-info";
    case "degraded": return "badge-warning";
    case "unavailable": return "badge-error";
    default: return "badge-ghost";
  }
}

function statusLabel(status: string): string {
  switch (status) {
    case "ok": return "正常";
    case "loading": return "检测中…";
    case "degraded": return "降级";
    case "unavailable": return "不可用";
    default: return status;
  }
}

const health = usePolling(api.health, 5000);
const store = useRuntimeSettingsStore();
const {
  draft, configPath, message, saving, visibleFields, fieldsByGroup, groups,
  dirtyKeys, fieldErrors, isDirty, canSave,
} = storeToRefs(store);

function choiceLabel(field: { key: string }, choice: string): string {
  if (field.key !== "tts_backend") return choice;
  return {
    local: "本地 Qwen3‑TTS",
    openai: "OpenAI 兼容接口",
    dashscope: "阿里云百炼 DashScope",
  }[choice] ?? choice;
}

function onSave(event: Event) {
  event.preventDefault();
  void store.save();
}

onMounted(() => { void store.refresh(); store.startPolling(60000); });
onBeforeUnmount(() => { store.stopPolling(); });
</script>

<template>
  <div class="page settings-page flex flex-col gap-8">

    <!-- ── Page Header ── -->
    <header class="flex items-start justify-between gap-6 flex-wrap">
      <div>
        <h1 class="text-3xl font-bold tracking-tight">设置</h1>
        <p class="mt-2 text-sm text-base-content/60">查看系统健康、编辑运行参数并写入 .env。</p>
      </div>
    </header>

    <!-- ════════════════════════════════════════════
         System Health
         ════════════════════════════════════════════ -->
    <section>
      <div class="flex items-baseline justify-between gap-4 mb-4">
        <span class="font-semibold">系统健康</span>
        <small class="text-xs text-base-content/50">每 5 秒更新</small>
      </div>

      <!-- Loading / error fallback -->
      <div v-if="!health.data.value && health.loading.value" class="card bg-base-100 shadow-sm">
        <div class="card-body py-10 items-center text-base-content/50 gap-2">
          <span class="loading loading-spinner loading-md text-primary"></span>
          <span class="text-sm">正在检查系统…</span>
        </div>
      </div>
      <div v-else-if="health.error.value" class="alert alert-error">
        <Icon name="alert" :size="18" />{{ health.error.value }}
      </div>

      <!-- Health list -->
      <ul v-else class="list bg-base-100 rounded-box shadow-sm">
        <li
          v-for="(component, key) in health.data.value?.components"
          :key="key"
          class="list-row items-center hover:bg-base-200 transition-colors"
        >
          <!-- Icon avatar -->
          <div
            :class="[
              'grid size-10 place-items-center rounded-full',
              component.status === 'ok' ? 'bg-success/10 text-success' :
              component.status === 'loading' ? 'bg-info/10 text-info' :
              component.status === 'degraded' ? 'bg-warning/10 text-warning' :
              'bg-error/10 text-error'
            ]"
          >
            <Icon :name="componentIcon(key)" :size="17" />
          </div>
          <!-- Label + detail -->
          <div class="flex flex-col min-w-0">
            <strong class="text-sm">{{ labels[key] || key }}</strong>
            <small class="text-xs text-base-content/50 truncate max-w-64">{{ component.detail || "—" }}</small>
          </div>
          <!-- Status badge -->
          <span :class="['badge badge-sm', badgeClass(component.status)]">
            {{ statusLabel(component.status) }}
          </span>
        </li>
      </ul>
    </section>

    <!-- ════════════════════════════════════════════
         Runtime Settings
         ════════════════════════════════════════════ -->
    <section>
      <div class="flex items-baseline justify-between gap-4 mb-4">
        <span class="font-semibold">运行参数</span>
        <small class="text-xs text-base-content/50">保存后写入配置文件，需重启服务生效</small>
      </div>
      <p v-if="configPath" class="text-xs text-base-content/50 mb-4">
        写入位置：<code class="badge badge-ghost badge-sm font-mono">{{ configPath }}</code>
      </p>

      <div v-if="!visibleFields.length" class="card bg-base-100 shadow-sm">
        <div class="card-body py-10 items-center text-base-content/50">
          <span class="loading loading-spinner loading-md text-primary"></span>
          <span class="text-sm">正在加载参数…</span>
        </div>
      </div>

      <form v-else class="flex flex-col gap-6" @submit="onSave">
        <!-- One card per group -->
        <div
          v-for="group in groups"
          :key="group"
          class="card bg-base-100 shadow-sm border border-base-300"
        >
          <div class="card-body gap-6 p-6">
            <h3 class="card-title text-sm font-semibold uppercase text-base-content/60 tracking-wide">
              {{ group }}
            </h3>
            <div class="grid gap-6 sm:grid-cols-2 lg:grid-cols-3">
              <label
                v-for="field in fieldsByGroup.get(group) ?? []"
                :key="field.key"
                class="form-control w-full"
              >
                <div class="label pb-1.5">
                  <span class="label-text font-medium">
                    {{ field.label }}
                    <em v-if="dirtyKeys.has(field.key)" class="not-italic text-warning text-xs align-super">● 已修改</em>
                  </span>
                </div>

                <!-- Select -->
                <select
                  v-if="field.type === 'select'"
                  v-model="draft[field.key] as string"
                  class="select select-bordered w-full"
                >
                  <option v-for="choice in field.choices ?? []" :key="choice" :value="choice">
                    {{ choiceLabel(field, choice) }}
                  </option>
                </select>

                <!-- Boolean toggle -->
                <label v-else-if="field.type === 'bool'" class="flex cursor-pointer items-center gap-3">
                  <input
                    type="checkbox"
                    class="toggle toggle-primary"
                    :checked="Boolean(draft[field.key])"
                    @change="draft[field.key] = ($event.target as HTMLInputElement).checked"
                  />
                  <span class="text-sm">{{ draft[field.key] ? "开启" : "关闭" }}</span>
                </label>

                <!-- Integer -->
                <input
                  v-else-if="field.type === 'int'"
                  v-model.number="draft[field.key] as number"
                  type="number"
                  step="1"
                  class="input input-bordered w-full"
                  :min="field.minimum ?? undefined"
                  :max="field.maximum ?? undefined"
                />

                <!-- Float -->
                <input
                  v-else-if="field.type === 'float'"
                  v-model.number="draft[field.key] as number"
                  type="number"
                  step="0.1"
                  class="input input-bordered w-full"
                  :min="field.minimum ?? undefined"
                  :max="field.maximum ?? undefined"
                />

                <!-- Text -->
                <input
                  v-else
                  v-model="draft[field.key] as string"
                  type="text"
                  class="input input-bordered w-full font-mono text-sm"
                  spellcheck="false"
                />

                <!-- Hint / validation -->
                <div class="label pt-1">
                  <span v-if="fieldErrors.get(field.key)" class="label-text-alt text-error">
                    {{ fieldErrors.get(field.key) }}
                  </span>
                  <span v-else-if="field.hint" class="label-text-alt text-base-content/50">
                    {{ field.hint }}
                  </span>
                  <span v-else-if="field.minimum != null || field.maximum != null" class="label-text-alt text-base-content/50">
                    范围 {{ field.minimum ?? "−∞" }} – {{ field.maximum ?? "∞" }}
                  </span>
                </div>
              </label>
            </div>
          </div>
        </div>

        <!-- Save message -->
        <div v-if="message" :class="['alert', message.tone === 'ok' ? 'alert-success' : 'alert-error']">
          <Icon :name="message.tone === 'ok' ? 'check' : 'alert'" :size="16" />
          <span>{{ message.text }}</span>
        </div>

        <!-- Actions -->
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-outline" :disabled="!isDirty || saving" @click="store.reset">
            放弃修改
          </button>
          <button type="submit" class="btn btn-primary" :disabled="!canSave">
            <Icon name="check" :size="16" />
            {{ saving ? "保存中…" : `保存 ${dirtyKeys.size} 项修改` }}
          </button>
        </div>
      </form>
    </section>
  </div>
</template>
