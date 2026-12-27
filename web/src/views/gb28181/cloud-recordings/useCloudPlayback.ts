import { onBeforeUnmount, ref, shallowRef } from "vue";
import { contentURL, issueRecordingAccess, type RecordingFile } from "./api";
import { createPlaybackRecovery, recordingErrorPresentation } from "./recordingState";
import { interval, playable } from "./recordingTimeline";

/** 一次只保留一个 MP4 播放凭据。换段、离开页签时使所有未完成的请求失效。 */
export function useCloudPlayback() {
  const video = ref<HTMLVideoElement>();
  const source = ref("");
  const current = shallowRef<RecordingFile>();
  const position = ref(Date.now());
  const elapsed = ref(0);
  const length = ref(0);
  const loading = ref(false);
  const error = ref("");
  const playing = ref(false);
  const muted = ref(true);
  const speed = ref(1);
  const recovery = createPlaybackRecovery();
  let generation = 0;
  let autoplay = false;

  function reset() {
    generation++;
    video.value?.pause();
    source.value = "";
    current.value = undefined;
    playing.value = false;
    loading.value = false;
    error.value = "";
    elapsed.value = length.value = 0;
    recovery.reset();
  }
  async function load() {
    const file = current.value;
    if (!file) return;
    const token = ++generation;
    loading.value = true;
    error.value = "";
    source.value = "";
    try {
      const response = await issueRecordingAccess(file.id, "play");
      if (token === generation) source.value = contentURL(file.id, response.data.capability);
    } catch (e) {
      if (token === generation) error.value = recordingErrorPresentation(e);
    } finally {
      if (token === generation) loading.value = false;
    }
  }
  function retry() {
    recovery.reset();
    autoplay = true;
    void load();
  }
  function fail(event?: Event) {
    if ((event && event.target !== video.value) || !source.value) return;
    const decision = recovery.next(elapsed.value);
    if (!decision.retry) {
      error.value = "播放失败，请重试";
      source.value = "";
      playing.value = false;
      return;
    }
    elapsed.value = decision.resumeAt;
    void load();
  }
  async function startVideo() {
    const v = video.value;
    if (!v) return;
    autoplay = true;
    try {
      await v.play();
    } catch (e) {
      if (v !== video.value || (e instanceof DOMException && e.name === "AbortError")) return;
      playing.value = false;
      // 浏览器拦截有声自动播放时保留可点击的首帧。
      if (!(e instanceof DOMException && e.name === "NotAllowedError")) fail();
    }
  }
  function ready(e: Event) {
    const v = video.value;
    if (!v || e.target !== v) return;
    if (Number.isFinite(v.duration)) length.value = v.duration;
    v.playbackRate = speed.value;
    v.muted = muted.value;
    v.currentTime = Math.min(elapsed.value, length.value || Infinity);
    if (autoplay) void startVideo();
  }
  function update(e: Event) {
    const v = video.value;
    if (!v || e.target !== v || !current.value || !Number.isFinite(v.currentTime)) return;
    elapsed.value = v.currentTime;
    const { start } = interval(current.value);
    if (Number.isFinite(start)) position.value = start + elapsed.value * 1000;
  }
  function play(file: RecordingFile, ms: number) {
    if (!playable(file)) return;
    const { start, end } = interval(file);
    const offset = Number.isFinite(start) ? Math.max(0, (ms - start) / 1000) : 0;
    if (current.value?.id === file.id && source.value && video.value) {
      elapsed.value = offset;
      position.value = ms;
      if (video.value.readyState >= 1) video.value.currentTime = offset;
      void startVideo();
      return;
    }
    reset();
    current.value = file;
    position.value = ms;
    elapsed.value = offset;
    length.value = file.timeLen || (end - start) / 1000 || 0;
    autoplay = true;
    void load();
  }
  function pause() {
    autoplay = false;
    video.value?.pause();
    playing.value = false;
  }
  function toggle() {
    if (playing.value) pause();
    else if (error.value) retry();
    else void startVideo();
  }
  function rate(n: number) {
    speed.value = n;
    if (video.value) video.value.playbackRate = n;
  }
  onBeforeUnmount(reset);
  return {
    video,
    source,
    current,
    position,
    elapsed,
    length,
    loading,
    error,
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
  };
}
