type Item = Menu.MenuOptions;
export type SidebarItem = Item & { pinned?: boolean };

// 目录、层级和排序来自后台。仅在连续的常用入口之后插入个人置顶项。
const shortcuts = [
  "/home",
  "/gb28181/device-mgmt/index",
  "/gb28181/resources",
  "/gb28181/device-assignment",
  "/gb28181/multi-screen-playback",
  "/gb28181/alarm-management"
];

// 历史目录仅作为搜索词，不能改变管理员配置的父子关系。
const previousGroups: Record<string, string> = {
  "/system/sysjobslist": "sysjobs",
  "/system/service-upgrade/index": "system"
};

const aliases: Record<string, string> = {
  "/security-preview": "黑名单 白名单 防护策略 安全总览 风险事件",
  "/gb28181/sip/config": "SIP",
  "/gb28181/sip/platform": "SIP",
  "/gb28181/multi-screen-playback": "实时预览 实时播放",
  "/recording-center/device": "回放 录像中心",
  "/gb28181/record-cache": "录像中心",
  "/gb28181/recording-schedules": "录像中心",
  "/gb28181/sip-traces": "日志中心",
  "/system/realtime-log": "日志中心",
  "/system/login-log": "日志中心",
  "/system/log": "日志中心",
  "/system/joblog": "日志中心",
  "/gb28181/playback-log": "日志中心",
  "/media/scheduling": "日志中心",
  "/gb28181/cloud-recordings": "回放 录像中心",
  "/storage-center/jobs": "存储管理",
  "/gb28181/resources": "设备权限工作台"
};

function visibleTree(items: Item[]): Item[] {
  const result: Item[] = [];
  for (const item of items) {
    if (item.meta.hide || item.meta.disable) continue;
    if (item.meta.type === 2) {
      result.push(item);
    } else if (item.meta.type === 1) {
      const children = visibleTree(item.children ?? []);
      if (children.length) result.push({ ...item, children });
    }
  }
  return result;
}

export function buildSidebar(items: Item[]) {
  const tree = visibleTree(items);
  const firstOther = tree.findIndex(item => !shortcuts.includes(item.path));
  return { tree, directCount: firstOther < 0 ? tree.length : firstOther };
}

// 浏览器只保存路径。每次都从当前授权分组中取页面，权限收回后不会由置顶重新引入。
export function withPinnedItems(sidebar: ReturnType<typeof buildSidebar>, paths: string[]): SidebarItem[] {
  const pins = new Map<string, SidebarItem>();
  const rest: SidebarItem[] = [];
  function placePage(item: Item, destination: SidebarItem[]) {
    if (item.meta.type !== 2) {
      destination.push(item);
    } else if (paths.includes(item.path)) {
      const meta = item.meta.icon || item.meta.svgIcon ? item.meta : { ...item.meta, icon: "lucide:Folder" };
      pins.set(item.path, { ...item, meta, pinned: true });
    } else {
      destination.push({ ...item, pinned: false });
    }
  }
  for (const item of sidebar.tree.slice(sidebar.directCount)) {
    if (item.meta.type !== 1) {
      if (item.path === "/gb28181/openapi-client") placePage(item, rest);
      else rest.push(item);
      continue;
    }
    const children: SidebarItem[] = [];
    for (const child of item.children) placePage(child, children);
    if (children.length) rest.push({ ...item, children });
  }
  const orderedPins = Array.from(pins.values()).sort((a, b) => paths.indexOf(a.path) - paths.indexOf(b.path));
  return [...sidebar.tree.slice(0, sidebar.directCount), ...orderedPins, ...rest];
}

export function searchSidebar(sidebar: ReturnType<typeof buildSidebar>, query: string, translate: (key: string) => string) {
  const normalize = (text: string) => text.toLowerCase().replace(/\s+/g, "");
  const term = normalize(query);
  const matches: { path: string; title: string; group: string }[] = [];
  const groups: typeof matches = [];
  function visit(items: Item[], parents: string[]) {
    for (const item of items) {
      const title = translate(item.meta.title);
      if (item.meta.type === 1) {
        visit(item.children, [...parents, title]);
        continue;
      }
      const oldGroup = previousGroups[item.path];
      const labels = [title, oldGroup && translate(oldGroup), aliases[item.path]];
      const match = { path: item.path, title, group: parents.join(" / ") };
      if (labels.some(label => label && normalize(label).includes(term))) {
        matches.push(match);
      } else if (parents.some(label => normalize(label).includes(term))) {
        groups.push(match);
      }
    }
  }
  if (term) visit(sidebar.tree, []);
  return matches.concat(groups);
}
