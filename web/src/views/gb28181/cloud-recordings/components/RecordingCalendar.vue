<script setup lang="ts">
import { computed, ref, watch } from "vue";
import dayjs from "dayjs";
import { ChevronLeft, ChevronRight } from "@lucide/vue";
import { listRecordingFileDates } from "../api";
const props = defineProps<{ date: string; channelId?: string; revision: number }>();
const emit = defineEmits<{ select: [date: string] }>();
const month = ref(dayjs(props.date).startOf("month"));
const marks = ref(new Set<string>());
const failed = ref(false);
const today = () => dayjs().format("YYYY-MM-DD");
const key = computed(() => month.value.format("YYYY-MM"));
const cells = computed(() => {
  const offset = (month.value.day() + 6) % 7;
  return Array.from({ length: Math.ceil((month.value.daysInMonth() + offset) / 7) * 7 }, (_, i) => {
    const d = month.value.add(i - offset, "day");
    return { date: d.format("YYYY-MM-DD"), number: d.date(), other: d.month() !== month.value.month() };
  });
});
watch(
  () => props.date,
  date => {
    month.value = dayjs(date).startOf("month");
  }
);
watch(
  [key, () => props.channelId, () => props.revision],
  async ([, channelId], _, onCleanup) => {
    let stale = false;
    onCleanup(() => {
      stale = true;
    });
    marks.value = new Set();
    failed.value = false;
    if (!channelId) return;
    try {
      const { data } = await listRecordingFileDates({
        channelId,
        startDate: month.value.format("YYYY-MM-DD"),
        endDate: month.value.add(1, "month").format("YYYY-MM-DD")
      });
      if (!stale) marks.value = new Set(data.dates);
    } catch {
      if (!stale) failed.value = true;
    }
  },
  { immediate: true }
);
</script>
<template>
  <section class="calendar" aria-label="录像日历">
    <div class="month">
      <button title="上个月" @click="month = month.subtract(1, 'month')"><ChevronLeft :size="15" /></button>
      <strong>{{ month.format("YYYY 年 M 月") }}</strong>
      <button title="下个月" :disabled="key >= today().slice(0, 7)" @click="month = month.add(1, 'month')">
        <ChevronRight :size="15" />
      </button>
      <button
        class="today"
        @click="
          month = dayjs().startOf('month');
          emit('select', today());
        "
      >
        今天
      </button>
    </div>
    <div class="days">
      <span v-for="label in '一二三四五六日'" :key="label">{{ label }}</span>
      <button
        v-for="cell in cells"
        :key="cell.date"
        :aria-label="cell.date + (marks.has(cell.date) ? ' 有录像' : '')"
        :data-date="cell.date"
        :disabled="cell.date > today()"
        :aria-pressed="date === cell.date"
        :class="{ outside: cell.other }"
        @click="emit('select', cell.date)"
      >
        {{ cell.number }}<i v-if="marks.has(cell.date)" class="recording-date-dot" />
      </button>
    </div>
    <small v-if="failed">日期标记加载失败，仍可按日查询</small
    ><small v-else-if="channelId"><i class="recording-date-dot" />有录像</small>
  </section>
</template>
<style scoped>
.calendar {
  flex: none;
  padding: 10px 12px;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--uvp-text-primary);
  border-top: 1px solid var(--uvp-panel-border);
}
.month,
.calendar button,
small {
  display: flex;
  gap: 5px;
  align-items: center;
  justify-content: center;
}
.month {
  margin-bottom: 6px;
  font-size: 13px;
  white-space: nowrap;
}
.calendar button {
  position: relative;
  width: 26px;
  height: clamp(24px, 3.15vh, 34px);
  padding: 0;
  color: inherit;
  cursor: pointer;
  background: none;
  border: none;
  border-radius: 6px;
}
.calendar button:hover:not(:disabled),
.calendar .today {
  color: var(--uvp-brand);
  background: var(--uvp-brand-soft);
}
.month .today {
  width: 42px;
  height: 24px;
  margin-left: auto;
  font-size: 12px;
}
.days {
  display: grid;
  grid-template-columns: repeat(7, 1fr);
  gap: 1px;
  justify-items: center;
}
.days span,
small {
  font-size: 11px;
  line-height: 21px;
  color: var(--uvp-text-tertiary);
}
.days button {
  padding-bottom: 3px;
}
.days button.outside,
.calendar button:disabled {
  opacity: 0.38;
}
.calendar button:disabled {
  cursor: default;
}
.days button[aria-pressed="true"],
.days button[aria-pressed="true"]:hover:not(:disabled) {
  color: var(--uvp-solid-text);
  background: var(--uvp-solid-bg);
  opacity: 1;
}
.recording-date-dot {
  width: 4px;
  height: 4px;
  background: var(--uvp-brand);
  border-radius: 50%;
}
.days i {
  position: absolute;
  bottom: 2px;
}
[aria-pressed="true"] i {
  background: currentColor;
}

@media (height <= 770px) {
  .calendar {
    padding-block: 5px;
  }
  .month {
    margin-bottom: 1px;
  }
  small {
    line-height: 14px;
  }
}
</style>
