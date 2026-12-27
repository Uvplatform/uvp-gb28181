<script setup lang="ts">
import { computed, ref } from "vue";
import { Database, HardDriveDownload, CloudUpload, BellRing, ArrowUpRight } from "@lucide/vue";
import { colors, types, formatBytes, percent, type Overview } from "./api";
const props = defineProps<{ data: Overview }>();
defineEmits<{ navigate: [key: string, type?: number] }>();
const span = ref(7);
const used = computed(() => props.data.pools.reduce((n, p) => n + p.used, 0));
const stats = computed(() => [
  {
    icon: Database,
    title: "已用容量",
    value: formatBytes(used.value),
    tip: "已配置配额 " + Number(props.data.pools.reduce((n, p) => n + p.cap, 0).toFixed(3)) + " TB",
    key: "pools"
  },
  { icon: HardDriveDownload, title: "今日新增", value: formatBytes(props.data.today), tip: "已应用策略的录像", key: "jobs" },
  {
    icon: CloudUpload,
    title: "当前传输速率",
    value: formatBytes(props.data.speed) + "/s",
    tip: "等待中 " + props.data.queued + " 个任务",
    key: "jobs"
  },
  {
    icon: BellRing,
    title: "待处理告警",
    value: props.data.failed + props.data.pools.filter(p => !p.acknowledged && percent(p) >= p.limit).length + " 项",
    tip: "容量与传输异常",
    key: "alerts"
  }
]);
const groups = computed(() =>
  types.map((name, i) => ({
    name,
    color: colors[i],
    size: props.data.pools.filter(p => p.type === i).reduce((v, p) => v + p.used, 0)
  }))
);
const ring = computed(() => {
  if (!used.value) return "var(--color-fill-3)";
  let angle = 0;
  return (
    "conic-gradient(" +
    groups.value
      .filter(g => g.size)
      .map(g => {
        const start = angle;
        angle += (100 * g.size) / used.value;
        return g.color + " " + start + "% " + angle + "%";
      })
      .join(",") +
    ")"
  );
});
const series = computed(() => {
  const d = props.data.days.slice(-span.value);
  const max = Math.max(1, ...d.map(o => o.used));
  return d.map((o, i) => ({ ...o, x: d.length === 1 ? 50 : (i * 100) / (d.length - 1), y: 93 - (82 * o.used) / max }));
});
const points = computed(() => series.value.map(o => o.x + "," + o.y).join(" "));
</script>
<template>
  <div class="stats">
    <button v-for="(s, i) in stats" :key="s.key + i" @click="$emit('navigate', s.key)">
      <span><component :is="s.icon" :size="18" :style="{ color: colors[i] }" />{{ s.title }}<ArrowUpRight :size="15" /></span>
      <strong>{{ s.value }}</strong
      ><small>{{ s.tip }}</small>
    </button>
  </div>
  <div class="charts">
    <section>
      <div class="row">
        <b>存储用量趋势</b
        ><a-radio-group type="button" size="small" v-model="span"
          ><a-radio :value="7">近 7 天</a-radio><a-radio :value="30">近 30 天</a-radio></a-radio-group
        >
      </div>
      <div class="plot" v-if="series.length">
        <svg viewBox="0 0 100 100" preserveAspectRatio="none">
          <polygon v-if="series.length > 1" :points="'0,100 ' + points + ' 100,100'" fill="#3377f51a" />
          <polyline :points="points" fill="none" stroke="#3377f5" stroke-width="2.5" vector-effect="non-scaling-stroke" />
        </svg>
        <div
          class="point"
          v-for="(o, i) in series"
          :key="o.date"
          :style="{ left: o.x + '%', top: o.y + '%' }"
          :title="o.date + ' · ' + formatBytes(o.used)"
        >
          <small v-if="i === series.length - 1">{{ formatBytes(o.used) }}</small>
        </div>
        <template v-for="(o, i) in series" :key="o.date"
          ><small
            class="date"
            v-if="i === series.length - 1 || (i % Math.ceil(series.length / 5) === 0 && i < series.length - 1.5)"
            :style="{ left: o.x + '%' }"
            >{{ o.date.slice(5) }}</small
          ></template
        >
      </div>
      <a-empty v-else description="暂无用量采样" />
    </section>
    <section>
      <div class="row"><b>容量分布</b><small>按已校验副本统计</small></div>
      <div class="distribution">
        <div class="ring" :style="{ background: ring }">
          <strong>{{ formatBytes(used) }}</strong>
        </div>
        <div class="legend">
          <button v-for="(g, i) in groups" :key="g.name" @click="$emit('navigate', 'pools', i)">
            <i :style="{ background: g.color }" />{{ g.name }}<b>{{ formatBytes(g.size) }}</b>
          </button>
        </div>
      </div>
    </section>
  </div>
