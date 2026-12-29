import type { Row } from "./directory";
import divisions from "./divisions.json?raw";
import streets from "./streets.json?raw";
export const names: Record<string, string> = { ...JSON.parse(divisions), ...JSON.parse(streets) };
export const levels: Record<number, string> = { 2: "省级", 4: "市级", 6: "区县级", 8: "基层接入单位", 9: "乡镇街道" };
export function parent(code: string) {
  if (code.length === 9) return code.slice(0, ["441900", "442000", "460400"].includes(code.slice(0, 6)) ? 4 : 6);
  return code.slice(0, -2);
}
export const children = new Map<string, string[]>();
export const codes = Object.keys(names);
for (const c of codes) {
  const up = parent(c);
  if (!children.has(up)) children.set(up, []);
  children.get(up)!.push(c);
}
export function chain(code: string) {
  const path: string[] = [];
  for (let c = code; c; c = parent(c)) path.unshift(c);
  return path;
}
export function plan(selected: string[], depth?: number) {
  const unique = new Set(selected.flatMap(chain));
  if (depth)
    for (const root of selected) {
      for (const c of codes) if (c.startsWith(root) && c.length <= depth) unique.add(c);
    }
  return [...unique].map(code => ({ code, name: names[code] }));
}
export function validateImport(rows: Row[], existing: Row[]) {
  const known = new Map(existing.map(n => [n.code, n.name])),
    result = new Map<string, Row>();
  for (const { code, name } of rows) {
    if (!/^(\d{2}|\d{4}|\d{6}|\d{8}|\d{9})$/.test(code) || !name || name.length > 80) throw Error("请检查编码和区划名称 " + code);
    if (known.has(code) && known.get(code) !== name) throw Error("同一编码对应不同名称 " + code);
    known.set(code, name);
    result.set(code, { code, name });
  }
  for (const c of result.keys()) if (parent(c) && !known.has(parent(c))) throw Error("缺少上级区划 " + parent(c));
  return [...result.values()];
}
