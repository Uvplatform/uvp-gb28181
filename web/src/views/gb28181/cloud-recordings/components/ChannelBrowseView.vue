<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onDeactivated, onActivated, ref, shallowRef, watch } from "vue";
import { useEventListener, useFullscreen, useResizeObserver } from "@vueuse/core";
import dayjs from "dayjs";
import {
  ArrowDownWideNarrow,
  ArrowUpNarrowWide,
  AudioLines,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  CircleAlert,
  CirclePlay,
  Download,
  Info,
  LoaderCircle,
  Maximize,
  Minimize,
  PanelLeftOpen,
  PanelLeftClose,
  PanelRightOpen,
  PanelRightClose,
  Pause,
  Play,
  RefreshCw,
  RotateCcw,
  RotateCw,
  SkipBack,
  SkipForward,
  Star,
  Video,
  Volume2,
  VolumeX
} from "@lucide/vue";
import { hasPermission } from "@/hooks/usePermission";
import ChannelSourceTree from "../../components/channel-tree/ChannelSourceTree.vue";
import type { ChannelVO } from "../../device-mgmt/api";
import { listRecordingFiles, type RecordingFile } from "../api";
import { availabilityPresentation, recordingErrorPresentation } from "../recordingState";
import {
  clock,
  dayBounds,
  duration,
  interval,
  locate,
  orderedSegments,
  playable,
  type PlaybackRequest
} from "../recordingTimeline";
import { recordingDownloadCoordinator } from "../recordingDownloadService";
import { useCloudPlayback } from "../useCloudPlayback";
import RecordingCalendar from "./RecordingCalendar.vue";
import RecordingTimeline from "./RecordingTimeline.vue";

const props = defineProps<{ request?: PlaybackRequest }>();
const emit = defineEmits<{ detail: [id: string]; files: []; remember: [context: PlaybackRequest] }>();
const root = ref<HTMLElement>();
const stage = ref<HTMLElement>();
const tree = ref<InstanceType<typeof ChannelSourceTree>>();
const list = ref<HTMLElement>();
const { isFullscreen, toggle: toggleFull } = useFullscreen(stage);
const selected = shallowRef<PlaybackRequest>();
const treeChannel = shallowRef<ChannelVO>();
const channelTitle = computed(() => selected.value?.channelName || selected.value?.channelCode || "选择通道");
const reveal = computed(() => {
  const id = Number(selected.value?.channelId);
  return !treeChannel.value && Number.isSafeInteger(id) && id > 0
    ? { channelId: id, deviceCode: selected.value?.deviceId }
    : null;
});
const canDownload = computed(() => hasPermission("gb28181:recording:download"));
const canFavorite = computed(() => hasPermission("gb28181:channel-favorite:manage"));
const today = () => dayjs().format("YYYY-MM-DD");
const date = ref(today());
const bounds = computed(() => dayBounds(date.value));
const revision = ref(0);
const segments = shallowRef<RecordingFile[]>([]);
const loading = ref(false);
const queryError = ref("");
const desc = ref(false);
const continuous = ref(true);
const showTree = ref(true);
const showList = ref(true);
const narrow = ref(false);
const mobile = ref(false);
const {
  video,
  source,
  current,
  position,
  elapsed,
  length,
  loading: authorizing,
  error: playerError,
  playing,
  muted,
  speed,
  reset,
  retry,
  fail,
  ready,
  update,
  play,
  pause,
  toggle,
  rate
} = useCloudPlayback();
const gap = ref("");
const ordered = computed(() => (desc.value ? [...segments.value].reverse() : segments.value));
const index = computed(() => segments.value.findIndex(f => f.id === current.value?.id));
const previous = computed(() =>
  segments.value.findLast((f, i) => playable(f) && (index.value >= 0 ? i < index.value : interval(f).end <= position.value))
);
const next = computed(() =>
  segments.value.find((f, i) => playable(f) && (index.value >= 0 ? i > index.value : interval(f).start > position.value))
);
const first = computed(() => segments.value.find(playable));
const selectedFile = computed(() => current.value || (!gap.value ? first.value : undefined));
const missingTimes = computed(() =>
  segments.value.some(f => {
    const { start, end } = interval(f);
    return !(end > start);
  })
);
const availableHint = computed(() =>
  !selected.value
    ? "从左侧设备树选择一路通道"
    : loading.value
      ? "正在查询云端录像"
      : queryError.value ||
        (!segments.value.length
          ? "当天没有录像"
          : gap.value || (!first.value ? "当天暂无可播放的片段" : "选择录像片段或点击时间轴回放"))
);
const pageSize = 200;
let controller: AbortController | undefined;
let nextPage = 1;
const more = ref(false);
const loadingMore = ref(false);
const partialError = ref("");

