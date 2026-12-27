<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Clock3, ChevronLeft, ChevronRight, LocateFixed } from "@lucide/vue";
import type { RecordingFile } from "../api";
import { clock, dayBounds, interval, playable } from "../recordingTimeline";

const props = defineProps<{ date: string; files: RecordingFile[]; position: number; selected?: string; incomplete: boolean }>();
const emit = defineEmits<{ seek: [ms: number] }>();
const hours = [24, 6, 1];
const zoom = ref(24);
const bounds = computed(() => dayBounds(props.date));
const start = ref(bounds.value.start);
const span = computed(() => (zoom.value === 24 ? bounds.value.end - bounds.value.start : zoom.value * 3600000));
const end = computed(() => start.value + span.value);
const step = computed(() => (zoom.value === 6 ? 3600000 : 300000));
const hover = ref<number>();
const dragging = ref(false);
const draft = ref<string>();
const at = computed(() => (dragging.value && hover.value != null ? hover.value : props.position));
const inside = computed(() => at.value >= start.value && at.value < end.value);
function pan(ms: number) {
  start.value = Math.min(bounds.value.end - span.value, Math.max(bounds.value.start, ms));
  hover.value = undefined;
}
function focus(z = zoom.value) {
  zoom.value = z;
  pan(Math.round((props.position - span.value / 2) / step.value) * step.value);
}
watch(
  () => props.date,
  () => {
    draft.value = undefined;
    focus(24);
  }
);
watch(
  () => props.position,
  (ms, previous) => {
    if (!inside.value && ((previous >= start.value && previous < end.value) || Math.abs(ms - previous) > 1500)) focus();
  }
);
const percent = (ms: number) => (100 * (ms - start.value)) / span.value;
const ticks = computed(() =>
  Array.from({ length: zoom.value === 6 ? 7 : 13 }, (_, i) => {
    const t = start.value + (i * span.value) / (zoom.value === 6 ? 6 : 12);
    return { left: percent(t), text: t === bounds.value.end ? "24:00" : clock(t).slice(0, 5) };
  })
);
const bars = computed(() =>
  props.files.flatMap(file => {
    const range = interval(file);
    const left = Math.max(0, percent(range.start)),
      right = Math.min(100, percent(range.end));
    return right > left ? [{ id: file.id, left, width: right - left, available: playable(file) }] : [];
  })
);
function point(e: PointerEvent) {
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
  hover.value =
    start.value + Math.max(0, Math.min(span.value - 1, Math.floor(((e.clientX - rect.left) / rect.width) * span.value)));
}
function begin(e: PointerEvent) {
  if (e.button !== 0) return;
  (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
  dragging.value = true;
  point(e);
}
function finish(e: PointerEvent) {
  if (!dragging.value) return;
  point(e);
  dragging.value = false;
  if (hover.value != null) emit("seek", hover.value);
  hover.value = undefined;
}
function submit() {
  const value = draft.value?.trim();
  draft.value = undefined;
  if (!value) return;
  const match = /^([01]?\d|2[0-3]):([0-5]\d)(?::([0-5]\d))?$/.exec(value);
  if (!match) return;
  const t = new Date(bounds.value.start);
  t.setHours(+match[1], +match[2], Number(match[3] || 0), 0);
  emit("seek", t.getTime());
}
function wheel(e: WheelEvent) {
  const index = hours.indexOf(zoom.value) - Math.sign(e.deltaY);
  if (hours[index]) focus(hours[index]);
}
</script>
<template>
  <section class="timeline" aria-label="录像时间轴">
    <div class="tools">
      <label class="jump" title="输入时分秒，回车定位"
        ><Clock3 :size="15" /><input
          :value="draft ?? clock(at)"
          aria-label="定位录像时间"
          type="text"
          maxlength="8"
          placeholder="时:分:秒"
          @focus="($event.target as HTMLInputElement).select()"
          @keydown.esc="
            draft = undefined;
            ($event.target as HTMLInputElement).blur();
          "
          @input="draft = ($event.target as HTMLInputElement).value"
          @blur="submit"
          @keydown.enter="($event.target as HTMLInputElement).blur()"
      /></label>
      <div class="legend">
        <i />有录像<i class="empty" />{{ incomplete ? "未加载或无录像" : "无录像"
        }}<template v-if="bars.some(b => !b.available)"><i class="unavailable" />不可用</template>
      </div>
      <div class="scale">
        <button v-if="!inside" title="回到当前播放位置" @click="focus()"><LocateFixed :size="15" /></button>
        <button v-if="zoom !== 24" title="向前平移" :disabled="start <= bounds.start" @click="pan(start - span / 2)">
          <ChevronLeft :size="15" />
        </button>
        <button v-for="z in hours" :key="z" :aria-pressed="zoom === z" @click="focus(z)">{{ z }} 小时</button>
        <button v-if="zoom !== 24" title="向后平移" :disabled="end >= bounds.end" @click="pan(start + span / 2)">
          <ChevronRight :size="15" />
        </button>
      </div>
    </div>
    <div
      class="ruler"
      data-testid="recording-ruler"
      @pointerdown.prevent="begin"
      @pointermove="point"
      @pointerup="finish"
      @pointercancel="
        dragging = false;
        hover = undefined;
      "
      @pointerleave="hover = undefined"
      @wheel.prevent="wheel"
    >
      <div class="minor" :style="{ '--step': 100 / ((ticks.length - 1) * 6) + '%' }" />
      <div class="track" v-memo="[bars, selected]">
        <i
          v-for="bar in bars"
          :key="bar.id"
          :class="{ active: bar.id === selected, unavailable: !bar.available }"
          :style="{ left: bar.left + '%', width: bar.width + '%' }"
        />
      </div>
      <span v-for="tick in ticks" :key="tick.left" :style="{ left: tick.left + '%' }">{{ tick.text }}</span>
      <div v-if="inside" class="marker" :style="{ left: percent(at) + '%' }">
        <b :style="{ left: percent(at) < 6 ? '24px' : percent(at) > 94 ? '-24px' : '0' }">{{ clock(at) }}</b>
      </div>
      <div
        v-if="hover != null && !dragging && Math.abs(hover - position) > span * 0.09"
        class="marker hover"
        :style="{ left: percent(hover) + '%' }"
      >
        <b :style="{ left: percent(hover) < 6 ? '24px' : percent(hover) > 94 ? '-24px' : '0' }">{{ clock(hover) }}</b>
      </div>
    </div>
  </section>
</template>
<style scoped>
.timeline {
  flex: none;
  padding: 12px 21px 14px;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--uvp-text-secondary);
  border-top: 1px solid var(--uvp-panel-border);
  container-type: inline-size;
}
.tools,
.scale,
.jump,
.scale button,
.legend {
  display: flex;
  gap: 6px;
  align-items: center;
}
.jump {
  gap: 4px;
  height: 30px;
  padding: 0 7px;
  border: 1px solid var(--uvp-panel-border);
  border-radius: 7px;
}
.jump input {
  width: 68px;
  font: inherit;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  color: var(--uvp-text-primary);
  background: transparent;
  border: none;
}

