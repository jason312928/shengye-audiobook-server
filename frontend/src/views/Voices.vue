<script setup lang="ts">
import { ref } from "vue";
import { Icon as IconifyIcon } from "@iconify/vue";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import Icon from "../components/Icon.vue";

const { data, error, refresh } = usePolling(api.voices, 10000);
const modalRef = ref<HTMLDialogElement>();
const fileInput = ref<HTMLInputElement>();
const file = ref<File | null>(null);
const name = ref("");
const referenceText = ref("");
const message = ref<string | null>(null);

/** Map language code to circle-flags icon name */
function flagIcon(lang: string): string {
  const map: Record<string, string> = {
    zh: "circle-flags:cn",
    en: "circle-flags:us",
    ja: "circle-flags:jp",
    ko: "circle-flags:kr",
    fr: "circle-flags:fr",
    de: "circle-flags:de",
    es: "circle-flags:es",
    pt: "circle-flags:pt",
    it: "circle-flags:it",
    ru: "circle-flags:ru",
    ar: "circle-flags:sa",
    hi: "circle-flags:in",
    th: "circle-flags:th",
    vi: "circle-flags:vn",
    tr: "circle-flags:tr",
    nl: "circle-flags:nl",
    pl: "circle-flags:pl",
    sv: "circle-flags:se",
    da: "circle-flags:dk",
    fi: "circle-flags:fi",
    nb: "circle-flags:no",
    cs: "circle-flags:cz",
    hu: "circle-flags:hu",
    ro: "circle-flags:ro",
    uk: "circle-flags:ua",
    id: "circle-flags:id",
    ms: "circle-flags:my",
    tl: "circle-flags:ph",
  };
  return map[lang.toLowerCase()] || "";
}

function openModal() {
  modalRef.value?.showModal();
  message.value = null;
}
function closeModal() {
  modalRef.value?.close();
  file.value = null;
  name.value = "";
  referenceText.value = "";
  message.value = null;
}
async function remove(id: string) {
  await api.deleteVoice(id);
  await refresh();
}
async function save() {
  if (!file.value || !name.value) {
    message.value = "请填写名称并上传参考音频";
    return;
  }
  const form = new FormData();
  form.set("file", file.value);
  form.set("name", name.value);
  form.set("reference_text", referenceText.value);
  try {
    await api.createVoice(form);
    closeModal();
    await refresh();
  } catch (reason) {
    message.value = reason instanceof Error ? reason.message : String(reason);
  }
}
</script>

