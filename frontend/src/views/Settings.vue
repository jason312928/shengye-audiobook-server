<script setup lang="ts">
import { onBeforeUnmount, onMounted } from "vue";
import { storeToRefs } from "pinia";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import { useRuntimeSettingsStore } from "../stores/runtimeSettings";
import Icon from "../components/Icon.vue";

const labels: Record<string, string> = {
  web: "网页服务", database: "数据库", ffmpeg: "FFmpeg", worker: "任务 worker",
  tts_model: "TTS 模型", compute_device: "计算设备", disk: "磁盘空间",
};

const health = usePolling(api.health, 5000);
const store = useRuntimeSettingsStore();
const {
  draft, configPath, message, saving, visibleFields, fieldsByGroup, groups,
  dirtyKeys, fieldErrors, isDirty, canSave,
} = storeToRefs(store);

function choiceLabel(field: { key: string }, choice: string): string {
  if (field.key !== "tts_backend") return choice;
  return {
    local: "本地 Qwen3-TTS",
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
        <small>保存后写入 config.yaml，需重启服务生效</small>
      </div>
      <p v-if="configPath" class="runtime-env">写入位置：<code>{{ configPath }}</code></p>
      <div v-if="!visibleFields.length" class="empty-list">正在加载参数…</div>
      <form v-else class="runtime-form" @submit="onSave">
        <div v-for="group in groups" :key="group" class="runtime-group">
          <h3 class="runtime-group-title">{{ group }}</h3>
          <div class="runtime-grid">
            <label v-for="field in fieldsByGroup.get(group) ?? []" :key="field.key" class="runtime-field">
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
          <button type="button" class="secondary-button btn" :disabled="!isDirty || saving" @click="store.reset">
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