.legend i {
  width: 13px;
  height: 9px;
  margin-left: 10px;
  background: #699eff;
  border-radius: 2px;
}
.scale {
  gap: 2px;
  padding: 3px;
  margin-left: auto;
  background: var(--uvp-list-toolbar-bg);
  border-radius: 7px;
}
.scale button {
  height: 24px;
  padding: 0 11px;
  font: inherit;
  color: inherit;
  white-space: nowrap;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 5px;
}
.scale button:disabled {
  opacity: 0.4;
}
.scale button[aria-pressed="true"],
.scale button:hover {
  color: var(--uvp-brand);
  background: var(--uvp-panel-bg);
  box-shadow: 0 1px 4px #253f6820;
}
.ruler {
  position: relative;
  height: 82px;
  margin-top: 3px;
  touch-action: none;
  cursor: crosshair;
  user-select: none;
}
.minor {
  position: absolute;
  inset: 32px 0 auto;
  height: 6px;
  background: repeating-linear-gradient(90deg, var(--uvp-scrollbar-thumb-hover) 0 1px, transparent 1px var(--step));
}
.track,
.legend .empty {
  background: var(--uvp-meter-track);
}
.track {
  position: absolute;
  inset: 42px 0 auto;
  height: 18px;
  overflow: hidden;
  border-radius: 4px;
}
.track i {
  position: absolute;
  z-index: 1;
  min-width: 1px;
  height: 100%;
  background: #78a9ff;
  box-shadow: inset -1px 0 #ffffff85;
}
.track .active {
  z-index: 2;
  background: #175ff2;
}
.track .unavailable,
.legend .unavailable {
  z-index: 0;
  background: repeating-linear-gradient(120deg, #eeb258 0 3px, #ffda96 3px 5px);
}
.ruler > span {
  position: absolute;
  top: 66px;
  font-size: 11px;
  color: var(--uvp-text-tertiary);
  transform: translateX(-50%);
}
.ruler > span::before {
  position: absolute;
  top: -39px;
  left: 50%;
  width: 1px;
  height: 11px;
  content: "";
  background: var(--uvp-scrollbar-thumb-hover);
}
.marker {
  position: absolute;
  top: 20px;
  bottom: 18px;
  z-index: 3;
  width: 2px;
  margin-left: -1px;
  pointer-events: none;
  background: #ef5047;
}
.marker b {
  position: absolute;
  top: -19px;
  padding: 0 6px;
  font:
    500 12px/20px ui-monospace,
    monospace;
  color: white;
  background: inherit;
  border-radius: 4px;
  transform: translateX(-49%);
}
.marker.hover {
  background: #3d536e;
}

@container (width < 670px) {
  .legend {
    display: none;
  }
  .ruler > span:nth-of-type(even) {
    display: none;
  }
  .scale button {
    padding: 0 6px;
  }
}

@container (width < 405px) {
  .jump svg {
    display: none;
  }
  .jump {
    padding: 0 3px;
  }
  .jump input {
    width: 86px;
    font-size: 11px;
  }
  .scale button {
    padding: 0 3px;
    font-size: 11px;
  }
  .tools {
    gap: 1px;
  }
  .scale {
    gap: 0;
  }
}

@media (height <= 800px) {
  .timeline {
    padding-block: 7px 9px;
  }
}
</style>
