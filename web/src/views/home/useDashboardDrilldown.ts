import { computed, onBeforeUnmount, ref } from "vue";
import { getDashboardDrilldown, type DashboardHistoryEnvelope, type DashboardHistoryData } from "@/api/home-dashboard-drilldown";
import { DASHBOARD_DRILLDOWN_RANGES, type DashboardDrilldownMetric, type DashboardHistoryRange } from "./dashboardDrilldownState";

export type DashboardDrilldownLoader = (
  metric: DashboardDrilldownMetric,
  range: DashboardHistoryRange,
  signal: AbortSignal,
  page: number,
  pageSize: number
) => Promise<DashboardHistoryEnvelope<DashboardHistoryData>>;

const defaultLoader: DashboardDrilldownLoader = async (metric, range, signal, page, pageSize) =>
  (await getDashboardDrilldown(metric, range, signal, page, pageSize)).data;

export function useDashboardDrilldown(loader: DashboardDrilldownLoader = defaultLoader) {
  const visible = ref(false);
  const metric = ref<DashboardDrilldownMetric | null>(null);
  const range = ref<DashboardHistoryRange>("24h");
  const page = ref(1);
  const pageSize = ref(10);
  const loading = ref(false);
  const stale = ref(false);
  const error = ref("");
  const result = ref<DashboardHistoryEnvelope<DashboardHistoryData> | null>(null);
  let controller: AbortController | null = null;
  let token = 0;

  const ranges = computed(() => (metric.value ? DASHBOARD_DRILLDOWN_RANGES[metric.value] : []));

  async function reload() {
    if (!metric.value || !visible.value) return;
    controller?.abort();
    controller = new AbortController();
    const currentToken = ++token;
    loading.value = true;
    error.value = "";
    const currentMetric = metric.value;
    const currentRange = range.value;
    try {
      const next = await loader(currentMetric, currentRange, controller.signal, page.value, pageSize.value);
      if (currentToken !== token || controller.signal.aborted) return;
      result.value = next;
      stale.value = false;
    } catch (cause) {
      if (currentToken !== token || controller.signal.aborted) return;
      error.value = cause instanceof Error ? cause.message : "下钻数据加载失败";
      stale.value = result.value !== null;
    } finally {
      if (currentToken === token) loading.value = false;
    }
  }

  function open(nextMetric: DashboardDrilldownMetric) {
    metric.value = nextMetric;
    range.value = "24h";
    page.value = 1;
    visible.value = true;
    return reload();
  }

  function setRange(nextRange: DashboardHistoryRange) {
    if (!metric.value || !DASHBOARD_DRILLDOWN_RANGES[metric.value].includes(nextRange)) return Promise.resolve();
    range.value = nextRange;
    page.value = 1;
    return reload();
  }

  function setPage(nextPage: number) {
    if (!metric.value || !Number.isInteger(nextPage) || nextPage < 1 || nextPage === page.value) return Promise.resolve();
    page.value = nextPage;
    return reload();
  }

  function setPageSize(nextPageSize: number) {
    // 每页条数变化后页码必须回到第一页，否则会停在超出总页数的空页
    if (
      !metric.value ||
      !Number.isInteger(nextPageSize) ||
      nextPageSize < 1 ||
      nextPageSize > 100 ||
      nextPageSize === pageSize.value
    )
      return Promise.resolve();
    pageSize.value = nextPageSize;
    page.value = 1;
    return reload();
  }

  function close() {
    token += 1;
    controller?.abort();
    controller = null;
    loading.value = false;
    visible.value = false;
  }

  onBeforeUnmount(close);
  return {
    visible,
    metric,
    range,
    page,
    pageSize,
    ranges,
    loading,
    stale,
    error,
    result,
    open,
    setRange,
    setPage,
    setPageSize,
    reload,
    close
  };
}
