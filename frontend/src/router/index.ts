import { createRouter, createWebHashHistory, type RouteRecordRaw } from "vue-router";
import BookEditor from "@/views/BookEditor.vue";
import Bookshelf from "@/views/Bookshelf.vue";
import CreateJob from "@/views/CreateJob.vue";
import JobDetail from "@/views/JobDetail.vue";
import Settings from "@/views/Settings.vue";
import TaskList from "@/views/TaskList.vue";
import Voices from "@/views/Voices.vue";
import Models from "@/views/Models.vue";

export const routeNames = {
  bookshelf: "bookshelf",
  editBook: "editBook",
  create: "create",
  tasks: "tasks",
  job: "job",
  voices: "voices",
  models: "models",
  settings: "settings",
} as const;

export type RouteName = (typeof routeNames)[keyof typeof routeNames];

const routes: RouteRecordRaw[] = [
  { path: "/", redirect: { name: routeNames.bookshelf } },
  { path: "/bookshelf", name: routeNames.bookshelf, component: Bookshelf, meta: { nav: "bookshelf" } },
  { path: "/bookshelf/:id", name: routeNames.editBook, component: BookEditor, props: true, meta: { nav: "bookshelf" } },
  { path: "/create/:bookId", name: routeNames.create, component: CreateJob, props: true, meta: { nav: "bookshelf" } },
  { path: "/tasks", name: routeNames.tasks, component: TaskList, meta: { nav: "tasks" } },
  { path: "/tasks/:id", name: routeNames.job, component: JobDetail, props: true, meta: { nav: "tasks" } },
  { path: "/voices", name: routeNames.voices, component: Voices, meta: { nav: "voices" } },
  { path: "/models", name: routeNames.models, component: Models, meta: { nav: "models" } },
  { path: "/settings", name: routeNames.settings, component: Settings, meta: { nav: "settings" } },
  { path: "/:pathMatch(.*)*", redirect: { name: routeNames.bookshelf } },
];

export const router = createRouter({
  history: createWebHashHistory(),
  routes,
  scrollBehavior() {
    return { top: 0 };
  },
});
