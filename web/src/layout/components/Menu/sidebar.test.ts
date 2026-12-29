import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { buildSidebar, searchSidebar, withPinnedItems } from "./sidebar";

function node(path: string, title = path, children?: Menu.MenuOptions[]): Menu.MenuOptions {
  return {
    id: path,
    parentId: "0",
    name: path,
    path,
    children,
    meta: { title, type: children ? 1 : 2, hide: false, disable: false, keepAlive: false, affix: false, roles: [] }
  };
}
function leafPaths(items: Menu.MenuOptions[]): string[] {
  return items.flatMap(item => (item.meta.type === 1 ? leafPaths(item.children) : [item.path]));
}

// Exercise the same parent IDs, titles and ordering as the installation scripts.
type Seed = {
  id: number;
  parent_id: number;
  path: string;
  title: string;
  type: number;
  sort: number;
  hide: number;
  disable: number;
};
const seeds: Seed[] = readFileSync(resolve(process.cwd(), "../server/resource/database/baseline/seeds/sys_menu.jsonl"), "utf8")
  .trim()
  .split("\n")
  .map(line => JSON.parse(line));
function seedTree(parentId = 0): Menu.MenuOptions[] {
  return seeds
    .filter(row => row.parent_id === parentId && row.type !== 3 && !row.hide && !row.disable)
    .sort((a, b) => (a.sort || Infinity) - (b.sort || Infinity) || a.id - b.id)
    .map(row => node(row.path, row.title, row.type === 1 ? seedTree(row.id) : undefined));
}
const sample = seedTree();

