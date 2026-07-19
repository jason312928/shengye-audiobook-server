import { onBeforeUnmount, readonly, ref, watch, type WatchSource } from "vue";

export function usePolling<T>(loader: () => Promise<T>, intervalMs: number, dependencies: WatchSource[] = []) {
  const data = ref<T | null>(null);
  const error = ref<string | null>(null);
  const loading = ref(true);
  let timer: number | undefined;
  let generation = 0;

  const refresh = async () => {
    const activeGeneration = generation;
    try {
      const next = await loader();
      if (activeGeneration === generation) {
        data.value = next;
        error.value = null;
      }
    } catch (reason) {
      if (activeGeneration === generation) error.value = reason instanceof Error ? reason.message : String(reason);
    } finally {
      if (activeGeneration === generation) loading.value = false;
    }
  };

  const start = () => {
    generation += 1;
    if (timer != null) window.clearTimeout(timer);
    data.value = null;
    loading.value = true;
    const activeGeneration = generation;
    const tick = async () => {
      await refresh();
      if (activeGeneration === generation) timer = window.setTimeout(() => void tick(), intervalMs);
    };
    void tick();
  };

  if (dependencies.length) watch(dependencies, start, { immediate: true });
  else start();
  onBeforeUnmount(() => {
    generation += 1;
    if (timer != null) window.clearTimeout(timer);
  });

  return { data: readonly(data), error: readonly(error), loading: readonly(loading), refresh };
}
