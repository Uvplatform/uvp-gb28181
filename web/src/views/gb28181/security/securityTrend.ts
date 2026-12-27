import type { SecurityTrendBucket, SecurityTrendPeriod } from "@/api/gb28181-security";

export interface SecurityTrendPoint {
  time: string;
  value: number;
  series: "识别" | "封禁";
}

// The server owns the rolling window, including empty minutes and the current partial bucket.
export function buildSecurityTrend(buckets: SecurityTrendBucket[], period: SecurityTrendPeriod) {
  const points: SecurityTrendPoint[] = [];
  for (const bucket of buckets) {
    const date = new Date(bucket.bucketAt);
    const clock = `${pad(date.getHours())}:${pad(date.getMinutes())}`;
    const time = period === "1h" ? clock : `${pad(date.getMonth() + 1)}/${pad(date.getDate())} ${clock}`;
    points.push({ time, value: bucket.detected, series: "识别" }, { time, value: bucket.banned, series: "封禁" });
  }
  return { points, hasData: points.some(point => point.value > 0) };
}

function pad(value: number) {
  return String(value).padStart(2, "0");
}
