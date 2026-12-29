type Item = Menu.MenuOptions;
export type SidebarItem = Item & { pinned?: boolean };

// 仅用于展示。真实路由、权限、标签页和管理后台的菜单树仍使用服务端数据。
const shortcuts = [
  "/home",
  "/gb28181/device-mgmt/index",
  "/gb28181/resources",
  "/gb28181/device-assignment",
  "/gb28181/multi-screen-playback",
  "/gb28181/alarm-management"
];

const groups = [
  { title: "recordings-images", icon: "Video", paths: ["/recording-center", "/gb28181/snapshot-library"] },
  {
    title: "gb-access",
    icon: "Network",
    paths: ["/gb28181/sip/platform", "/gb28181/sip/config", "/gb28181/cascade", "/security-preview"]
  },
  { title: "media-management", icon: "Clapperboard", paths: ["/media/ingress", "/media"] },
  { title: "storage-management", icon: "HardDrive", paths: ["/storage-center"] },
  {
    title: "operations-logs",
    icon: "Activity",
    paths: ["/gb28181/firmware-repo/index", "/system/service-upgrade/index", "/sysjobs", "/log-center"]
  },
  { title: "system", icon: "Settings", paths: ["/system", "/gb28181/openapi-client"] }
];

const aliases: Record<string, string> = {
  "/security-preview": "黑名单 白名单 防护策略 安全总览 风险事件",
  "/gb28181/sip/config": "SIP",
  "/gb28181/sip/platform": "SIP",
  "/gb28181/multi-screen-playback": "实时预览 实时播放",
  "/recording-center/device": "回放",
  "/gb28181/cloud-recordings": "回放",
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

function groupItem(title: string, icon: string, children: Item[]): Item {
  const key = "sidebar:" + title;
  return {
    id: key,
    name: key,
    path: key,
    parentId: "0",
    children,
    meta: { title, type: 1, icon: "lucide:" + icon, hide: false, disable: false, keepAlive: false, affix: false, roles: [] }
  };
}

export function buildSidebar(items: Item[]) {
  const roots = visibleTree(items);
  const buckets = new Map<string, Item[]>();
  const originalGroups = new Map<string, string>();
  const other: Item[] = [];
  const known = new Set([...shortcuts, ...groups.flatMap(g => g.paths)]);
  for (const root of roots) {
    if (!known.has(root.path)) {
      other.push(root);
      continue;
    }
    const children: Item[] = root.meta.type === 1 ? root.children : [root];
    for (const child of children) {
      // 服务升级等入口从原目录移至新分组，其余子项保留后台排列顺序。
      const key = known.has(child.path) ? child.path : root.path;
      if (child !== root) originalGroups.set(child.path, root.meta.title);
      if (!buckets.has(key)) buckets.set(key, []);
      buckets.get(key)!.push(child);
    }
  }
  const collect = (paths: string[]) => paths.flatMap(path => buckets.get(path) ?? []);
  const direct = collect(shortcuts);
  const tree = [...direct];
  for (const group of groups) {
    const children = collect(group.paths);
    if (children.length) tree.push(groupItem(group.title, group.icon, children));
  }
  // 用户新增的独立目录及页面照常显示。
  return { tree: tree.concat(other), originalGroups, directCount: direct.length };
}

// 浏览器只保存路径。每次都从当前授权分组中取页面，权限收回后不会由置顶重新引入。
export function withPinnedItems(sidebar: ReturnType<typeof buildSidebar>, paths: string[]): SidebarItem[] {
  const pins = new Map<string, SidebarItem>();
  const rest: Item[] = [];
  for (const group of sidebar.tree.slice(sidebar.directCount)) {
    if (group.meta.type !== 1) {
      rest.push(group);
      continue;
    }
    const children: SidebarItem[] = [];
    for (const child of group.children as Item[]) {
      if (child.meta.type !== 2) {
        children.push(child);
      } else if (paths.includes(child.path)) {
        const meta = child.meta.icon || child.meta.svgIcon ? child.meta : { ...child.meta, icon: "lucide:Folder" };
        pins.set(child.path, { ...child, meta, pinned: true });
      } else {
        children.push({ ...child, pinned: false });
      }
    }
    if (children.length) rest.push({ ...group, children });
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
      const oldGroup = sidebar.originalGroups.get(item.path);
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
