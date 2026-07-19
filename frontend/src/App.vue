<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import AppShell, { type View } from "./components/AppShell.vue";
import CreateJob from "./components/CreateJob.vue";
import JobDetail from "./components/JobDetail.vue";
import Settings from "./components/Settings.vue";
import TaskList from "./components/TaskList.vue";
import Voices from "./components/Voices.vue";

interface Route { view: View; jobId?: string }

function currentRoute(): Route {
  const match = location.hash.match(/^#\/tasks\/([a-f0-9-]+)$/);
  if (match) return { view: "tasks", jobId: match[1] };
  const view = location.hash.replace(/^#\//, "") as View;
  return { view: ["create", "tasks", "voices", "settings"].includes(view) ? view : "create" };
}

const route = ref(currentRoute());
const component = computed(() => {
  if (route.value.view === "create") return CreateJob;
  if (route.value.view === "tasks" && route.value.jobId) return JobDetail;
  if (route.value.view === "tasks") return TaskList;
  if (route.value.view === "voices") return Voices;
  return Settings;
});

function syncRoute() { route.value = currentRoute(); }
function navigate(view: View, jobId?: string) {
  location.hash = jobId ? `#/tasks/${jobId}` : `#/${view}`;
  syncRoute();
}

onMounted(() => window.addEventListener("hashchange", syncRoute));
onBeforeUnmount(() => window.removeEventListener("hashchange", syncRoute));
</script>

<template>
  <AppShell :view="route.view" @view="navigate">
    <component
      :is="component"
      v-bind="route.jobId ? { id: route.jobId } : {}"
      @created="(id: string) => navigate('tasks', id)"
      @back="navigate('tasks')"
      @open="(id: string) => navigate('tasks', id)"
      @create="navigate('create')"
    />
  </AppShell>
</template>
