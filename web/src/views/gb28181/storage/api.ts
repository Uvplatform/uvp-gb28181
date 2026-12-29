import { http } from "@/utils/http";
import { baseUrlApi } from "@/api/utils";
import type { BaseResult } from "@/api/types";

export interface NFSConfig {
  version: number;
  mountPort: number | null;
  reservedPort: boolean;
}
export interface Pool {
  nfs?: NFSConfig;
  nfsHealth?: { online: boolean; checkedAt: string };
  id: number;
  name: string;
  type: number;
  endpoint: string;
  bucket: string;
  region: string;
  address: string;
  path: string;
  cap: number;
  limit: number;
  used: number;
  acknowledged: number;
}
export interface Policy {
  id: number;
  name: string;
  mode: number;
  local: number;
  remote: number;
  ld: number;
  rd: number;
  delay: number;
}
export interface Plan {
  id: number;
  name: string;
  policy: number;
  slice: number;
}
export interface Job {
  id: string;
  channel: string;
  policyName: string;
  local: number;
  remote: number;
  size: number;
  state: string;
  reason: string;
  progress: number;
  acknowledged: number;
  attempts: number;
  nextAt: string;
  endAt: string;
  localReady: number;
  remoteReady: number;
  released: number;
}
export interface Overview {
  pools: Pool[];
  policies: Policy[];
  plans: Plan[];
  days: { date: string; used: number }[];
  speed: number;
  today: number;
  queued: number;
  failed: number;
}
export const NFS = 4;
export const types = ["本地磁盘", "NAS", "S3 兼容", "阿里云 OSS", "NFS"];
export const isObjectStore = (type: number) => type === 2 || type === 3;
export const isFileStore = (type: number) => type === 0 || type === 1 || type === NFS;
export const poolLocation = (p: Pool) => (p.type === NFS ? p.endpoint + p.path : isObjectStore(p.type) ? p.bucket : p.path);
export const modes = ["仅本地", "仅对象存储", "双份保存", "冷热分层"];
export const states: Record<string, string> = {
  queued: "等待中",
  running: "执行中",
  failed: "失败",
  complete: "已完成",
  paused: "已暂停"
};
export const emptyOverview = (): Overview => ({
  pools: [],
  policies: [],
  plans: [],
  days: [],
  speed: 0,
  today: 0,
  queued: 0,
  failed: 0
});
export const base = (key: string) => baseUrlApi("gb28181/storage/" + key);
export const overview = async () => (await http.request<BaseResult<Overview>>("get", base("overview"))).data;
export const listJobs = async (params: {
  state: string;
  page?: number;
  pageSize: number;
  offset?: number;
  pool: number;
  keyword: string;
  ack: string;
}) => (await http.request<BaseResult<{ rows: Job[]; total: number }>>("get", base("jobs"), { params })).data;
export const saveStorage = async <T = unknown>(key: string, data: unknown) =>
  (await http.request<BaseResult<T>>("post", base(key), { data, timeout: 25000 }, { sensitive: true })).data;
export const bindPlans = (plans: Plan[]) =>
  saveStorage(
    "bindings",
    plans.map(p => ({ planId: p.id, policyId: p.policy, sliceMinutes: p.slice }))
  );
export const formatBytes = (n: number) => {
  const i = n > 0 ? Math.min(5, Math.floor(Math.log10(n) / 3)) : 0;
  return Number((n / 1000 ** i).toFixed(2)) + " " + ["B", "KB", "MB", "GB", "TB", "PB"][i];
};
export const percent = (p: Pool) => (p.cap ? Math.min(1e6, p.used / p.cap / 1e10) : 0);
export const colors = ["#3478f6", "#14b7ac", "#8365ed", "#f99b45", "#1684aa"];
