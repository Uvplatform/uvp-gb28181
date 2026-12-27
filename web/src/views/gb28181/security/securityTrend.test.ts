import { describe, expect, it } from "vitest";
import { buildSecurityTrend } from "./securityTrend";

describe("buildSecurityTrend", () => {
  it.each([
    ["1h", 60, 1],
    ["24h", 289, 5],
    ["7d", 169, 60]
  ] as const)(
    "preserves the complete %s timeline across midnight, independent of the browser clock",
    (period, length, minutes) => {
      const buckets = Array.from({ length }, (_, i) => ({
        bucketAt: new Date(2026, 11, 26, 23, 45 + i * minutes).toISOString(),
        detected: i === 0 ? 37 : i === length - 1 ? 21 : 0,
        banned: i === 0 ? 1 : 0
      }));
      const result = buildSecurityTrend(buckets, period);
      expect(result.hasData).toBe(true);
      const detected = result.points.filter(point => point.series === "识别");
      const banned = result.points.filter(point => point.series === "封禁");
      expect(detected.map(point => point.value)).toEqual(buckets.map(bucket => bucket.detected));
      expect(banned.map(point => point.value)).toEqual(buckets.map(bucket => bucket.banned));
      expect(new Set(detected.map(point => point.time)).size).toBe(length);
      expect(detected[0].time).toBe(period === "1h" ? "23:45" : "12/26 23:45");
    }
  );
  it("distinguishes empty periods without fabricating counts", () => {
    expect(buildSecurityTrend([], "24h").hasData).toBe(false);
    const zero = buildSecurityTrend([{ bucketAt: "2026-12-27T08:00:00Z", detected: 0, banned: 0 }], "24h");
    expect(zero.hasData).toBe(false);
    expect(zero.points.map(point => point.value)).toEqual([0, 0]);
  });
});
