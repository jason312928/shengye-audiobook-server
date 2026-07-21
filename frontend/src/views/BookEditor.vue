<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api } from "../api";
import { routeNames } from "../router";
import type { BookPreviewChapter, BookshelfBookDetail } from "../types";
import Icon from "../components/Icon.vue";

const props = defineProps<{ id: string }>();
const router = useRouter();

const shelfBook = ref<BookshelfBookDetail | null>(null);
const title = ref("");
const author = ref("");
const chapters = ref<BookPreviewChapter[]>([]);
const warnings = ref<string[]>([]);
const activeChapterIndex = ref(0);
const loading = ref(true);
const saving = ref(false);
const error = ref<string | null>(null);
const saved = ref(false);

const activeChapter = computed(() => chapters.value[activeChapterIndex.value]);
const includedChapters = computed(() => chapters.value.filter((c) => c.included));
const totalChars = computed(() => includedChapters.value.reduce((t, c) => t + c.text.length, 0));

function selectAll() { for (const c of chapters.value) c.included = true; }
function deselectAll() { for (const c of chapters.value) c.included = false; }

onMounted(async () => {
  try {
    shelfBook.value = await api.bookshelfBook(props.id);
    title.value = shelfBook.value.title;
    author.value = shelfBook.value.author;
    chapters.value = shelfBook.value.chapters;
    warnings.value = shelfBook.value.warnings;
    if (chapters.value.length > 0) activeChapterIndex.value = 0;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "加载失败";
  } finally {
    loading.value = false;
  }
});

async function save(): Promise<boolean> {
  saving.value = true;
  error.value = null;
  saved.value = false;
  try {
    await api.updateBookshelfBook(props.id, {
      title: title.value,
      author: author.value,
      chapters: chapters.value.map((c) => ({
        position: c.position,
        title: c.title,
        text: c.text,
        included: c.included,
      })),
    });
    saved.value = true;
    setTimeout(() => { saved.value = false; }, 2500);
    return true;
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = false;
  }
  return false;
}

async function createTask() {
  if (includedChapters.value.length === 0) {
    error.value = "请先勾选至少一个要生成的章节";
    return;
  }
  if (await save()) {
    await router.push({ name: routeNames.create, params: { bookId: props.id } });
  }
}
</script>