let alive = true;
useResizeObserver(root, entries => {
  const width = entries[0]?.contentRect.width;
  if (!width) return;
  const tiny = width <= 680;
  if (mobile.value !== tiny) {
    mobile.value = tiny;
    showTree.value = !tiny || !selected.value;
  }
  const compact = width < 900 && !tiny;
  if (narrow.value !== compact) {
    narrow.value = compact;
    showList.value = !compact;
  }
});
function revealCurrent() {
  void nextTick(() => {
    const container = list.value;
    const row = container?.querySelector<HTMLElement>(".selected");
    if (container && row) container.scrollTop = row.offsetTop - (container.clientHeight - row.offsetHeight) / 2;
  });
}
watch([current, desc, showList], revealCurrent);
function selectFile(file?: RecordingFile, ms?: number) {
  if (!file || !playable(file) || !alive) return;
  gap.value = "";
  const start = interval(file).start;
  play(file, ms ?? (Number.isFinite(start) ? Math.max(start, bounds.value.start) : bounds.value.start));
  if (narrow.value) showList.value = false;
}
function seek(value: number) {
  if (!selected.value || loading.value) return;
  const ms = Math.max(bounds.value.start, Math.min(bounds.value.end - 1, value));
  const file = locate(segments.value, ms);
  if (file && playable(file)) {
    selectFile(file, ms);
    return;
  }
  reset();
  position.value = ms;
  gap.value = file
    ? availabilityPresentation(file.availability).label
    : more.value || missingTimes.value
      ? "当前时刻没有已定位的片段"
      : "当前时刻没有录像";
}
function ended() {
  playing.value = false;
  if (alive && continuous.value && next.value) selectFile(next.value);
}
function handleSelectChannel(c: ChannelVO) {
  treeChannel.value = c;
  selected.value = {
    channelId: String(c.id),
    channelName: c.name || c.alias || "",
    channelCode: c.channelId,
    deviceId: c.deviceId
  };
  if (mobile.value) showTree.value = false;
  void query();
}
function changeDate(value: string) {
  date.value = value;
  if (mobile.value && selected.value) showTree.value = false;
  void query();
}
function moveDay(by: number) {
  changeDate(dayjs(date.value).add(by, "day").format("YYYY-MM-DD"));
}
function reload() {
  revision.value++;
  void query();
}
function stopQuery() {
  controller?.abort();
  controller = undefined;
  loading.value = false;
  loadingMore.value = false;
}
async function query(target?: RecordingFile) {
  stopQuery();
  reset();
  gap.value = "";
  position.value = bounds.value.start;
  segments.value = [];
  queryError.value = "";
  partialError.value = "";
  more.value = false;
  nextPage = 1;
  if (!selected.value || !alive) return;
  controller = new AbortController();
  const { signal } = controller;
  loading.value = true;
  // 列表接口按开始时间过滤，取零点前最后一段，保留延续到当天的部分。
  const before = listRecordingFiles(
    { channelId: selected.value.channelId, page: 1, pageSize: 1, end: new Date(bounds.value.start).toISOString() },
    signal
  )
    .then(res => res.data.list?.[0])
    .catch(() => {
      if (!signal.aborted) partialError.value = "跨日片段查询失败";
      return undefined;
    });
  try {
    const [, prior] = await Promise.all([loadPages(signal), before]);
    if (signal.aborted) return;
    const rows = segments.value.slice();
    if (prior && interval(prior).start < bounds.value.start && interval(prior).end > bounds.value.start) rows.push(prior);
    // 从全量台账跳入的文件可能位于后续页，保留原文件 ID，不按时间猜测同秒副本。
    if (target) rows.push(target);
    segments.value = orderedSegments(rows);
    const file = target && segments.value.find(f => f.id === target.id);
    if (file) selectFile(file);
    else if (first.value) position.value = Math.max(bounds.value.start, interval(first.value).start || bounds.value.start);
  } catch (e) {
    if (!signal.aborted) {
      if (target) {
        segments.value = [target];
        partialError.value = "相邻录像加载失败";
        selectFile(target);
      } else queryError.value = recordingErrorPresentation(e);
    }
  } finally {
    if (!signal.aborted) loading.value = false;
  }
}
async function loadPages(signal: AbortSignal) {
  if (!selected.value) return;
  const params = {
    channelId: selected.value.channelId,
    start: new Date(bounds.value.start).toISOString(),
    end: new Date(bounds.value.end).toISOString()
  };
  const rows = segments.value.slice();
  // 限制每批请求，短分片密集时允许手动继续加载，绝不将缺页标为无录像。
  for (let i = 0; i < 10; i++) {
    try {
      const { data } = await listRecordingFiles({ ...params, page: nextPage, pageSize }, signal);
      if (signal.aborted) return;
      rows.push(...data.list);
      more.value = data.list.length > 0 && nextPage * (data.pageSize || pageSize) < data.total;
      nextPage++;
      if (!more.value) break;
    } catch (e) {
      if (signal.aborted) return;
      if (nextPage === 1) throw e;
      more.value = true;
      partialError.value = recordingErrorPresentation(e);
      break;
    }
  }
  segments.value = orderedSegments(rows);
}
async function loadEarlier() {
  if (!controller || loadingMore.value) return;
  const { signal } = controller;
  loadingMore.value = true;
  partialError.value = "";
  try {
    await loadPages(signal);
  } finally {
    if (!signal.aborted) loadingMore.value = false;
  }
}
function download(file?: RecordingFile) {
  if (file && playable(file) && canDownload.value)
    void recordingDownloadCoordinator.enqueue({ fileId: file.id, fileName: file.fileName || "recording-" + file.id + ".mp4" });
}
function fileSize(n: number | null) {
  if (n == null || n < 0) return "--";
  if (n >= 1024 ** 3) return (n / 1024 ** 3).toFixed(2) + " GB";
  if (n >= 1024 ** 2) return (n / 1024 ** 2).toFixed(1) + " MB";
  return Math.ceil(n / 1024) + " KB";
}
function label(file: RecordingFile) {
  const { start, end } = interval(file);
  if (!Number.isFinite(start)) return "时间待完善";
  const from = (start < bounds.value.start ? "昨日 " : "") + clock(start);
  return from + " – " + (Number.isFinite(end) ? (end >= bounds.value.end ? "次日 " : "") + clock(end) : "未知结束");
}
function gapLabel(i: number) {
  if (!i) return "";
  const a = ordered.value[i - 1],
    b = ordered.value[i];
  const ms = desc.value ? interval(a).start - interval(b).end : interval(b).start - interval(a).end;
  return ms >= 60000 ? "间隔 " + Math.floor(ms / 60000) + " 分钟" : "";
}
function shortcut(e: KeyboardEvent) {
  if (!alive || e.ctrlKey || e.altKey || e.metaKey || e.defaultPrevented) return;
  if (
    (e.target as HTMLElement)?.closest?.("input,select,textarea,button,[contenteditable=true],[role=dialog]") ||
    document.querySelector(".arco-modal-wrapper:not([style*='display: none']),.arco-drawer-wrapper")
  )
    return;
  if (e.key === " ") {
    e.preventDefault();
    if (current.value) toggle();
    else if (!gap.value) selectFile(first.value);
  }
  if (current.value && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
    e.preventDefault();
    seek(position.value + (e.key === "ArrowLeft" ? -10000 : 10000));
  }
  if (e.key.toLowerCase() === "f") void toggleFull();
}
useEventListener(window, "keydown", shortcut);
// 主页面通过 v-if 切换视图，退出回放时释放播放器和目录轮询，只保留通道和日期。
if (props.request) {
  const { file, day, ...channel } = props.request;
  selected.value = channel;
  date.value = file?.startTime ? dayjs(file.startTime).format("YYYY-MM-DD") : day || today();
  void query(file);
}
onDeactivated(() => {
  alive = false;
  stopQuery();
  pause();
});
onActivated(() => {
  if (!alive && selected.value && !segments.value.length) {
    alive = true;
    void query();
  }
  alive = true;
});
onBeforeUnmount(() => {
  alive = false;
  stopQuery();
  if (selected.value) emit("remember", { ...selected.value, day: date.value });
});
</script>
<template>
  <div ref="root" class="channel-browse" data-testid="channel-browse" :class="{ mobile, narrow }">
    <button v-if="mobile && showTree" class="tree-mask" aria-label="关闭通道目录" @click="showTree = false" />
    <aside v-show="showTree" class="channel-browse__tree">
      <ChannelSourceTree
        media-use="record"
        preference-scope="cloud-recordings"
        ref="tree"
        :selected-channel-id="Number(selected?.channelId) || null"
        :reveal-channel="reveal"
        allow-offline-select
        @select="handleSelectChannel"
      />
      <RecordingCalendar :date="date" :channel-id="selected?.channelId" :revision="revision" @select="changeDate" />
    </aside>
    <section class="channel-browse__body">
      <header class="heading">
        <button :title="showTree ? '收起通道目录' : '展开通道目录'" @click="showTree = !showTree">
          <component :is="showTree ? PanelLeftClose : PanelLeftOpen" :size="16" />
        </button>
        <strong :title="channelTitle">{{ channelTitle }}</strong>
        <button
          v-if="canFavorite && treeChannel"
          title="添加到收藏组"
          @click="tree?.openFavoriteDialogForChannels([treeChannel])"
        >
          <Star :size="16" />
        </button>
        <div class="date">
          <button title="前一天" @click="moveDay(-1)"><ChevronLeft :size="15" /></button>
          <button title="打开录像日历" @click="showTree = true">
            <CalendarDays :size="15" />{{ date }}<span>周{{ "日一二三四五六"[dayjs(date).day()] }}</span>
          </button>
          <button title="后一天" :disabled="date >= today()" @click="moveDay(1)"><ChevronRight :size="15" /></button>
        </div>
        <div class="spacer" />
        <button title="重新查询当天录像" data-testid="channel-browse-query" :disabled="!selected || loading" @click="reload">
          <RefreshCw :size="15" />
        </button>
        <button class="action" title="录像详情" :disabled="!current" @click="current && emit('detail', current.id)">
          <Info :size="15" /><span>录像详情</span>
        </button>
        <button class="action primary" title="下载当前片段" :disabled="!current || !canDownload" @click="download(current)">
          <Download :size="15" /><span>下载当前片段</span>
        </button>
        <button
          v-if="!showList && !mobile"
          title="打开录像片段"
          @click="
            showList = true;
            revealCurrent();
          "
        >
          <PanelRightOpen :size="16" />
        </button>
      </header>
      <div class="middle">
        <div ref="stage" class="stage" data-testid="channel-browse-stage">
          <video
            v-if="source"
            ref="video"
            :key="source"
            :src="source"
            :muted="muted"
            playsinline
            preload="metadata"
            data-testid="channel-browse-video"
            @loadedmetadata="ready"
            @timeupdate="update"
            @error="fail"
            @ended="ended"
            @playing="playing = true"
            @pause="playing = false"
            @click="toggle"
            @dblclick="toggleFull"
          />
          <div v-if="!source || authorizing" class="placeholder">
            <component
              :is="loading || authorizing ? LoaderCircle : queryError || playerError ? CircleAlert : Video"
              :size="36"
              :class="{ spin: loading || authorizing }"
            />
            <span :data-testid="queryError ? 'channel-browse-error' : 'channel-browse-hint'">{{
              authorizing ? "正在申请播放权限" : playerError || availableHint
            }}</span>
            <button v-if="playerError || queryError" @click="playerError ? retry() : reload()">重试</button>
            <button v-else-if="!selected" @click="mobile ? (showTree = true) : emit('files')">
              {{ mobile ? "选择通道" : "查看录像文件" }}
            </button>
            <button v-else-if="!loading && !authorizing && first" @click="selectFile(gap && next ? next : first)">
              {{ gap && next ? "跳至下一段" : "播放首段" }} {{ label(gap && next ? next : first) }}
            </button>
          </div>
          <span v-if="current" class="osd" data-testid="channel-browse-current">{{
            current.startTime ? dayjs(position).format("YYYY-MM-DD HH:mm:ss") : current.fileName
          }}</span>
          <div class="transport">
            <button title="上一段" :disabled="!previous" @click="selectFile(previous)"><SkipBack :size="17" /></button>
            <button title="后退 10 秒" :disabled="!current" @click="seek(position - 10000)"><RotateCcw :size="18" /></button>
            <button
              class="play"
              :title="playing ? '暂停' : '播放'"
              :disabled="!selectedFile"
              @click="current ? toggle() : selectFile(first)"
            >
              <component :is="playing ? Pause : Play" :size="17" fill="currentColor" />
            </button>
            <button title="前进 10 秒" :disabled="!current" @click="seek(position + 10000)"><RotateCw :size="18" /></button>
            <button title="下一段" :disabled="!next" @click="selectFile(next)"><SkipForward :size="17" /></button>
            <small v-if="current">{{ duration(elapsed) }} / {{ duration(length) }}</small>
            <div class="spacer" />
            <select :value="speed" aria-label="播放速度" @change="rate(Number(($event.target as HTMLSelectElement).value))">
              <option v-for="s in [0.5, 1, 1.5, 2, 4, 8]" :key="s" :value="s">{{ s }}×</option>
            </select>
            <button :title="muted ? '开启声音' : '静音'" @click="muted = !muted">
              <component :is="muted ? VolumeX : Volume2" :size="18" />
            </button>
            <button :title="isFullscreen ? '退出全屏' : '全屏'" @click="toggleFull">
              <component :is="isFullscreen ? Minimize : Maximize" :size="18" />
            </button>
          </div>
        </div>
        <aside v-show="showList || mobile" class="rail" data-testid="channel-browse-segments">
          <div class="rail-head">
            <strong>录像片段</strong
            ><small data-testid="channel-browse-summary">{{ segments.length }}{{ more ? "+" : "" }}</small>
            <div class="spacer" />
            <button :title="desc ? '按时间升序' : '按时间降序'" @click="desc = !desc">
              <component :is="desc ? ArrowDownWideNarrow : ArrowUpNarrowWide" :size="16" />
            </button>
            <button v-if="!mobile" title="收起录像片段" @click="showList = false"><PanelRightClose :size="16" /></button>
          </div>
          <div v-if="partialError || more || missingTimes" class="notice">
            {{ partialError || (missingTimes ? "部分时间待完善，仅在列表显示" : "")
            }}<button v-if="more" :disabled="loadingMore" @click="loadEarlier">
              {{ loadingMore ? "加载中…" : "加载更早片段" }}
            </button>
          </div>
          <div ref="list" class="segments" v-memo="[ordered, current, canDownload, date]">
            <template v-for="(record, i) in ordered" :key="record.id">
              <div v-if="gapLabel(i)" class="gap">{{ gapLabel(i) }}</div>
              <div class="segment" :class="{ selected: current?.id === record.id }">
                <button
                  class="segment-main"
                  :title="label(record)"
                  :data-testid="'channel-segment-' + i"
                  :disabled="!playable(record)"
                  :aria-current="current?.id === record.id"
                  @click="selectFile(record)"
                >
                  <component
                    :is="!playable(record) ? CircleAlert : current?.id === record.id ? AudioLines : CirclePlay"
                    :size="16"
                  />
                  <span
                    >{{ label(record)
                    }}<small
                      >{{
                        playable(record) ? duration(record.timeLen ?? -1) : availabilityPresentation(record.availability).label
                      }}
                      · {{ fileSize(record.fileSize) }}</small
                    ></span
                  >
                </button>
                <button
                  title="下载片段"
                  :data-testid="'channel-download-' + i"
                  :disabled="!canDownload || !playable(record)"
                  @click="download(record)"
                >
                  <Download :size="15" />
                </button>
              </div>
            </template>
            <div v-if="!segments.length" class="no-results">{{ loading ? "查询中…" : selected ? "暂无片段" : "未选择通道" }}</div>
          </div>
          <label class="rail-foot">连续播放<input v-model="continuous" type="checkbox" role="switch" /></label>
        </aside>
      </div>
      <RecordingTimeline
        :date="date"
        :files="segments"
        :selected="current?.id"
        :position="position"
        :incomplete="more || !!partialError || missingTimes"
        @seek="seek"
      />
    </section>
  </div>
