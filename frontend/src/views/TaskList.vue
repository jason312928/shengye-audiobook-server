<script setup lang="ts">
import { useRouter } from "vue-router";
import { api } from "../api";
import { usePolling } from "../composables/usePolling";
import { routeNames } from "../router";
import Icon from "../components/Icon.vue";
import Status from "../components/Status.vue";

const router = useRouter();
function openJob(id: string) { void router.push({ name: routeNames.job, params: { id } }); }
function goCreate() { void router.push({ name: routeNames.create }); }
const { data, error, loading } = usePolling(api.jobs, 3000);
function formatDate(value: string) { return new Intl.DateTimeFormat("zh-CN", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }).format(new Date(value)); }
</script>

<template>
  <div class="page tasks-page flex flex-col gap-4">
    <header class="page-header flex items-center justify-between flex-wrap gap-3">
      <div class="flex flex-col gap-1">
        <h1 class="text-2xl font-bold">任务</h1>
        <p class="text-sm text-base-content/60">所有进度都来自服务器数据库，刷新或关闭网页不会丢失。</p>
      </div>
      <button class="primary-button btn btn-primary flex items-center gap-1.5" @click="$emit('create')">
        <Icon name="add" />新建任务
      </button>
    </header>
    <div v-if="error" class="inline-error alert alert-error rounded-lg">{{ error }}</div>
    <div class="task-table flex flex-col rounded-lg overflow-hidden border border-base-300">
      <div class="task-head flex items-center gap-3 px-4 py-2.5 text-sm font-semibold bg-base-200">
        <span class="flex-1">书籍</span>
        <span class="w-16 text-center">状态</span>
        <span class="w-36 text-center">进度</span>
        <span class="w-28 text-right">更新时间</span>
        <span class="w-6" />
      </div>
      <div v-if="loading" class="empty-state flex flex-col items-center justify-center gap-2 py-16 text-sm text-base-content/50">
        正在读取任务…
      </div>
      <button
        v-for="job in data"
        v-else-if="data?.length"
        :key="job.id"
        class="task-row flex items-center gap-3 px-4 py-3 hover:bg-base-200 transition-colors border-b border-base-300 last:border-b-0 w-full text-left"
        @click="openJob(job.id)"
      >
        <span class="book-cell flex items-center gap-3 min-w-0 flex-1">
          <span class="mini-cover flex-shrink-0 w-8 h-8 flex items-center justify-center rounded bg-base-200">
            <Icon name="book" />
          </span>
          <span class="flex flex-col min-w-0">
            <strong class="truncate text-sm font-medium">{{ job.title }}</strong>
            <small class="text-xs text-base-content/50">{{ job.author || job.language.toUpperCase() }}</small>
          </span>
        </span>
        <Status :value="job.status" />
        <span class="progress-cell flex items-center gap-2 w-36">
          <span class="thin-progress progress w-20"><i :style="{ width: `${job.progress * 100}%` }" /></span>
          <small class="text-xs text-base-content/50 tabular-nums whitespace-nowrap">{{ job.completed_segments }} / {{ job.total_segments }}</small>
        </span>
        <span class="date-cell text-xs text-base-content/50 whitespace-nowrap w-28 text-right">{{ formatDate(job.updated_at) }}</span>
        <Icon name="chevron" :size="17" class="flex-shrink-0 text-base-content/30" />
      </button>
      <div v-else class="empty-state flex flex-col items-center justify-center gap-3 py-16 text-center">
        <Icon name="book" :size="30" class="text-base-content/15" />
        <strong class="text-base text-base-content/50">还没有任务</strong>
        <span class="text-sm text-base-content/40">上传一本 TXT 或 EPUB 开始生成。</span>
      </div>
    </div>
  </div>
</template>
