import type { ResourcePoint, Volume } from "@/api/resources";

export function bytes(value: number | null | undefined) {
  if (value == null) return "—";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const power = Math.max(0, Math.min(units.length - 1, Math.floor(Math.log2(value || 1) / 10)));
  const n = value / 1024 ** power;
  return n.toFixed(n >= 100 || power === 0 ? 0 : 1) + " " + units[power];
}
export function speed(value: number | undefined) {
  if (value == null) return "—";
  const bits = value * 8;
  const divisor = bits >= 1e9 ? 1e9 : 1e6;
  return (bits / divisor).toFixed(bits / divisor >= 100 ? 0 : 1) + (divisor === 1e9 ? " Gb/s" : " Mb/s");
}
export function used(v?: Volume) {
  return v?.total ? Math.max(0, 100 * (1 - v.free / v.total)) : undefined;
}
export function percent(n: number | null | undefined) {
  return n == null ? "—" : Math.round(n) + "%";
}
export function series(history: ResourcePoint[], read: (point: ResourcePoint) => number | null | undefined) {
  return history.map(p => ({ at: p.at, value: read(p) }));
}
export type Series = ReturnType<typeof series>;
export function paths(rows: Series, end: number, max: number) {
  const segments: string[][] = [];
  let last: number | undefined;
  for (const p of rows) {
    if (p.value == null || p.at < end - 300000) {
      last = undefined;
      continue;
    }
    if (last == null || p.at - last > 6500) segments.push([]);
    const x = 320 * (1 - (end - p.at) / 300000);
    const y = 86 - 84 * Math.min(1, p.value / max);
    segments[segments.length - 1].push(x.toFixed(2) + " " + y.toFixed(2));
    last = p.at;
  }
  return segments.map(points => {
    const line = "M" + points.join(" L");
    const start = points[0].split(" ")[0],
      finish = points[points.length - 1].split(" ")[0];
    return { line, area: line + " L" + finish + " 86 H" + start + " Z" };
  });
}

export function line(rows: Series, end: number, max: number) {
  return paths(rows, end, max)
    .map(p => p.line)
    .join(" ");
}