</template>
<style scoped>
.stats,
.charts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}
button,
section {
  min-width: 0;
  padding: 16px 20px;
  color: var(--uvp-text-primary);
  text-align: left;
  background: var(--uvp-panel-bg);
  border: 1px solid var(--uvp-list-panel-border);
  border-radius: 12px;
}
button {
  cursor: pointer;
}
button:hover {
  color: var(--uvp-brand);
  border-color: var(--uvp-brand);
}
.stats span,
.row,
.distribution,
.legend button {
  display: flex;
  gap: 10px;
  align-items: center;
}
.stats span {
  font-size: 13px;
  color: var(--uvp-text-secondary);
}
.stats span svg:last-child,
.legend b {
  margin-left: auto;
}
.stats strong {
  display: block;
  margin: 12px 0 6px;
  font-size: 25px;
}
small {
  font-size: 12px;
  color: var(--uvp-text-tertiary);
}
.charts {
  grid-template-columns: 1.35fr 1fr;
}
.row {
  justify-content: space-between;
  height: 30px;
}
.row b {
  font-size: 16px;
}
.distribution {
  gap: 5%;
  justify-content: space-around;
  height: 180px;
}
.ring {
  display: grid;
  place-items: center;
  width: 42%;
  max-width: 156px;
  aspect-ratio: 1;
  border-radius: 50%;
}
.ring strong {
  display: grid;
  place-items: center;
  width: 74%;
  aspect-ratio: 1;
  font-size: clamp(13px, 1.1vw, 18px);
  background: var(--uvp-panel-bg);
  border-radius: 50%;
}
.legend {
  flex: 1;
  max-width: 240px;
}
.legend button {
  width: 100%;
  padding: 10px 0;
  font-size: 13px;
  border: none;
}
.legend i {
  width: 9px;
  height: 9px;
  border-radius: 3px;
}
.plot {
  position: relative;
  height: 136px;
  margin: 19px 24px 25px;
  background: repeating-linear-gradient(to bottom, var(--uvp-list-panel-border) 0 1px, transparent 1px 25%);
}
.plot svg {
  width: 100%;
  height: 100%;
  overflow: visible;
}
.point,
.date {
  position: absolute;
  transform: translate(-50%, -50%);
}
.point {
  width: 7px;
  height: 7px;
  cursor: help;
  background: var(--uvp-panel-bg);
  border: 2px solid #3377f5;
  border-radius: 50%;
}
.point small {
  position: absolute;
  right: 0;
  bottom: 8px;
  white-space: nowrap;
}
.date {
  top: 110%;
  white-space: nowrap;
}

@media (width <= 1000px) {
  .stats {
    grid-template-columns: repeat(2, 1fr);
  }
  .charts {
    grid-template-columns: 1fr;
  }
}

@media (width <= 550px) {
  button,
  section {
    padding: 12px;
  }
  .stats strong {
    font-size: 18px;
  }
  .stats span svg:last-child {
    display: none;
  }
  .legend button {
    gap: 5px;
    font-size: 12px;
  }
  .date {
    font-size: 10px;
  }
}
</style>
