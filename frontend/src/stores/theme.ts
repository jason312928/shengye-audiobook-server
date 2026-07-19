import { defineStore } from "pinia";
import { computed, ref, watch } from "vue";

export type Theme = "light" | "dark";

const STORAGE_KEY = "audiobook.theme";

function readStored(): Theme | null {
  try {
    const value = localStorage.getItem(STORAGE_KEY);
    return value === "light" || value === "dark" ? value : null;
  } catch {
    return null;
  }
}

function systemTheme(): Theme {
  return typeof window !== "undefined" && window.matchMedia?.("(prefers-color-scheme: dark)").matches
    ? "dark"
    : "light";
}

function applyTheme(theme: Theme) {
  if (typeof document === "undefined") return;
  document.documentElement.setAttribute("data-theme", theme);
  document.documentElement.style.colorScheme = theme;
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute("content", theme === "dark" ? "#0e1320" : "#ffffff");
}

export const useThemeStore = defineStore("theme", () => {
  const stored = readStored();
  const preference = ref<Theme | null>(stored);
  const current = computed<Theme>(() => preference.value ?? systemTheme());

  function set(next: Theme) { preference.value = next; }
  function toggle() { preference.value = current.value === "dark" ? "light" : "dark"; }
  function clearPreference() { preference.value = null; }

  watch(current, (theme) => {
    applyTheme(theme);
    try { localStorage.setItem(STORAGE_KEY, theme); } catch { /* ignore quota / privacy mode */ }
  }, { immediate: true });

  if (typeof window !== "undefined") {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    media.addEventListener("change", () => {
      if (preference.value == null) applyTheme(current.value);
    });
  }

  return { theme: current, preference, set, toggle, clearPreference };
});
