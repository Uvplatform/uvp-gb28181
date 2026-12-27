import { computed, ref, watch } from "vue";
import { hasPermission } from "@/hooks/usePermission";
import { useUserStoreHook } from "@/store/modules/user";

export const labels = {
  cpu: "CPU",
  memory: "内存",
  disk: "存储",
  network: "网络",
  cache: "录像缓存",
  fullscreen: "全屏",
  theme: "主题"
};
export type Widget = keyof typeof labels;
export const metrics = ["cpu", "memory", "disk", "network"] as const;
export type Metric = (typeof metrics)[number];
const tools: Widget[] = ["cache", "fullscreen", "theme"];
const keys = Object.keys(labels) as Widget[];

function load(key: string): Widget[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(key) || "null");
    if (Array.isArray(saved) && saved.every(item => keys.includes(item))) return keys.filter(item => saved.includes(item));
  } catch {
    /* Browser storage can be disabled. */
  }
  return [...tools];
}

export function useHeaderWidgets() {
  const user = useUserStoreHook();
  const key = computed(() => `uvp:header:v1:${import.meta.env.BASE_URL}:${user.account.id}`);
  const selected = ref<Widget[]>([]);
  watch(
    key,
    value => {
      selected.value = load(value);
    },
    { immediate: true }
  );
  const available = computed(() =>
    keys.filter(item => {
      if (item === "cache") return hasPermission("gb28181:record-cache:view");
      return tools.includes(item) || hasPermission("system:upgrade:read");
    })
  );
  const enabled = (item: Widget) => available.value.includes(item) && selected.value.includes(item);
  const visibleMetrics = computed(() => metrics.filter(enabled));
  const presets = computed(() => [
    { title: "快捷工具", items: tools.filter(i => available.value.includes(i)) },
    { title: "资源监控", items: metrics.filter(i => available.value.includes(i)) },
    { title: "全部", items: available.value }
  ]);
  function select(items: Widget[]) {
    selected.value = available.value.filter(item => items.includes(item));
    try {
      localStorage.setItem(key.value, JSON.stringify(selected.value));
    } catch {
      /* Keep the in-memory preference. */
    }
  }
  function toggle(item: Widget) {
    select(enabled(item) ? selected.value.filter(i => i !== item) : [...selected.value, item]);
  }
  return { enabled, available, visibleMetrics, presets, select, toggle };
}
