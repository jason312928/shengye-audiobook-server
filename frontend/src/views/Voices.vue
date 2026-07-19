<script setup lang="ts">
import { ref } from "vue";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import Icon from "../components/Icon.vue";

const { data, error, refresh } = usePolling(api.voices, 10000);
const open = ref(false);
const file = ref<File | null>(null);
const name = ref("");
const referenceText = ref("");
const message = ref<string | null>(null);
const input = ref<HTMLInputElement>();

function close() { open.value = false; message.value = null; }
async function remove(id: string) { await api.deleteVoice(id); await refresh(); }
async function save() {
  if (!file.value || !name.value) { message.value = "请填写名称并上传参考音频"; return; }
  const form = new FormData();
  form.set("file", file.value); form.set("name", name.value); form.set("reference_text", referenceText.value);
  try {
    await api.createVoice(form);
    close(); file.value = null; name.value = ""; referenceText.value = "";
    await refresh();
  } catch (reason) { message.value = reason instanceof Error ? reason.message : String(reason); }
}
</script>

<template>
  <div class="page voices-page flex flex-col">
    <header class="page-header flex-wrap">
      <div>
        <h1>声音管理</h1>
        <p>官方预设和克隆声音都只在这台服务器上使用。</p>
      </div>
      <button class="primary-button btn btn-primary" @click="open = true">
        <Icon name="add" />添加声音
      </button>
    </header>
    <div v-if="error" class="inline-error alert alert-error mb-5">{{ error }}</div>
    <section class="voice-section">
      <div class="section-heading">
        <span>官方预设</span>
        <small>Qwen3‑TTS CustomVoice</small>
      </div>
      <div class="management-list">
        <div
          v-for="voice in data?.presets"
          :key="voice.id"
          class="management-row hover:bg-white/50 transition-colors"
        >
          <span class="voice-avatar"><Icon name="voice" :size="16" /></span>
          <span>
            <strong>{{ voice.name }}</strong>
            <small>{{ voice.description }}</small>
          </span>
          <span class="language-code self-center">{{ voice.native_language.toUpperCase() }}</span>
        </div>
      </div>
    </section>
    <section class="voice-section">
      <div class="section-heading">
        <span>我的声音</span>
        <small>{{ data?.custom.length || 0 }} 个克隆声音</small>
      </div>
      <div class="management-list">
        <template v-if="data?.custom.length">
          <div
            v-for="voice in data.custom"
            :key="voice.id"
            class="management-row hover:bg-white/50 transition-colors"
          >
            <span class="voice-avatar custom"><Icon name="voice" /></span>
            <span>
              <strong>{{ voice.name }}</strong>
              <small>{{ voice.language.toUpperCase() }} · {{ voice.reference_text || "仅使用声纹模式" }}</small>
            </span>
            <button
              class="icon-button btn btn-ghost btn-square"
              :aria-label="`删除 ${voice.name}`"
              @click="remove(voice.id)"
            >
              <Icon name="trash" />
            </button>
          </div>
        </template>
        <div v-else class="empty-list">添加 10–30 秒清晰人声，创建本地克隆声音。</div>
      </div>
    </section>
    <div v-if="open" class="drawer-backdrop modal modal-open" @mousedown.self="close">
      <aside class="voice-drawer modal-box flex flex-col">
        <header class="items-start">
          <div>
            <h2>添加克隆声音</h2>
            <p>参考音频不会离开服务器。</p>
          </div>
          <button class="icon-button btn btn-ghost btn-square" aria-label="关闭" @click="close">×</button>
        </header>
        <button class="reference-drop transition-colors" @click="input?.click()">
          <input
            ref="input"
            hidden
            type="file"
            accept="audio/*"
            @change="file = ($event.target as HTMLInputElement).files?.[0] || null"
          />
          <Icon name="upload" />
          <strong>{{ file?.name || "上传参考音频" }}</strong>
          <span>建议 10–30 秒清晰人声</span>
        </button>
        <label>声音名称
          <input v-model="name" class="input" placeholder="例如：夜读男声" />
        </label>
        <label>参考文本
          <textarea
            v-model="referenceText"
            class="textarea"
            placeholder="准确填写音频中说出的内容，可提高克隆质量"
            rows="5"
          ></textarea>
        </label>
        <div v-if="message" class="inline-error alert alert-error">{{ message }}</div>
        <button class="primary-button drawer-save btn btn-primary" @click="save">保存声音</button>
      </aside>
    </div>
  </div>
</template>
