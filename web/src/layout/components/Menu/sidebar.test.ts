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

const sample = [
  node("/home", "home"),
  node("/gb28181/device-mgmt/index"),
  node("/gb28181/resources"),
  node("/gb28181/multi-screen-playback"),
  node("/recording-center", "录像中心", [node("/recording-center/device", "设备录像")]),
  node("/storage-center", "存储管理", [node("/storage-center/overview", "存储概览")]),
  node("/gb28181/cascade"),
  node("/gb28181/alarm-management"),
  node("/gb28181/snapshot-library"),
  node("/gb28181/sip/platform"),
  node("/gb28181/sip/config"),
  node("/security-preview", "国标接入安全"),
  node("/gb28181/openapi-client"),
  node("/gb28181/firmware-repo/index"),
  node("/media/ingress"),
  node("/media", "流媒体管理", [node("/media/nodes")]),
  node("/log-center", "日志中心", [node("/gb28181/sip-traces", "SIP 日志")]),
  node("/system", "system", [node("/system/account"), node("/system/service-upgrade/index")]),
  node("/sysjobs", "sysjobs", [node("/system/sysjobslist")])
];

describe("compact sidebar", () => {
  it("places all original pages exactly once under five shortcuts and six groups without mutating routes", () => {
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
      "recordings-images",
      "gb-access",
      "media-management",
      "storage-management",
      "operations-logs",
      "system"
    ]);
    expect(leafPaths(tree).sort()).toEqual(leafPaths(sample).sort());
    expect(leafPaths([tree[7]])).toEqual(["/media/ingress", "/media/nodes"]);
    expect(leafPaths([tree[8]])).toEqual(["/storage-center/overview"]);
    expect(leafPaths([tree[9]])).toEqual([
      "/gb28181/firmware-repo/index",
      "/system/service-upgrade/index",
      "/system/sysjobslist",
      "/gb28181/sip-traces"
    ]);
    expect(sample).toEqual(original);
  });
  it("keeps storage independent of media permissions, search results and pins", () => {
    const storage = node("/storage-center", "存储管理", [
      node("/storage-center/overview", "存储概览"),
      node("/storage-center/pools", "存储资源"),
      node("/storage-center/policies", "存储策略"),
      node("/storage-center/jobs", "迁移任务"),
      node("/storage-center/alerts", "存储告警")
    ]);
    const media = node("/media", "流媒体管理", [node("/media/nodes", "节点管理")]);
    const sidebar = buildSidebar([storage, media]);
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
    expect(withPinnedItems(buildSidebar([sample[11]]), paths).map(item => item.path)).toEqual(["/security-preview"]);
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
    expect(search("日志中心")).toEqual(["/gb28181/sip-traces"]);
    expect(search("国标接入")).toHaveLength(4);
    expect(search("任务调度")).toEqual(["/system/sysjobslist"]);
    expect(search("回放")).toEqual(["/recording-center/device"]);
  });
  it("preserves custom menu trees and does not surface detail routes under page nodes", () => {
    const custom = node("/custom", "自定义", [node("/custom/a", "项目A")]);
    const nodes = node("/media/nodes", "节点管理");
    nodes.children = [node("/media/nodes/:id", "节点详情")];
    const sidebar = buildSidebar([custom, node("/media", "流媒体管理", [nodes]), node("/custom2")]);
    expect(leafPaths(sidebar.tree)).toEqual(["/media/nodes", "/custom/a", "/custom2"]);
    expect(searchSidebar(sidebar, "自定义", s => s)[0].path).toBe("/custom/a");
    expect(searchSidebar(sidebar, "节点详情", s => s)).toEqual([]);
  });
});
