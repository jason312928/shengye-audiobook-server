<script setup lang="ts">
import type { JobStatus } from "../types";
defineProps<{ value: JobStatus }>();
const names: Record<JobStatus, string> = {
  queued: "等待中", running: "生成中", pausing: "暂停中", paused: "已暂停", cancelling: "取消中",
  cancelled: "已取消", failed: "失败", assembling: "正在合并", completed: "已完成",
};
</script>

<template>
  <span :class="`status inline-flex w-fit items-center gap-2 whitespace-nowrap text-[10px] font-semibold status-${value}`">
    <span class="block h-[7px] w-[7px] rounded-full"></span>
    {{ names[value] }}
  </span>
</template>
