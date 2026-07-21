<script setup lang="ts">
import { onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api } from "../api";
import { routeNames } from "../router";
import type { BookshelfBook } from "../types";
import Icon from "../components/Icon.vue";

const router = useRouter();
const books = ref<BookshelfBook[]>([]);
const loading = ref(true);
const uploading = ref(false);
const error = ref<string | null>(null);
const input = ref<HTMLInputElement>();

onMounted(() => void refresh());

async function refresh() {
  loading.value = true;
  error.value = null;
  try {
    books.value = await api.bookshelf();
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : String(reason);
  } finally {
    loading.value = false;
  }
}

async function uploadBook(file: File) {
  if (!file) return;
  if (!/\.(txt|epub)$/i.test(file.name)) {
    error.value = "请选择 TXT 或 EPUB 文件";
    return;
  }
  uploading.value = true;
  error.value = null;
  try {
    const form = new FormData();
    form.set("file", file);
    await api.addToBookshelf(form);
    await refresh();
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : String(reason);
  } finally {
    uploading.value = false;
  }
}

function selectFile(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0];
  if (file) void uploadBook(file);
  (event.target as HTMLInputElement).value = "";
}

async function deleteBook(id: string, title: string) {
  if (!confirm(`确定从书架中移除「${title}」？此操作不可撤销。`)) return;
  error.value = null;
  try {
    await api.deleteBookshelfBook(id);
    await refresh();
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : String(reason);
  }
}

function openBook(book: BookshelfBook) {
  void router.push({ name: routeNames.editBook, params: { id: book.id } });
}

function coverUrl(book: BookshelfBook) {
  return book.cover_path ? `/api/bookshelf/${book.id}/cover` : null;
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat("zh-CN", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }).format(new Date(value));
}
</script>

<template>
  <div class="page bookshelf-page flex flex-col gap-6">
    <!-- Header -->
    <div class="bookshelf-hero flex items-center justify-between flex-wrap gap-3">
      <div>
        <h1 class="text-2xl font-bold tracking-tight">你的书架</h1>
        <p class="text-sm text-base-content/60 mt-1">上传电子书，编辑后创建有声书任务</p>
      </div>
      <button class="btn btn-primary bookshelf-upload glass-action" :disabled="uploading" @click="input?.click()">
        <Icon :name="uploading ? 'activity' : 'upload'" :size="17" />
        <span>{{ uploading ? '上传中…' : '上传到书架' }}</span>
      </button>
      <input ref="input" type="file" accept=".txt,.epub" hidden @change="selectFile" />
    </div>

    <!-- Error -->
    <div v-if="error" role="alert" class="alert alert-error"><Icon name="alert" :size="16" />{{ error }}</div>

    <!-- Loading -->
    <div v-if="loading" class="flex items-center gap-2 justify-center py-16 text-base-content/50">
      <span class="loading loading-spinner loading-sm text-primary"></span>读取中…
    </div>

    <!-- Empty state -->
    <div
      v-else-if="books.length === 0"
      class="bookshelf-empty flex flex-col items-center justify-center gap-6 py-20 border-2 border-dashed border-base-300 rounded-box cursor-pointer hover:border-primary/40 transition-colors"
      @click="input?.click()"
      @dragover.prevent
      @drop.prevent="uploadBook(($event.dataTransfer?.files ?? [])[0])"
    >
      <div class="avatar placeholder">
        <div class="bg-base-200 text-base-content/20 rounded-full w-20">
          <Icon name="book" :size="36" />
        </div>
      </div>
      <div class="text-center">
        <strong class="text-lg text-base-content/60 block">书架是空的</strong>
        <span class="text-sm text-base-content/40">拖放 TXT / EPUB 文件到这里，或点击上传</span>
      </div>
    </div>

    <!-- Book grid -->
    <div v-else class="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-4">
      <!-- Add card -->
      <div
        class="card bg-base-100 border-2 border-dashed border-base-300 hover:border-primary/40 transition-colors cursor-pointer min-h-[180px]"
        @click="input?.click()"
        @dragover.prevent
        @drop.prevent="uploadBook(($event.dataTransfer?.files ?? [])[0])"
      >
        <div class="card-body items-center justify-center gap-3 text-base-content/40">
          <Icon name="upload" :size="24" />
          <span class="text-sm font-medium">添加新书</span>
        </div>
      </div>

      <!-- Book cards -->
      <div
        v-for="book in books"
        :key="book.id"
        class="card bg-base-100 border border-base-300 shadow-sm hover:shadow-md hover:border-primary/30 transition-all cursor-pointer group"
        @click="openBook(book)"
      >
        <figure class="bg-base-200 h-28 flex items-center justify-center relative overflow-hidden">
          <img v-if="coverUrl(book)" :src="coverUrl(book)!" :alt="book.title" class="w-full h-full object-cover group-hover:scale-105 transition-transform" loading="lazy" />
          <Icon v-else name="book" :size="36" class="text-base-content/15 group-hover:text-primary/30 transition-colors" />
          <span class="badge badge-ghost badge-xs absolute top-2 right-2 text-[10px]">{{ book.source_kind === 'epub' ? 'EPUB' : 'TXT' }}</span>
        </figure>
        <div class="card-body gap-1 p-4">
          <h3 class="card-title text-sm line-clamp-2">{{ book.title }}</h3>
          <p v-if="book.author" class="text-xs text-base-content/50 truncate">{{ book.author }}</p>
          <p class="text-[11px] text-base-content/40 mt-1">{{ book.chapter_count }} 章 · {{ formatDate(book.created_at) }}</p>
        </div>
        <div class="absolute top-2 left-2 z-10 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100">
          <button class="bookshelf-delete-button" type="button" :aria-label="`删除《${book.title}》`" title="删除此书" @click.stop="deleteBook(book.id, book.title)">
            <Icon name="trash" :size="13" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
