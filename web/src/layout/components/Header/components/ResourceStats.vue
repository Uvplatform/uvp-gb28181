<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from "vue";
import { Activity, Cpu, MemoryStick, HardDrive, ArrowDownUp } from "@lucide/vue";
import { getResources, type ResourceView } from "@/api/resources";
import { labels, type Metric } from "../useHeaderWidgets";
import { bytes, line, percent, series, speed, used } from "../resourceDisplay";
import ResourceChart from "./ResourceChart.vue";

const props = defineProps<{ metrics: Metric[] }>();
const icons = { cpu: Cpu, memory: MemoryStick, disk: HardDrive, network: ArrowDownUp };
const root = ref<HTMLElement>();
const headerWidth = ref(Infinity);
const compact = computed(() => headerWidth.value < 450 + props.metrics.length * 80);
const active = ref<Metric>();
const view = shallowRef<ResourceView>();
const current = computed(() => view.value?.current);
const history = computed(() => view.value?.history ?? []);
const failed = ref(false);
const network = ref(""),
  mount = ref("");
let request: AbortController | undefined;
let timer: ReturnType<typeof setInterval> | undefined;
let observer: ResizeObserver | undefined;

async function refresh() {
  if (document.hidden || request) return;
  const flight = new AbortController();
  request = flight;
  try {
    const result = await getResources(network.value, mount.value, flight.signal);
    if (flight.signal.aborted) return;
    if (result.code !== 0) throw new Error("资源采样不可用");
    view.value = result.data;
    failed.value = false;
  } catch {
    if (!flight.signal.aborted) {
      failed.value = true;
      view.value = undefined;
    }
  } finally {
    if (request === flight) request = undefined;
  }
}
function restart() {
  clearInterval(timer);
  request?.abort();
  request = undefined;
  if (document.hidden) return;
  void refresh();
  timer = setInterval(refresh, 3000);
}
watch([network, mount], restart);
watch(
  () => props.metrics,
  () => {
    if (active.value && !props.metrics.includes(active.value)) active.value = undefined;
  }
);
onMounted(() => {
  const header = root.value?.closest(".header");
  if (header && typeof ResizeObserver !== "undefined") {
    observer = new ResizeObserver(([entry]) => {
      headerWidth.value = entry.contentRect.width;
    });
    observer.observe(header);
  }
  document.addEventListener("visibilitychange", restart);
  restart();
});
onUnmounted(() => {
  request?.abort();
  clearInterval(timer);
  observer?.disconnect();
  document.removeEventListener("visibilitychange", restart);
});
const container = computed(() => current.value?.scope === "container");
const source = computed(() => {
  if (container.value) {
    if (active.value === "network") return "容器可见网卡";
    if (active.value === "disk") return "后端可见卷";
    return "UVP 后端容器";
  }
  return current.value?.scope === "docker-host" ? "Docker 宿主机" : "服务器";
});
const cpuText = (n: number) => (container.value ? n.toFixed(2) + " 核" : percent(n));
const diskSpeed = (n: number) => bytes(n) + "/s";
const cpuLine = computed(() => series(history.value, p => p.cpu));
const volumes = computed(() => current.value?.volumes ?? []);
const volume = computed(() => volumes.value.find(v => v.mount === view.value?.mount));
const net = computed(() => current.value?.networks[view.value?.network ?? ""]);
const memoryPct = computed(() =>
  current.value?.total && current.value.memory != null ? (current.value.memory / current.value.total) * 100 : undefined
);
const amount = computed(() => ({
  cpu: current.value?.cpu,
  memory: memoryPct.value,
  disk: used(volumes.value[0]),
  network: null
}));
const value = computed(() => ({
  cpu: current.value?.cpu == null ? "—" : cpuText(current.value.cpu),
  memory: container.value ? bytes(current.value?.memory) : percent(memoryPct.value),
  disk: percent(used(volumes.value[0])),
  network: speed(net.value?.in)
}));
const triggers = computed(() => (compact.value ? props.metrics.slice(0, 1) : props.metrics));
function toggle(metric: Metric, visible: boolean) {
  if (visible) active.value = metric;
  else if (compact.value || active.value === metric) active.value = undefined;
}
function severity(metric: Metric) {
  const n = amount.value[metric];
  if (n == null || (metric === "cpu" && container.value)) return "";
  return n >= 95 ? "critical" : n >= 85 ? "warning" : "";
}
</script>
<template>
  <div ref="root" class="resource-stats" @keydown.esc="active = undefined">
    <a-popover
      v-for="metric in triggers"
      :key="metric"
      trigger="click"
      position="bottom"
      :popup-visible="compact ? !!active : active === metric"
      content-class="resource-stats-popup"
      arrow-class="resource-stats-arrow"
      :content-style="{ padding: 0 }"
      @popup-visible-change="toggle(metric, $event)"
    >
      <button
        type="button"
        class="stat"
        :class="[metric, severity(metric), { compact }]"
        :aria-label="compact ? '资源监控' : labels[metric] + ' ' + value[metric]"
        :aria-expanded="compact ? !!active : active === metric"
      >
        <Activity v-if="compact" :size="18" />
        <template v-else-if="metric === 'network'">
          <span class="numbers links"
            ><span><b>↓</b>{{ speed(net?.in) }}</span
            ><span><b>↑</b>{{ speed(net?.out) }}</span></span
          >
        </template>
        <template v-else>
          <svg
            v-if="metric === 'cpu'"
            class="spark"
            width="33"
            height="22"
            viewBox="0 0 320 90"
            preserveAspectRatio="none"
            aria-hidden="true"
          >
            <path
              :d="line(cpuLine, current?.at ?? 0, container ? Math.max(1, ...cpuLine.map(p => p.value ?? 0)) : 100)"
              fill="none"
              stroke="currentColor"
              stroke-width="1.4"
              vector-effect="non-scaling-stroke"
            />
          </svg>
          <svg v-else-if="amount[metric] != null" width="19" height="19" viewBox="0 0 20 20" class="ring" aria-hidden="true">
            <circle cx="10" cy="10" r="8" fill="none" stroke="var(--uvp-meter-track)" stroke-width="3" />
            <circle
              cx="10"
              cy="10"
              r="8"
              fill="none"
              stroke="currentColor"
              stroke-width="3"
              pathLength="100"
              :stroke-dasharray="amount[metric] + ' 100'"
              transform="rotate(-90 10 10)"
              stroke-linecap="round"
            />
          </svg>
          <span class="numbers"
            ><small>{{ metric === "disk" && volumes[0]?.recording ? "录像盘" : labels[metric] }}</small
            ><strong>{{ value[metric] }}</strong></span
          >
        </template>
      </button>
      <template #content>
        <section
          v-if="active && (compact || active === metric)"
          class="resource-panel"
          :class="active"
          @keydown.esc="active = undefined"
        >
          <nav v-if="compact">
            <button v-for="key in metrics" :key="key" :aria-pressed="key === active" @click="active = key">
              {{ labels[key] }}
            </button>
          </nav>
          <header>
            <component :is="icons[active]" :size="17" />{{ labels[active] }}<small v-if="current">{{ source }}</small>
          </header>
          <div v-if="!current" class="empty">{{ failed ? "暂时无法获取数据，正在重试" : "正在采集…" }}</div>
          <template v-else-if="active === 'cpu'">
            <div class="summary">
              <strong>{{ value.cpu }}</strong
              ><span v-if="current.cores">{{ current.cores.length }} 个逻辑核心</span
              ><span v-else-if="container">实际占用核数</span>
            </div>
            <ResourceChart :first="cpuLine" :ceiling="container ? undefined : 100" :format="cpuText" :legends="['CPU']" />
            <div v-if="current.cores?.length" class="cores">
              <span
                v-for="(n, i) in current.cores"
                :key="i"
                :title="'CPU ' + i + ' · ' + percent(n)"
                :style="{ '--usage': percent(n) }"
              ></span>
            </div>
            <div v-if="current.media" class="note">
              ZLM 进程 <b>{{ current.media.cpu.toFixed(2) }} 核</b>
            </div>
          </template>
          <template v-else-if="active === 'memory'">
            <div class="summary">
              <strong>{{ value.memory }}</strong
              ><span v-if="current.total">{{ bytes(current.memory) }} / {{ bytes(current.total) }}</span
              ><span v-else>实际占用</span>
            </div>
            <ResourceChart :first="series(history, p => p.memory)" :ceiling="current.total" :format="bytes" :legends="['已用']" />
            <div v-if="current.total && current.memory != null" class="note">
              <span>可用 {{ bytes(current.total - current.memory) }}</span
              ><span v-if="current.cached">缓存 {{ bytes(current.cached) }}</span>
            </div>
            <div v-if="current.media" class="note">
              ZLM 常驻内存 <b>{{ bytes(current.media.rss) }}</b>
            </div>
          </template>
          <template v-else-if="active === 'network'">
            <select
              v-if="view?.network"
              aria-label="选择网卡"
              :value="view.network"
              @change="network = ($event.target as HTMLSelectElement).value"
            >
              <option v-for="name in Object.keys(current.networks).sort()" :key="name" :value="name">{{ name }}</option>
            </select>
            <div class="summary links">
              <span><b>↓</b>{{ speed(net?.in) }}</span
              ><span><b>↑</b>{{ speed(net?.out) }}</span>
            </div>
            <ResourceChart
              :first="series(history, p => p.net?.in)"
              :second="series(history, p => p.net?.out)"
              :format="speed"
              :legends="['接收', '发送']"
            />
          </template>
          <template v-else>
            <div v-if="!volumes.length" class="empty">暂无可用磁盘信息</div>
            <button
              v-for="v in volumes"
              :key="v.mount"
              type="button"
              class="volume"
              :aria-pressed="v.mount === volume?.mount"
              @click="mount = v.mount"
            >
              <span
                ><b>{{ v.recording ? "录像盘 · " : "" }}{{ v.mount }}</b
                >{{ percent(used(v)) }}</span
              >
              <span class="track"><i :style="{ width: percent(used(v)) }"></i></span>
              <span
                >可用 {{ bytes(v.free) }} <small>共 {{ bytes(v.total) }}</small></span
              >
            </button>
            <div v-if="container" class="note">仅显示后端可见卷，ZLM 录像盘未接入</div>
            <template v-if="volume && !container">
              <div class="note">{{ volume.mount }} · 磁盘读写</div>
              <ResourceChart
                :first="series(history, p => p.disk?.in)"
                :second="series(history, p => p.disk?.out)"
                :format="diskSpeed"
                :legends="['读取', '写入']"
              />
            </template>
          </template>
        </section>
      </template>
    </a-popover>
  </div>
