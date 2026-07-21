<script setup lang="ts">
import { onBeforeUnmount, onMounted } from "vue";
import { storeToRefs } from "pinia";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import { useRuntimeSettingsStore } from "../stores/runtimeSettings";
import { routeNames } from "../router";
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
const { configPath } = storeToRefs(store);

onMounted(() => { void health.refresh(); void store.refresh(); store.startPolling(60000); });
onBeforeUnmount(() => { store.stopPolling(); });
</script>

<template>
  <div class="page settings-page flex flex-col gap-8">

    <!-- ── Page Header ── -->
    <header>
      <h1 class="text-3xl font-bold tracking-tight">系统状态</h1>
      <p class="mt-2 text-sm text-base-content/60">查看服务健康状态、配置位置与服务版本信息。</p>
    </header>

    <!-- ════════════════════════════════════════════
         System Health
         ════════════════════════════════════════════ -->
    <section>
      <div class="flex items-baseline justify-between gap-4 mb-4">
        <span class="font-semibold">组件健康</span>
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
         Configuration Info
         ════════════════════════════════════════════ -->
    <section>
      <div class="flex items-baseline justify-between gap-4 mb-4">
        <span class="font-semibold">配置信息</span>
      </div>
      <div class="card bg-base-100 shadow-sm border border-base-300">
        <div class="card-body gap-5 p-6">
          <div v-if="configPath" class="flex flex-col gap-1.5">
            <span class="text-xs uppercase tracking-wide text-base-content/50">配置文件位置</span>
            <code class="badge badge-ghost badge-lg font-mono self-start">{{ configPath }}</code>
          </div>
          <div class="alert bg-base-200 border border-base-300 text-sm">
            <Icon name="settings" :size="16" />
            <span>
              TTS / ASR 后端、模型、worker 数量、第三方 API、任务与生成参数等可编辑配置已迁移到
              <RouterLink :to="{ name: routeNames.models }" class="link link-primary font-medium">模型设置</RouterLink>
              页面。
            </span>
          </div>
          <div class="alert alert-warning text-sm">
            <Icon name="alert" :size="16" />
            <span>模型与运行参数保存到现有 SQLite 数据库；<code class="badge badge-ghost badge-sm font-mono">config.yaml</code> 仅保留数据库位置和监听地址等启动参数。修改后需重启 <code class="badge badge-ghost badge-sm font-mono">audiobook-api</code>。</span>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