describe("compact sidebar", () => {
  it("places all original pages exactly once under five shortcuts, one standalone page and six groups without mutating routes", () => {
    const original = structuredClone(sample);
    const { tree } = buildSidebar(sample);
    expect(tree.slice(0, 5).map(i => i.path)).toEqual([
      "/home",
      "/gb28181/device-mgmt/index",
      "/gb28181/resources",
      "/gb28181/multi-screen-playback",
      "/gb28181/alarm-management"
    ]);
    expect(tree.slice(5).map(i => i.meta.title)).toEqual([
      "OpenAPI 客户端",
      "recordings-images",
      "gb-access",
      "media-management",
      "storage-management",
      "operations-logs",
      "system"
    ]);
    expect(leafPaths(tree).sort()).toEqual(leafPaths(sample).sort());
    expect(tree).toEqual(sample);
    expect(leafPaths([tree[8]])).toEqual(["/media/ingress", "/media/overview", "/media/nodes", "/media/monitoring"]);
    expect(leafPaths([tree[9]])).toEqual([
      "/storage-center/overview",
      "/storage-center/pools",
      "/storage-center/policies",
      "/storage-center/jobs",
      "/storage-center/alerts"
    ]);
    expect(leafPaths([tree[10]])).toEqual([
      "/gb28181/firmware-repo/index",
      "/system/service-upgrade/index",
      "/system/sysjobslist",
      "/gb28181/sip-traces",
      "/system/realtime-log",
      "/system/login-log",
      "/system/log",
      "/system/joblog",
      "/gb28181/playback-log",
      "/media/scheduling"
    ]);
    expect(sample).toEqual(original);
  });
  it("shows OpenAPI once outside System, preserving authorization and existing pins", () => {
    const client = node("/gb28181/openapi-client", "OpenAPI 客户端");
    const system = node("/system", "system", [node("/system/account")]);
    const sidebar = buildSidebar([client, system]);
    expect(sidebar.tree[0]).toEqual(client);
    expect(leafPaths([sidebar.tree[1]])).toEqual(["/system/account"]);
    expect(searchSidebar(sidebar, "open api", key => key)).toEqual([{ path: client.path, title: client.meta.title, group: "" }]);
    const pinned = withPinnedItems(sidebar, [client.path]);
    expect(pinned[0].pinned).toBe(true);
    expect(leafPaths(pinned)).toEqual([client.path, "/system/account"]);
    expect(leafPaths(withPinnedItems(buildSidebar([system]), [client.path]))).toEqual(["/system/account"]);
    expect(buildSidebar([client]).tree).toEqual([client]);
    const customized = [system, node("/site", "现场配置", [client])];
    expect(buildSidebar(customized).tree).toEqual(customized);
  });

  it("keeps storage independent of media permissions, search results and pins", () => {
    const storage = node("/storage-center", "storage-management", [
      node("/storage-center/overview", "存储概览"),
      node("/storage-center/pools", "存储资源"),
      node("/storage-center/policies", "存储策略"),
      node("/storage-center/jobs", "迁移任务"),
      node("/storage-center/alerts", "存储告警")
    ]);
    const media = node("/media", "media-management", [node("/media/nodes", "节点管理")]);
    const sidebar = buildSidebar([media, storage]);
    const translate = (key: string) => ({ "media-management": "流媒体管理", "storage-management": "存储管理" })[key] || key;
    expect(searchSidebar(sidebar, "存储", translate).map(item => item.path)).toEqual(leafPaths([storage]));
    expect(searchSidebar(sidebar, "流媒体", translate).map(item => item.path)).toEqual(["/media/nodes"]);
    expect(buildSidebar([storage]).tree.map(item => item.meta.title)).toEqual(["storage-management"]);
    expect(buildSidebar([media]).tree.map(item => item.meta.title)).toEqual(["media-management"]);
    const pinned = withPinnedItems(sidebar, ["/storage-center/pools"]);
    expect(pinned[0].path).toBe("/storage-center/pools");
    expect(leafPaths([pinned[1]])).toEqual(["/media/nodes"]);
    expect(leafPaths([pinned[2]])).toEqual(leafPaths([storage]).filter(path => path !== pinned[0].path));
  });

  it("moves only authorized pins, deduplicates saved paths and restores their original position", () => {
    const sidebar = buildSidebar(sample);
    const paths = ["/media/nodes", "/security-preview", "/media/nodes", "/not-authorized", "/home"];
    const pinned = withPinnedItems(sidebar, paths);
    expect(pinned.slice(5, 7).map(item => item.path)).toEqual(["/media/nodes", "/security-preview"]);
    expect(leafPaths(pinned).sort()).toEqual(leafPaths(sample).sort());
    expect(leafPaths(withPinnedItems(sidebar, []))).toEqual(leafPaths(sidebar.tree));
    expect(
      withPinnedItems(buildSidebar([node("/gb-access", "gb-access", [node("/security-preview")])]), paths).map(item => item.path)
    ).toEqual(["/security-preview"]);
    expect(withPinnedItems(buildSidebar([sample[0]]), paths)).toEqual([sample[0]]);
  });

  it("omits absent, hidden, disabled, empty and button-only branches from both results and menu", () => {
    const hidden = node("/log-center", "日志中心", [node("/secret", "secret")]);
    hidden.meta.hide = true;
    const disabled = node("/security-preview", "secret");
    disabled.meta.disable = true;
    const action = node("/action", "secret");
    action.meta.type = 3;
    const sidebar = buildSidebar([hidden, disabled, node("/system", "system", [action]), node("/media", "media", []), sample[2]]);
    expect(sidebar.tree).toEqual([sample[2]]);
    expect(searchSidebar(sidebar, "secret", s => s)).toEqual([]);
    expect(searchSidebar(sidebar, "黑名单", s => s)).toEqual([]);
  });
  it("finds translated group names, previous directory names and aliases while retaining the original URL", () => {
    const sidebar = buildSidebar(sample);
    const search = (q: string) =>
      searchSidebar(sidebar, q, k => ({ home: "仪表盘", "gb-access": "国标接入", sysjobs: "任务调度" })[k] || k).map(i => i.path);
    expect(search(" 仪表盘 ")).toEqual(["/home"]);
    expect(search("黑名单")).toEqual(["/security-preview"]);
    expect(search("sip 日志")).toEqual(["/gb28181/sip-traces"]);
    expect(searchSidebar(sidebar, "日志", k => (k === "operations-logs" ? "运维与日志" : k))[0].path).toBe("/gb28181/sip-traces");
    expect(search("日志中心")).toEqual(leafPaths([sample[10]]).slice(3));
    expect(search("录像中心")).toHaveLength(4);
    expect(search("国标接入")).toHaveLength(4);
    expect(search("任务调度")).toEqual(["/system/sysjobslist"]);
    expect(search("回放")).toEqual(["/recording-center/device", "/gb28181/cloud-recordings"]);
  });
  it("preserves custom menu trees and does not surface detail routes under page nodes", () => {
    const custom = node("/custom", "自定义", [node("/custom/a", "项目A")]);
    const nodes = node("/media/nodes", "节点管理");
    nodes.children = [node("/media/nodes/:id", "节点详情")];
    const sidebar = buildSidebar([custom, node("/media", "media-management", [nodes]), node("/custom2")]);
    expect(leafPaths(sidebar.tree)).toEqual(["/custom/a", "/media/nodes", "/custom2"]);
    expect(searchSidebar(sidebar, "自定义", s => s)[0].path).toBe("/custom/a");
    expect(searchSidebar(sidebar, "节点详情", s => s)).toEqual([]);
  });
});
