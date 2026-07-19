import { readonly, ref, watch } from "vue";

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

const initial: Theme = readStored() ?? systemTheme();
applyTheme(initial);

const current = ref<Theme>(initial);
if (typeof window !== "undefined") {
  const media = window.matchMedia("(prefers-color-scheme: dark)");
  const onSystemChange = (event: MediaQueryListEvent) => {
    if (readStored() == null) {
      const next: Theme = event.matches ? "dark" : "light";
      current.value = next;
      applyTheme(next);
    }
  };
  media.addEventListener("change", onSystemChange);
}

watch(current, (theme) => {
  applyTheme(theme);
  try { localStorage.setItem(STORAGE_KEY, theme); } catch { /* ignore quota / privacy mode */ }
});

export function useTheme() {
  function set(next: Theme) { current.value = next; }
  function toggle() { current.value = current.value === "dark" ? "light" : "dark"; }
  return { theme: readonly(current), set, toggle };
}
