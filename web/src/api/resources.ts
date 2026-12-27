import { http } from "@/utils/http";
import { baseUrlApi } from "./utils";
import type { BaseResult } from "./types";

export interface Rate {
  in: number;
  out: number;
}
export interface Volume {
  mount: string;
  total: number;
  free: number;
  recording: boolean;
}
export interface ResourceSample {
  scope: "host" | "docker-host" | "container";
  at: number;
  cpu: number | null;
  cores?: number[];
  memory: number | null;
  total?: number;
  cached?: number;
  networks: Record<string, Rate>;
  volumes: Volume[] | null;
  io: Record<string, Rate>;
  media?: { cpu: number; rss: number };
}
export interface ResourcePoint {
  at: number;
  cpu: number | null;
  memory: number | null;
  net: Rate | null;
  disk: Rate | null;
}
export interface ResourceView {
  current: ResourceSample | null;
  network: string;
  mount: string;
  history: ResourcePoint[] | null;
}
export function getResources(network: string, mount: string, signal: AbortSignal) {
  return http.request<BaseResult<ResourceView>>(
    "get",
    baseUrlApi("system/resources"),
    {
      params: { network, mount },
      signal,
      timeout: 6000
    },
    { showErrorMessage: false }
  );
}