</template>
<style scoped lang="scss">
.resource-stats,
.resource-panel {
  --metric-green: light-dark(#087f71, #53d5bb);
  --metric-color: var(--uvp-brand);

  font-variant-numeric: tabular-nums;
  button {
    padding: 0;
    font: inherit;
    color: inherit;
    cursor: pointer;
    background: transparent;
    border: 0;
  }
  .links b {
    margin-right: 3px;
    color: var(--uvp-brand);
  }
  .links span:last-child b {
    color: var(--metric-green);
  }
}
:global(body[arco-theme="dark"] .resource-panel),
:global(body[arco-theme="dark"] .resource-stats) {
  color-scheme: dark;
}
.resource-stats {
  display: flex;
  gap: 2px;
  align-items: center;
  .stat {
    display: flex;
    gap: 5px;
    align-items: center;
    height: 40px;
    padding: 0 7px;
    color: var(--uvp-text-primary);
    border-radius: 8px;
    &:hover,
    &[aria-expanded="true"] {
      background: var(--uvp-secondary-action-bg);
    }
    svg {
      color: var(--metric-color);
    }
    &.warning {
      --metric-color: light-dark(#bb6900, #ffc069);
    }
    &.critical {
      --metric-color: light-dark(#cd3547, #ff8282);
    }
    &.compact {
      justify-content: center;
      width: 36px;
    }
  }
  .numbers {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    min-width: 34px;
    font-size: 13px;
    line-height: 1.22;
    white-space: nowrap;
  }
  .numbers strong {
    font-weight: 600;
  }
  .numbers small {
    font-size: 11px;
    color: var(--uvp-text-secondary);
  }
  .numbers.links {
    min-width: 75px;
    font-size: 11px;
    font-weight: 550;
    line-height: 1.42;
  }
}
.stat.memory,
.resource-panel.memory {
  --metric-color: var(--metric-green);
}
.stat.disk {
  --metric-color: var(--uvp-text-secondary);
}
:global(.resource-stats-popup) {
  background: var(--uvp-popconfirm-bg) !important;
  border: 0 !important;
  border-radius: 15px !important;
  box-shadow:
    inset 0 0 0 1px var(--uvp-border),
    var(--uvp-popconfirm-shadow) !important;
}
:global(.resource-stats-arrow) {
  display: none;
}
.resource-panel {
  box-sizing: border-box;
  width: min(354px, calc(100vw - 28px));
  max-height: calc(100dvh - 90px);
  padding: 16px;
  overflow: auto;
  font-size: 13px;
  color: var(--uvp-text-primary);
  header {
    display: flex;
    gap: 7px;
    align-items: center;
    font-size: 15px;
    font-weight: 600;
  }
  small {
    margin-left: auto;
    font-size: 12px;
    font-weight: 400;
    color: var(--uvp-text-secondary);
  }
  nav {
    display: flex;
    gap: 2px;
    padding: 3px;
    margin-bottom: 16px;
    background: var(--uvp-secondary-action-bg);
    border-radius: 9px;
    button {
      flex: 1;
      padding: 6px 0;
      border-radius: 7px;
    }
    button[aria-pressed="true"] {
      font-weight: 600;
      color: var(--uvp-brand);
      background: var(--uvp-panel-bg);
    }
  }
  .empty {
    padding: 24px 0;
    color: var(--uvp-text-secondary);
    text-align: center;
  }
  .summary,
  .note,
  .volume > span {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    justify-content: space-between;
    font-size: 12px;
    color: var(--uvp-text-secondary);
  }
  .summary {
    margin-top: 14px;
    strong {
      font-size: 28px;
      font-weight: 600;
      line-height: 1.2;
      color: var(--metric-color);
      letter-spacing: -0.6px;
    }
  }
  .summary.links {
    font-size: 16px;
    font-weight: 550;
    color: var(--uvp-text-primary);
  }
  .note,
  .cores {
    padding-top: 12px;
    margin-top: 12px;
    overflow-wrap: anywhere;
    border-top: 1px solid var(--uvp-border);
  }
  .cores {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(10px, 1fr));
    gap: 3px;
  }
  .cores span {
    height: 23px;
    background: linear-gradient(to top, var(--metric-color) var(--usage), var(--uvp-meter-track) var(--usage));
    border-radius: 3px;
  }
  select {
    max-width: 100%;
    padding: 5px 8px;
    margin-top: 12px;
    font-size: 12px;
    color: inherit;
    background: var(--uvp-secondary-action-bg);
    border: 0;
    border-radius: 7px;
  }
  .volume {
    display: block;
    width: 100%;
    padding: 8px;
    margin-top: 6px;
    text-align: left;
    border-radius: 9px;
    &:hover,
    &[aria-pressed="true"] {
      background: var(--uvp-secondary-action-bg);
    }
    b {
      color: var(--uvp-text-primary);
      overflow-wrap: anywhere;
    }
    .track {
      display: block;
      height: 6px;
      margin: 6px 0;
      background: var(--uvp-meter-track);
      border-radius: 5px;
    }
    i {
      display: block;
      height: 100%;
      background: var(--uvp-brand);
      border-radius: inherit;
    }
  }
}
</style>