</template>
<style scoped lang="scss">
.channel-browse {
  --edge: var(--uvp-list-panel-border);
  --muted: var(--uvp-text-tertiary);

  position: relative;
  display: flex;
  flex: 1;
  gap: 12px;
  min-height: 0;
  color: var(--uvp-text-primary);
  container-type: inline-size;
}
.channel-browse__tree,
.channel-browse__body {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
  background: var(--uvp-panel-bg);
  border: 1px solid var(--edge);
  border-radius: 12px;
}
.channel-browse__tree {
  flex: none;
  width: clamp(232px, 19cqw, 285px);
}
.channel-browse__body {
  flex: 1;
  min-width: 0;
}
.channel-browse__tree :deep(.tree-views) {
  margin: 6px;
}
.channel-browse__tree :deep(.tree-views button) {
  gap: 2px;
  height: 24px;
  padding: 0;
}
.channel-browse__tree :deep(.tree-head) {
  gap: 4px;
  padding: 0 7px;
}
.channel-browse__tree :deep(.tree-summary) {
  gap: 4px;
  font-size: 10px;
}
.channel-browse__tree :deep(.tree-title svg) {
  display: none;
}
.channel-browse__tree :deep(.tree-title) {
  font-size: 13px;
}
.spacer {
  flex: 1;
}
.heading,
.date,
.transport,
.rail-head,
.rail-foot,
.segment,
.channel-browse__body button {
  display: flex;
  gap: 6px;
  align-items: center;
}
.channel-browse__body button {
  justify-content: center;
  min-width: 26px;
  min-height: 26px;
  padding: 0 4px;
  font: inherit;
  color: inherit;
  white-space: nowrap;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 6px;
  &:hover:not(:disabled) {
    color: var(--uvp-brand);
    background: var(--uvp-brand-soft);
  }
  &:disabled {
    cursor: default;
    opacity: 0.46;
  }
}
.heading {
  flex: none;
  height: 52px;
  padding: 0 13px;
  font-size: 13px;
  color: var(--uvp-text-secondary);
  border-bottom: 1px solid var(--edge);
}
.heading strong {
  flex-shrink: 1;
  min-width: 0;
  max-width: 38%;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 16px;
  color: var(--uvp-text-primary);
  white-space: nowrap;
}
.heading .action {
  height: 32px;
  padding: 0 10px;
  background: var(--uvp-search-control-bg);
  border: 1px solid var(--uvp-search-secondary-btn-border);
}
.heading .primary,
.heading .primary:hover:not(:disabled) {
  color: var(--uvp-solid-text);
  background: var(--uvp-solid-bg);
  border-color: transparent;
}
.date {
  gap: 1px;
  padding-left: 6px;
  border-left: 1px solid var(--edge);
}
.date span {
  font-size: 12px;
  color: var(--muted);
}
.middle {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
}
.stage {
  position: relative;
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: center;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  color: white;
  background: #09111e;
  container-type: inline-size;
}
.stage video {
  width: 100%;
  height: 100%;
  cursor: pointer;
  object-fit: contain;
}
.osd {
  position: absolute;
  top: 12px;
  left: 14px;
  padding: 4px 8px;
  font:
    500 13px/1.4 ui-monospace,
    monospace;
  pointer-events: none;
  background: #0a142677;
  border-radius: 5px;
}
.placeholder {
  display: flex;
  flex-direction: column;
  gap: 13px;
  align-items: center;
  justify-content: center;
  padding: 0 10px 34px;
  font-size: 13px;
  color: #bdcce0;
  text-align: center;
}
.placeholder button {
  padding: 4px 12px;
  color: white;
  background: #213450;
}
.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
.transport {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  gap: 10px;
  padding: 40px 15px 12px;
  font-variant-numeric: tabular-nums;
  pointer-events: none;
  background: linear-gradient(transparent, #030b18d9);
}
.transport button,
.transport select {
  pointer-events: auto;
}
.transport .play {
  width: 32px;
  height: 32px;
  color: #172438;
  background: white;
  border-radius: 50%;
}
.transport select {
  font: inherit;
  color: white;
  cursor: pointer;
  background: transparent;
  border: 0;
}
.transport option {
  background: #10213a;
}
.transport small {
  font-size: 12px;
}
.rail {
  display: flex;
  flex: none;
  flex-direction: column;
  width: clamp(226px, 19cqw, 282px);
  min-height: 0;
  background: var(--uvp-panel-bg);
}
.rail-head,
.rail-foot {
  flex: none;
  gap: 4px;
  height: 43px;
  padding: 0 10px 0 15px;
  border-bottom: 1px solid var(--edge);
}
.rail-head small,
.rail-head button,
.segment button:last-child {
  color: var(--muted);
}
.rail-head small {
  padding: 1px 6px;
  background: var(--uvp-list-toolbar-bg);
  border-radius: 4px;
}
.rail-foot {
  justify-content: space-between;
  height: 40px;
  padding-right: 16px;
  font-size: 13px;
  color: var(--uvp-text-secondary);
  cursor: pointer;
  border: 0;
  border-top: 1px solid var(--edge);
}
.rail-foot input {
  width: 30px;
  height: 17px;
  padding: 2px;
  appearance: none;
  cursor: pointer;
  background: var(--uvp-scrollbar-thumb);
  border: 0;
  border-radius: 12px;
}
.rail-foot input:checked {
  background: var(--uvp-solid-bg);
}
.rail-foot input::before {
  display: block;
  width: 13px;
  height: 13px;
  content: "";
  background: white;
  border-radius: 50%;
}
.rail-foot input:checked::before {
  transform: translateX(13px);
}
.segments {
  position: relative;
  flex: 1;
  min-height: 0;
  padding: 3px 6px;
  overflow: auto;
  scrollbar-width: thin;
}
.segment {
  gap: 1px;
  padding: 0 3px;
  margin: 2px 0;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  border-radius: 7px;
}
.segment .segment-main {
  flex: 1;
  gap: 7px;
  justify-content: flex-start;
  min-width: 0;
  height: 60px;
  text-align: left;
}
.segment-main svg {
  flex: none;
  color: var(--muted);
}
.segment-main span {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 500;
}
.segment-main small {
  display: block;
  margin-top: 4px;
  font-size: 12px;
  font-weight: 400;
  color: var(--muted);
}
.segment.selected,
.segment:hover {
  background: var(--uvp-brand-soft);
}
.segment.selected :is(button, svg, small) {
  color: var(--uvp-brand);
}
.channel-browse__body .segment-main:disabled {
  color: var(--muted);
  opacity: 1;
}
.segment-main:disabled small {
  color: var(--uvp-warning);
}
.gap,
.no-results,
.notice {
  padding: 6px 5px;
  font-size: 12px;
  color: var(--muted);
  text-align: center;
}
.gap {
  display: flex;
  gap: 8px;
  align-items: center;
  font-size: 11px;
}
.gap::before,
.gap::after {
  flex: 1;
  content: "";
  border-top: 1px dashed var(--edge);
}
.no-results {
  padding: 35px 5px;
}
.notice button {
  margin: auto;
  color: var(--uvp-brand);
}
.narrow .rail {
  position: absolute;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 4;
  box-shadow: -4px 0 18px #06102138;
}
.tree-mask {
  position: absolute;
  inset: 0;
  z-index: 5;
  background: #00000044;
  border: 0;
}
.mobile .middle {
  display: contents;
}
.mobile .stage {
  flex: none;
  height: clamp(158px, 54cqw, 36vh);
}
.mobile .rail {
  flex: 1;
  order: 3;
  width: 100%;
  border-top: 1px solid var(--edge);
}
.mobile .segment-main {
  height: 44px;
}
.mobile .segment-main small {
  display: inline;
  margin-left: 8px;
}
.mobile .channel-browse__tree {
  position: absolute;
  inset: 0 auto 0 0;
  z-index: 6;
  width: min(285px, calc(100% - 46px));
  overflow-y: auto;
  box-shadow: 6px 0 30px #06102138;
}
.mobile .channel-browse__tree :deep(.playback-source-tree) {
  min-height: 235px;
}
.mobile .heading {
  flex-wrap: wrap;
  gap: 3px;
  height: auto;
  padding: 5px 7px;
}
.mobile .date {
  flex-basis: 100%;
  justify-content: center;
  order: 5;
  border: 0;
}
.mobile .heading strong {
  font-size: 14px;
}
.mobile .heading .action {
  padding: 0 6px;
}

@container (width < 1060px) {
  .heading .action span,
  .date span {
    display: none;
  }
  .heading .action {
    padding: 0 7px;
  }
  .heading {
    gap: 4px;
    padding: 0 9px;
  }
  .heading strong {
    font-size: 14px;
  }
  .date {
    padding-left: 2px;
  }
  .segment {
    font-size: 12px;
  }
}

@container (width < 545px) {
  .transport {
    gap: 4px;
    padding: 20px 6px 8px;
  }
  .transport small {
    display: none;
  }
  .placeholder {
    gap: 6px;
    font-size: 12px;
  }
  .placeholder > svg {
    width: 24px;
    height: 24px;
  }
  .transport button {
    min-width: 23px;
  }
}

@media (height <= 800px) {
  .heading {
    height: 46px;
  }
  .segment .segment-main {
    height: 53px;
  }
  .rail-head,
  .rail-foot {
    height: 36px;
  }
}
</style>
