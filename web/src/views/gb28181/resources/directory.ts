import { http } from "@/utils/http";
import { baseUrlApi } from "@/api/utils";
import type { BaseResult } from "@/api/types";
import type { ChannelVO, DeviceVO, DirectoryQuery, OnlineStatus } from "../device-mgmt/api";
import { listChannels, listDevices } from "../device-mgmt/api";
import type { LocalView, ManagedView } from "../components/directoryViews";
import type { GrantTarget } from "../device-assignment/api";

export type Kind = LocalView;
export type View = ManagedView;
export type TargetKind = "device" | "channel";
export type SourceKind = TargetKind | "node" | "department";
export interface Row {
  code: string;
  name: string;
}
export interface Folder extends Row {
  id: number;
  parentId: number;
  kind: View;
  devices: number;
  channels: number;
  readOnly?: boolean;
  ownerDeptId?: number;
  directCount?: number;
}
export interface Member {
  nodeId: number;
  targetKind: TargetKind;
  targetId: number;
}
export interface Directory {
  nodes: Folder[];
  links: Member[];
  deviceKeys?: Record<string, number>;
  channelDevices?: Record<number, number>;
  suppressed?: Record<number, number[]>;
  serverId?: string;
  home: number;
}
export interface Change {
  action: "build" | "create" | "edit" | "delete" | "match" | "assign" | "remove";
  kind: Kind;
  id?: number;
  name?: string;
  code?: string;
  parentId?: number;
  targetKind?: TargetKind;
  targets?: number[];
  rows?: Row[];
}
export interface Rights {
  live: boolean;
  record: boolean;
  ptz: boolean;
}
export interface GrantItem extends Rights {
  id: number;
  sourceKind: SourceKind;
  sourceId: number;
  sourceCode: string;
  sourceName: string;
  targetType: "user" | "dept";
  targetId: number;
  targetName: string;
  invalid: boolean;
}
export type Asset = DeviceVO | ChannelVO;
export const isChannel = (a: Asset): a is ChannelVO => "channelId" in a;
export const assetCode = (a: Asset) => (isChannel(a) ? a.channelId : a.deviceId);
export const assetName = (a: Asset) => a.alias || a.name || assetCode(a);
export function channelDeviceName(row: ChannelVO) {
  return row.deviceAlias?.trim() || row.deviceName?.trim() || row.deviceId;
}
export function queryFor(node?: Folder): DirectoryQuery {
  if (!node) return {};
  return {
    directoryView: node.kind,
    directoryKey: node.kind === "department" ? "department:dept:" + node.id : node.kind + ":node:" + node.id
  };
}
const endpoint = baseUrlApi("gb28181/device-mgmt/resources");
async function request<T>(method: "get" | "post", suffix = "", data?: unknown, params?: Record<string, unknown>) {
  const res = await http.request<BaseResult<T>>(
    method,
    endpoint + suffix,
    { data, params, timeout: 60000 },
    { showErrorMessage: false }
  );
  if (res.code !== 0) throw Error(res.message || "资源目录请求失败");
  return res.data;
}
export const readTree = () => request<Directory>("get");
export const saveTree = (change: Change) =>
  request<{ id?: number; added: number; assigned: number; skipped: number }>("post", "", change);
export const readGrants = () => request<{ list: GrantItem[] }>("get", "/grants");
export const applyGrants = (
  data: ({ sourceKind: SourceKind; sources: number[]; targets: GrantTarget[] } & Rights) | { revoke: number[] }
) => request<{ changed: number }>("post", "/grants", data);
export type PreviewPlatform = Pick<import("@/api/gb28181").CascadePlatform, "id" | "name" | "publishCivil" | "publishGroup">;
export const previewPlatforms = () => request<{ list: PreviewPlatform[] }>("get", "/cascade-preview");
export interface PreviewRow {
  channelId: number;
  name: string;
  publishedId: string;
  civil: string;
  group: string;
}
export const previewCascade = (platformId: number, civil: boolean, group: boolean, node?: Folder) =>
  request<{ list: PreviewRow[]; skipped?: number }>("get", "/cascade-preview", undefined, {
    platformId,
    civil,
    group,
    ...queryFor(node)
  });
export async function listAssets(
  kind: TargetKind,
  query: DirectoryQuery & {
    q?: string;
    status?: OnlineStatus;
    page: number;
    pageSize: number;
    deviceId?: string;
    assignment?: "all" | "assigned" | "unassigned";
  }
) {
  const result = kind === "device" ? await listDevices(query) : await listChannels(query);
  if (result.code !== 0) throw Error(result.message || "资源加载失败");
  return { list: (result.data.list || []) as Asset[], total: result.data.total || 0 };
}

