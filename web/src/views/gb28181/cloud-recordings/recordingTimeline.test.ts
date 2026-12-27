import { describe, expect, it } from "vitest";
import { dayBounds, duration, interval, locate, orderedSegments, recordingEndTime } from "./recordingTimeline";
import type { RecordingFile } from "./api";

const day = dayBounds("2026-12-26");
function record(id: string, minutes: number, availability: RecordingFile["availability"] = "available") {
  return {
    id,
    startTime: new Date(day.start + minutes * 60000).toISOString(),
    timeLen: 1800,
    endTime: null,
    availability
  } as RecordingFile;
}
describe("云端录像时间定位", () => {
  it("按本地自然日查询并使用次日零点作为排他上界", () => {
    expect(new Date(day.start).getHours()).toBe(0);
    expect(new Date(day.end).getDate()).toBe(27);
    expect(new Date(day.end).getHours()).toBe(0);
    expect(duration(3605)).toBe("01:00:05");
  });
  it("相邻片段交界归到下一段，不跨空档猜测录像", () => {
    const files = [record("1", -20), record("2", 10), record("3", 55)];
    expect(locate(files, day.start)?.id).toBe("1");
    expect(locate(files, day.start + 10 * 60000)?.id).toBe("2");
    expect(locate(files, day.start + 40 * 60000)).toBeUndefined();
  });
  it("重叠时播放可用副本，区分不可用与无录像", () => {
    const offline = record("1", 0, "node_offline"),
      ok = record("2", 5);
    expect(locate([offline, ok], day.start)).toBe(offline);
    expect(locate([offline, ok], day.start + 6 * 60000)).toBe(ok);
  });
  it("按精确起止时刻定位，元数据不完整的文件只留在列表", () => {
    const partial = { ...record("p", 0), timeLen: null };
    expect(recordingEndTime(partial)).toBeNull();
    expect(locate([partial], day.start)).toBeUndefined();
    const ended = { ...record("1", 0), endTime: new Date(day.start + 12000).toISOString() };
    expect(interval(ended).end).toBe(day.start + 12000);
    expect(locate([ended], day.start + 12000)).toBeUndefined();
  });
  it("分页合并保留大整数 ID，空时间排到最后", () => {
    const a = record("9007199254740993", 100),
      b = record("9007199254740992", 100);
    expect(orderedSegments([{ ...a, id: "3", startTime: null }, a, b, a]).map(f => f.id)).toEqual([b.id, a.id, "3"]);
  });
});
