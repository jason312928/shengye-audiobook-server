<script lang="ts">
export type View = "create" | "tasks" | "voices" | "settings";
</script>

<script setup lang="ts">
import Icon, { type IconName } from "./Icon.vue";
import { useTheme } from "../composables/useTheme";
defineProps<{ view: View }>();
defineEmits<{ view: [view: View] }>();
const items: Array<{ id: View; label: string; icon: IconName }> = [
  { id: "create", label: "新建任务", icon: "add" },
  { id: "tasks", label: "任务", icon: "tasks" },
  { id: "voices", label: "声音", icon: "voice" },
  { id: "settings", label: "设置", icon: "settings" },
];
const { theme, toggle } = useTheme();
</script>

<template>
  <div class="app-shell">
    <aside class="sidebar">
      <button class="brand" aria-label="Audiobook首页" @click="$emit('view', 'create')">
        <span class="brand-mark"><Icon name="wave" :size="22" /></span>
        <span>Audiobook</span>
      </button>
      <nav aria-label="主导航" class="grid gap-1.5">
        <button
          v-for="item in items"
          :key="item.id"
          :class="['nav-item', { active: view === item.id }]"
          @click="$emit('view', item.id)"
        >
          <Icon :name="item.icon" />
          <span>{{ item.label }}</span>
        </button>
      </nav>
      <div class="sidebar-foot">
        <span class="privacy-dot"></span>
        <span class="sidebar-foot-text">仅在本机存储</span>
        <button
          class="theme-toggle"
          :aria-label="theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'"
          :title="theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'"
          @click="toggle"
        >
          <Icon :name="theme === 'dark' ? 'sun' : 'moon'" :size="15" />
        </button>
      </div>
    </aside>
    <main class="main-surface min-w-0"><slot></slot></main>
  </div>
</template>