<template>
  <div v-if="loading" class="h-full flex items-center justify-center">
    <span class="loading loading-spinner loading-md text-primary"></span>
  </div>

  <div v-else-if="!shelfBook" class="h-full flex items-center justify-center">
    <div class="flex flex-col items-center gap-4 text-center">
      <div class="avatar placeholder">
        <div class="bg-base-200 text-base-content/30 rounded-full w-16"><Icon name="book" :size="28" /></div>
      </div>
      <strong class="text-base-content/50">{{ error || '书籍不存在' }}</strong>
      <button class="btn btn-ghost btn-sm" @click="router.push({ name: routeNames.bookshelf })">返回书架</button>
    </div>
  </div>

  <div v-else class="book-editor-page h-full flex flex-col gap-4 overflow-hidden px-8 py-6 xl:px-12">
    <!-- Top bar: breadcrumb + actions -->
    <div class="book-editor-toolbar flex items-center justify-between gap-3 flex-shrink-0">
      <div class="breadcrumbs text-sm min-w-0">
        <ul>
          <li><a @click="router.push({ name: routeNames.bookshelf })">书架</a></li>
          <li>{{ title || '编辑' }}</li>
        </ul>
      </div>
      <div class="flex items-center gap-2 flex-wrap justify-end">
        <span v-if="saved" class="badge badge-soft badge-success gap-1"><Icon name="check" :size="12" />已保存</span>
        <button class="btn btn-sm glass-action gap-1.5" :disabled="saving" @click="save">
          <Icon :name="saving ? 'activity' : 'disk'" :size="15" />保存
        </button>
        <button class="btn btn-primary btn-sm glass-action gap-1.5" :disabled="saving || includedChapters.length === 0" @click="createTask">
          <Icon name="add" :size="15" />保存并创建任务
        </button>
      </div>
    </div>

    <!-- Metadata card -->
    <div class="card bg-base-100 border border-base-300 flex-shrink-0">
      <div class="card-body p-4">
        <div class="flex items-center gap-4 flex-wrap">
          <div class="avatar flex-shrink-0">
            <div v-if="shelfBook.cover_path" class="rounded-box w-10 overflow-hidden">
              <img :src="`/api/bookshelf/${shelfBook.id}/cover`" :alt="shelfBook.title" class="w-full h-full object-cover" />
            </div>
            <div v-else class="bg-primary/10 text-primary rounded-box w-10 flex items-center justify-center" style="height:2.5rem">
              <Icon name="book" :size="20" />
            </div>
          </div>
          <label class="form-control flex-1 min-w-0">
            <input v-model="title" class="input input-ghost text-lg font-bold h-auto px-1" placeholder="书名" maxlength="300" />
          </label>
          <label class="form-control w-52 flex-shrink-0 hidden sm:block">
            <input v-model="author" class="input input-ghost h-auto px-1 text-sm" placeholder="作者（可选）" />
          </label>
          <div class="flex items-center gap-3 text-xs text-base-content/50 flex-shrink-0">
            <span>{{ chapters.length }} 章</span>
            <span>{{ totalChars.toLocaleString() }} 字</span>
          </div>
        </div>
        <div v-if="warnings.length" role="alert" class="alert alert-soft alert-warning text-sm mt-2">
          <Icon name="alert" :size="14" />
          <span class="text-xs">{{ warnings.join('；') }}</span>
        </div>
      </div>
    </div>

    <!-- Error banner -->
    <div v-if="error" role="alert" class="alert alert-error flex-shrink-0 text-sm"><Icon name="alert" :size="15" />{{ error }}</div>

    <!-- Editor grid -->
    <div class="book-editor-grid grid grid-cols-1 lg:grid-cols-[260px_1fr_180px] gap-4 flex-1 min-h-0">
      <!-- Left: Chapter list -->
      <div class="card bg-base-100 border border-base-300 flex flex-col overflow-hidden">
        <div class="flex items-center justify-between px-3 py-2.5 border-b border-base-300 flex-shrink-0">
          <span class="text-sm font-semibold">章节</span>
          <span class="badge badge-ghost badge-sm">{{ chapters.length }}</span>
        </div>
        <div class="join px-2 py-1.5 border-b border-base-200 flex-shrink-0">
          <button class="btn btn-xs join-item btn-ghost flex-1" @click="selectAll">全选</button>
          <button class="btn btn-xs join-item btn-ghost flex-1" @click="deselectAll">全不选</button>
        </div>
        <div class="flex-1 overflow-y-auto">
          <div
            v-for="(chapter, index) in chapters"
            :key="chapter.position"
            :class="['flex items-center gap-2 px-3 py-1.5 cursor-pointer transition-colors hover:bg-base-200 border-b border-base-200 last:border-b-0', { 'bg-primary/5 border-primary/20': activeChapterIndex === index }]"
            @click="activeChapterIndex = index"
          >
            <input v-model="chapter.included" type="checkbox" class="checkbox checkbox-xs checkbox-primary flex-shrink-0" @click.stop />
            <span class="text-[11px] text-base-content/40 font-mono w-5 flex-shrink-0 text-right">{{ index + 1 }}</span>
            <span class="flex flex-col min-w-0 flex-1">
              <span class="text-xs truncate font-medium">{{ chapter.title || `章节 ${index + 1}` }}</span>
              <span class="text-[10px] opacity-60">{{ chapter.text.length.toLocaleString() }} 字</span>
            </span>
          </div>
        </div>
      </div>

      <!-- Center: Text editor -->
      <div v-if="activeChapter" class="card bg-base-100 border border-base-300 flex flex-col overflow-hidden">
        <div class="flex items-center justify-between gap-2 px-4 py-2.5 border-b border-base-300 flex-shrink-0 bg-base-200/50">
          <input
            v-model="activeChapter.title"
            class="text-sm font-semibold bg-transparent border-none outline-none flex-1 min-w-0"
            maxlength="300"
            :placeholder="`章节 ${activeChapterIndex + 1}`"
          />
          <div class="flex items-center gap-2 flex-shrink-0">
            <label class="flex items-center gap-1 text-xs cursor-pointer select-none">
              <input v-model="activeChapter.included" type="checkbox" class="checkbox checkbox-xs checkbox-primary" />
              生成
            </label>
            <span class="badge badge-ghost badge-sm">{{ activeChapter.text.length.toLocaleString() }} 字</span>
          </div>
        </div>
        <textarea
          v-model="activeChapter.text"
          class="flex-1 w-full resize-none border-none outline-none bg-transparent font-serif text-base leading-loose p-5 focus:outline-0"
          spellcheck="false"
          placeholder="朗读正文…"
        ></textarea>
        <div class="flex items-center gap-2 px-4 py-2 border-t border-base-300 flex-shrink-0 bg-base-200/50 text-xs text-base-content/50">
          <Icon name="check" :size="13" />修改后点击<strong class="mx-0.5">保存</strong>写回书架
        </div>
      </div>
      <div v-else class="card bg-base-100 border border-base-300 flex items-center justify-center gap-3 text-base-content/40 py-20">
        <Icon name="book" :size="28" />
        <span class="text-sm">从左侧选择章节</span>
      </div>

      <!-- Right: Actions -->
      <div class="flex flex-col gap-3">
        <div class="card bg-base-100 border border-base-300">
          <div class="card-body gap-3 p-4">
            <h3 class="card-title text-sm">概览</h3>
            <div class="flex items-center justify-between text-xs">
              <span class="text-base-content/60">本次生成</span>
              <span class="font-semibold">{{ includedChapters.length }} / {{ chapters.length }} 章</span>
            </div>
            <div class="flex items-center justify-between text-xs">
              <span class="text-base-content/60">总字数</span>
              <span class="font-semibold tabular-nums">{{ totalChars.toLocaleString() }}</span>
            </div>
            <div class="flex items-center justify-between text-xs">
              <span class="text-base-content/60">来源</span>
              <span class="badge badge-ghost badge-xs">{{ shelfBook.source_kind?.toUpperCase() }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
