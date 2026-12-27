<script setup lang="ts">
import { computed, ref, useId } from "vue";
import { paths, type Series } from "../resourceDisplay";
const props = defineProps<{
  first: Series;
  second?: Series;
  format: (n: number) => string;
  ceiling?: number;
  legends: string[];
}>();
const id = "metric-" + useId();
const end = computed(() => props.first.at(-1)?.at ?? 0);
const lines = computed(() =>
  [props.first, ...(props.second ? [props.second] : [])].map(rows => {
    const nums = rows.flatMap(r => (r.value == null ? [] : [r.value]));
    return {
      rows,
      avg: nums.length ? nums.reduce((a, b) => a + b, 0) / nums.length : null,
      peak: nums.length ? Math.max(...nums) : null
    };
  })
);
const max = computed(() => props.ceiling || Math.max(0.001, ...lines.value.map(l => l.peak ?? 0)) * 1.12);
const hovered = ref<number>();
const pos = computed(() =>
  hovered.value == null
    ? -1
    : props.first.findIndex(row => Math.abs(row.at - (end.value - 300000 * (1 - hovered.value!))) <= 1800)
);
function inspect(e: PointerEvent) {
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
  hovered.value = Math.min(1, Math.max(0, (e.clientX - box.left) / box.width));
}
</script>
<template>
  <div class="trend">
    <div class="chart-plot" @pointermove="inspect" @pointerleave="hovered = undefined">
      <svg width="100%" height="90" viewBox="0 0 320 90" preserveAspectRatio="none" aria-hidden="true">
        <path d="M0 2H320M0 44H320M0 86H320" stroke="var(--uvp-border)" stroke-dasharray="3 3" />
        <g v-for="(curve, i) in lines" :key="i" :class="{ secondary: i }">
          <defs>
            <linearGradient :id="id + i" x1="0" y1="0" x2="0" y2="1">
              <stop stop-color="currentColor" stop-opacity=".26" />
              <stop offset="1" stop-color="currentColor" stop-opacity=".015" />
            </linearGradient>
          </defs>
          <g v-for="(segment, k) in paths(curve.rows, end, max)" :key="k">
            <path :d="segment.area" :fill="'url(#' + id + i + ')'" />
            <path :d="segment.line" stroke="currentColor" fill="none" stroke-width="1.7" stroke-linejoin="round" />
          </g>
        </g>
        <path
          v-if="pos >= 0"
          :d="'M' + 320 * (1 - (end - first[pos].at) / 300000) + ' 0v86'"
          stroke="var(--uvp-text-secondary)"
          stroke-dasharray="3 2"
        />
      </svg>
      <span v-if="lines.every(l => l.peak == null)" class="waiting">暂无采样数据</span>
    </div>
    <div class="axis">
      <span>5 分钟前</span><span v-if="pos >= 0">{{ new Date(first[pos].at).toLocaleTimeString() }}</span
      ><span>现在</span>
    </div>
    <div v-for="(curve, i) in lines" :key="i" class="legend">
      <span :class="{ secondary: i }">{{ legends[i] }}</span>
      <template v-if="pos >= 0"
        ><b>{{ curve.rows[pos]?.value == null ? "—" : format(curve.rows[pos].value!) }}</b></template
      >
      <template v-else>
        <span
          >平均 <b>{{ curve.avg == null ? "—" : format(curve.avg) }}</b></span
        >
        <span
          >峰值 <b>{{ curve.peak == null ? "—" : format(curve.peak) }}</b></span
        >
      </template>
    </div>
  </div>
</template>
<style scoped lang="scss">
.trend {
  margin-top: 14px;
  font-size: 12px;
  color: var(--metric-color);
}
.chart-plot {
  position: relative;
  line-height: 0;
  cursor: crosshair;
}
.waiting {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  color: var(--uvp-text-secondary);
}
.axis,
.legend {
  display: flex;
  gap: 4px;
  align-items: center;
  justify-content: space-between;
  color: var(--uvp-text-secondary);
}
.axis {
  margin: 3px 0 10px;
  font-size: 11px;
}
.legend {
  flex-wrap: wrap;
  margin-top: 5px;
}
.legend span:first-child {
  color: var(--metric-color);
}
.legend b {
  font-weight: 550;
  color: var(--uvp-text-primary);
}
.secondary,
.legend span.secondary {
  color: var(--metric-green);
}
</style>