export function ancestry(nodes: Folder[], id: number) {
  const index = new Map(nodes.map(n => [n.id, n]));
  return pathFrom(index, id);
}
function pathFrom(index: Map<number, Folder>, id: number) {
  const path: Folder[] = [];
  let n = index.get(id);
  while (n && path.length < 16) {
    path.unshift(n);
    n = index.get(n.parentId);
  }
  return path;
}
export function visibleRows(nodes: Folder[], keyword: string, hideEmpty: boolean, expanded: Set<number>) {
  const children = new Map<number, Folder[]>(),
    matches = new Set<number>();
  const index = new Map(nodes.map(n => [n.id, n]));
  const q = keyword.trim().toLowerCase();
  for (const n of nodes) {
    if (hideEmpty && !n.devices) continue;
    if (!children.has(n.parentId)) children.set(n.parentId, []);
    children.get(n.parentId)!.push(n);
    if (q && (n.name + n.code).toLowerCase().includes(q)) {
      let parent: Folder | undefined = n;
      while (parent && !matches.has(parent.id)) {
        matches.add(parent.id);
        parent = index.get(parent.parentId);
      }
    }
  }
  const rows: { node: Folder; depth: number; open: boolean; branch: boolean }[] = [];
  function visit(id: number, depth: number) {
    for (const n of children.get(id) || []) {
      if (q && !matches.has(n.id)) continue;
      const open = !!q || expanded.has(n.id);
      rows.push({ node: n, depth, open, branch: children.has(n.id) });
      if (open) visit(n.id, depth + 1);
    }
  }
  visit(0, 0);
  return rows;
}
export function indexDirectory(data: Directory, departments: Folder[]) {
  const index = new Map(data.nodes.map(n => [n.id, n]));
  const depts = new Map(departments.map(n => [n.id, n]));
  const links = new Map<string, Folder[]>();
  const byChannel = new Map<number, Set<Folder>>();
  const key = (kind: TargetKind, id: number) => kind + ":" + id;
  for (const m of data.links) {
    const n = index.get(m.nodeId);
    if (!n) continue;
    const k = key(m.targetKind, m.targetId);
    if (!links.has(k)) links.set(k, []);
    links.get(k)!.push(n);
    const device = m.targetKind === "channel" && data.channelDevices?.[m.targetId];
    if (device) {
      if (!byChannel.has(device)) byChannel.set(device, new Set());
      byChannel.get(device)!.add(n);
    }
  }
  const direct = (row: Asset) => links.get(key(isChannel(row) ? "channel" : "device", row.id)) || [];
  function effective(row: Asset, view: View) {
    if (view === "department") {
      const dept = depts.get(row.ownerDeptId || 0);
      return dept ? [dept] : [];
    }
    const own = direct(row).filter(n => n.kind === view);
    if (!isChannel(row)) return own;
    const inherited = links.get(key("device", data.deviceKeys?.[row.deviceId] || 0)) || [];
    return [
      ...new Set([
        ...own,
        ...inherited.filter(
          n =>
            n.kind === view &&
            !data.suppressed?.[row.id]?.includes(n.id) &&
            (view === "group" || !own.some(o => o.ownerDeptId === n.ownerDeptId))
        )
      ])
    ];
  }
  // A channel assignment makes its NVR appear in the directory. Keep this
  // display path separate from the device's own assignment and grant scope.
  function placements(row: Asset, view: View) {
    const own = effective(row, view);
    if (view === "department" || isChannel(row)) return own;
    const childFolders = [...(byChannel.get(row.id) || [])].filter(n => n.kind === view);
    return [...new Set([...own, ...childFolders])];
  }
  const placementNote = (row: Asset, folder: Folder) => {
    if (folder.kind === "department" || direct(row).includes(folder)) return "";
    return isChannel(row) ? "（继承设备）" : "（仅通道）";
  };
  const chain = (node: Folder) => pathFrom(node.kind === "department" ? depts : index, node.id);
  const path = (node: Folder) =>
    chain(node)
      .map(n => n.name)
      .join(" / ");
  const contains = (node: Folder, row: Asset) => effective(row, node.kind).some(n => chain(n).some(p => p.id === node.id));
  function departmentName(row: Asset) {
    if (row.sharedOnly) return "—";
    return depts.get(row.ownerDeptId || 0)?.name || (!isChannel(row) && row.ownerDeptName?.trim()) || "—";
  }
  return { index, depts, direct, effective, placements, placementNote, chain, path, contains, departmentName };
}
export type DirectoryIndex = ReturnType<typeof indexDirectory>;
export function folderOptions(nodes: Folder[], exclude = 0) {
  type Option = { key: number; title: string; children?: Option[] };
  const map = new Map<number, Option>();
  for (const n of nodes) if (!n.readOnly && n.id !== exclude) map.set(n.id, { key: n.id, title: n.name });
  const result: Option[] = [];
  for (const n of nodes) {
    const opt = map.get(n.id);
    if (!opt) continue;
    if (!n.parentId) result.push(opt);
    else {
      const parent = map.get(n.parentId);
      if (parent) (parent.children ??= []).push(opt);
    }
  }
  return result;
}