<template>
  <div class="mx-auto max-w-7xl px-8 py-10 xl:px-12" style="animation: reveal .2s ease-out">
    <!-- Page Header -->
    <div class="mb-8 flex items-start justify-between gap-6 flex-wrap">
      <div>
        <h1 class="text-3xl font-bold tracking-tight">声音管理</h1>
        <p class="mt-2 text-sm text-base-content/60">官方预设和克隆声音都只在这台服务器上使用。</p>
      </div>
      <button class="btn btn-primary glass-action" @click="openModal">
        <Icon name="add" />添加声音
      </button>
    </div>

    <!-- Error banner -->
    <div v-if="error" class="alert alert-error mb-5">{{ error }}</div>

    <!-- Presets Section -->
    <section class="mt-8">
      <div class="flex items-baseline justify-between gap-4 mb-3">
        <span class="font-semibold">官方预设</span>
        <small class="text-xs text-base-content/50">Qwen3‑TTS CustomVoice</small>
      </div>
      <ul class="list bg-base-100 rounded-box shadow-sm">
        <li
          v-for="voice in data?.presets"
          :key="voice.id"
          class="list-row items-center hover:bg-base-200 transition-colors"
        >
          <div class="avatar placeholder">
            <div class="bg-base-200 text-base-content/60 w-10 rounded-full grid place-items-center">
              <Icon name="voice" :size="16" />
            </div>
          </div>
          <div class="flex flex-col">
            <strong>{{ voice.name }}</strong>
            <small class="text-base-content/50">{{ voice.description }}</small>
          </div>
          <IconifyIcon
            v-if="flagIcon(voice.native_language)"
            :icon="flagIcon(voice.native_language)"
            width="20"
            height="20"
            class="shrink-0"
          />
          <span v-else class="badge badge-ghost font-bold tracking-wider">
            {{ voice.native_language.toUpperCase() }}
          </span>
        </li>
      </ul>
    </section>

    <!-- Custom Voices Section -->
    <section class="mt-8">
      <div class="flex items-baseline justify-between gap-4 mb-3">
        <span class="font-semibold">我的声音</span>
        <small class="text-xs text-base-content/50">{{ data?.custom.length || 0 }} 个克隆声音</small>
      </div>
      <div v-if="data?.custom.length" class="overflow-x-auto">
        <ul class="list bg-base-100 rounded-box shadow-sm">
          <li
            v-for="voice in data.custom"
            :key="voice.id"
            class="list-row items-center hover:bg-base-200 transition-colors"
          >
            <div class="avatar placeholder">
              <div class="bg-primary/10 text-primary w-10 rounded-full grid place-items-center">
                <Icon name="voice" />
              </div>
            </div>
            <div class="flex flex-col">
              <strong>{{ voice.name }}</strong>
              <small class="text-base-content/50">
                {{ voice.language.toUpperCase() }} · {{ voice.reference_text || "仅使用声纹模式" }}
              </small>
            </div>
            <button
              class="btn btn-ghost btn-square btn-sm"
              :aria-label="`删除 ${voice.name}`"
              @click="remove(voice.id)"
            >
              <Icon name="trash" />
            </button>
          </li>
        </ul>
      </div>
      <div v-else class="text-base-content/50 text-center py-8">
        添加 10–30 秒清晰人声，创建本地克隆声音。
      </div>
    </section>

    <!-- Add Voice Modal (DaisyUI dialog) -->
    <dialog ref="modalRef" class="modal">
      <div class="modal-box flex flex-col gap-5 max-w-md">
        <div class="flex items-start justify-between">
          <div>
            <h3 class="text-lg font-bold">添加克隆声音</h3>
            <p class="text-sm text-base-content/60">参考音频不会离开服务器。</p>
          </div>
          <form method="dialog">
            <button class="btn btn-ghost btn-square btn-sm" aria-label="关闭">✕</button>
          </form>
        </div>

        <div
          class="flex flex-col items-center gap-3 rounded-box border-2 border-dashed border-base-300 bg-base-200 p-6 cursor-pointer hover:border-primary hover:bg-primary/5 transition-colors"
          @click="fileInput?.click()"
        >
          <input
            ref="fileInput"
            type="file"
            accept="audio/*"
            hidden
            @change="file = ($event.target as HTMLInputElement).files?.[0] || null"
          />
          <div class="grid size-12 place-items-center rounded-full bg-primary/10 text-primary">
            <Icon name="upload" />
          </div>
          <strong class="text-sm">{{ file?.name || "上传参考音频" }}</strong>
          <span class="text-xs text-base-content/50">建议 10–30 秒清晰人声</span>
        </div>

        <label class="form-control w-full">
          <div class="label">
            <span class="label-text">声音名称</span>
          </div>
          <input
            v-model="name"
            type="text"
            class="input input-bordered w-full"
            placeholder="例如：夜读男声"
          />
        </label>

        <label class="form-control w-full">
          <div class="label">
            <span class="label-text">参考文本</span>
          </div>
          <textarea
            v-model="referenceText"
            class="textarea textarea-bordered w-full"
            placeholder="准确填写音频中说出的内容，可提高克隆质量"
            rows="4"
          ></textarea>
        </label>

        <div v-if="message" class="alert alert-error">{{ message }}</div>
        <button class="btn btn-primary glass-action" @click="save">保存声音</button>
      </div>

      <form method="dialog" class="modal-backdrop">
        <button>close</button>
      </form>
    </dialog>
  </div>
</template>
