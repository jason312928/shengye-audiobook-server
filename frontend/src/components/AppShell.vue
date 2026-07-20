<script setup lang="ts">
import { computed } from "vue";
import { storeToRefs } from "pinia";
import { useRoute, type RouteRecordNormalized } from "vue-router";
import { routeNames, type RouteName } from "../router";
import { useThemeStore } from "../stores/theme";
import Icon, { type IconName } from "./Icon.vue";

type NavId = "bookshelf" | "tasks" | "voices" | "models" | "settings";

interface NavItem { id: NavId; label: string; icon: IconName; route: RouteName }

const items: NavItem[] = [
  { id: "bookshelf", label: "书架", icon: "book", route: routeNames.bookshelf },
  { id: "tasks", label: "任务", icon: "tasks", route: routeNames.tasks },
  { id: "voices", label: "声音", icon: "voice", route: routeNames.voices },
  { id: "models", label: "模型", icon: "model", route: routeNames.models },
  { id: "settings", label: "设置", icon: "settings", route: routeNames.settings },
];

const route = useRoute();
const activeNav = computed<NavId>(() => {
  const match = route.matched.find((entry: RouteRecordNormalized) => entry.meta?.nav) as RouteRecordNormalized | undefined;
  return (match?.meta?.nav as NavId | undefined) ?? "bookshelf";
});

const themeStore = useThemeStore();
const { theme } = storeToRefs(themeStore);
function toggleTheme() { themeStore.toggle(); }
</script>

<template>
  <div class="glass-ambient">
  <div class="app-shell">
    <aside class="sidebar">
      <RouterLink :to="{ name: routeNames.bookshelf }" class="brand" aria-label="Audiobook首页">
        <span class="brand-mark"><Icon name="wave" :size="22" /></span>
        <span>Audiobook</span>
      </RouterLink>
      <nav aria-label="主导航" class="grid gap-1.5">
        <RouterLink
          v-for="item in items"
          :key="item.id"
          :to="{ name: item.route }"
          :class="['nav-item', { active: activeNav === item.id }]"
        >
          <Icon :name="item.icon" />
          <span>{{ item.label }}</span>
        </RouterLink>
      </nav>
      <div class="sidebar-foot">
        <span class="privacy-dot"></span>
        <span class="sidebar-foot-text">仅在本机存储</span>
        <button
          class="theme-toggle"
          :aria-label="theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'"
          :title="theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'"
          @click="toggleTheme"
        >
          <Icon :name="theme === 'dark' ? 'sun' : 'moon'" :size="15" />
        </button>
      </div>
    </aside>
    <main class="main-surface min-w-0"><slot></slot></main>
  </div>
  </div>
</template>
