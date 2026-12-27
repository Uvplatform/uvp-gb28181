import dayjs from "dayjs";
import type { RecordingFile } from "./api";
import { availabilityPresentation } from "./recordingState";

export type PlaybackRequest = Pick<RecordingFile, "channelId" | "channelName" | "channelCode" | "deviceId"> & {
  file?: RecordingFile;
  day?: string;
};

export function recordingEndTime(record: Pick<RecordingFile, "startTime" | "endTime" | "timeLen">) {
  if (record.endTime) return record.endTime;
  if (!record.startTime || record.timeLen == null || record.timeLen < 0) return null;
  const end = Date.parse(record.startTime) + record.timeLen * 1000;
  return Number.isFinite(end) ? new Date(end).toISOString() : null;
}

export function dayBounds(date: string) {
  const start = dayjs(date).startOf("day");
  return { start: start.valueOf(), end: start.add(1, "day").valueOf() };
}

export function clock(ms: number) {
  return dayjs(ms).format("HH:mm:ss");
}
export function duration(seconds: number) {
  if (!Number.isFinite(seconds) || seconds < 0) return "--:--:--";
  return [seconds / 3600, (seconds % 3600) / 60, seconds % 60].map(n => String(Math.floor(n)).padStart(2, "0")).join(":");
}
export function playable(file: RecordingFile) {
  return availabilityPresentation(file.availability).canAccess;
}
export function interval(file: RecordingFile) {
  return { start: Date.parse(file.startTime || ""), end: Date.parse(recordingEndTime(file) || "") };
}
export function orderedSegments(files: RecordingFile[]) {
  return [...new Map(files.map(f => [f.id, f])).values()].sort(
    (a, b) =>
      (Date.parse(a.startTime || "") || Infinity) - (Date.parse(b.startTime || "") || Infinity) ||
      a.id.localeCompare(b.id, "en", { numeric: true })
  );
}
export function locate(files: RecordingFile[], ms: number) {
  // 时间区间左闭右开。重叠时优先选择可访问的文件，不让失效副本遮住可播放的副本。
  const hits = files.filter(file => {
    const { start, end } = interval(file);
    return start <= ms && end > ms;
  });
  return hits.find(playable) ?? hits[0];
}
