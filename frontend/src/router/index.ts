import { createRouter, createWebHashHistory, type RouteRecordRaw } from "vue-router";
import CreateJob from "@/views/CreateJob.vue";
import JobDetail from "@/views/JobDetail.vue";
import Settings from "@/views/Settings.vue";
import TaskList from "@/views/TaskList.vue";
import Voices from "@/views/Voices.vue";

export const routeNames = {
  create: "create",
  tasks: "tasks",
  job: "job",
  voices: "voices",
  settings: "settings",
} as const;

export type RouteName = (typeof routeNames)[keyof typeof routeNames];

const routes: RouteRecordRaw[] = [
  { path: "/", redirect: { name: routeNames.create } },
  { path: "/create", name: routeNames.create, component: CreateJob, meta: { nav: "create" } },
  { path: "/tasks", name: routeNames.tasks, component: TaskList, meta: { nav: "tasks" } },
  { path: "/tasks/:id", name: routeNames.job, component: JobDetail, props: true, meta: { nav: "tasks" } },
  { path: "/voices", name: routeNames.voices, component: Voices, meta: { nav: "voices" } },
  { path: "/settings", name: routeNames.settings, component: Settings, meta: { nav: "settings" } },
  { path: "/:pathMatch(.*)*", redirect: { name: routeNames.create } },
];

export const router = createRouter({
  history: createWebHashHistory(),
  routes,
  scrollBehavior() {
    return { top: 0 };
  },
});
