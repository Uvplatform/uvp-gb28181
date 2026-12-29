import { computed, nextTick, onBeforeUnmount, ref, shallowReactive, watch, type Ref } from "vue";
import { Message } from "@arco-design/web-vue";
import {
  findMapChannelParent,
  getChannel,
  listMapBranch,
  type DirectoryNode,
  type DirectoryResourceFilter,
  type MapDirectoryChannel,
  type PageResult
} from "../api";
import { isLocalView } from "../../components/directoryViews";
import type { DirectoryState } from "../directoryState";

export type MapChannelSelection = Pick<MapDirectoryChannel, "id" | "deviceId">;

type Branch = {
  data?: PageResult<MapDirectoryChannel>;
  loading: boolean;
  retry?: { page: number; focusId?: number };
  requestedAt: number;
};

function findPath(tree: DirectoryNode[], match: (node: DirectoryNode) => boolean): DirectoryNode[] | undefined {
  for (const node of tree) {
    if (match(node)) return [node];
    if (node.children?.length) {
      const path = findPath(node.children, match);
      if (path) return [node, ...path];
    }
  }
}

// 通道页独立于目录增量快照。折叠、切视图或换筛选后，旧请求不能把结果写进新目录。
export function useMapDirectory(
  props: {
    modelValue: DirectoryState;
    mapMode?: boolean;
    resourceFilter?: DirectoryResourceFilter;
    selectedDeviceId: number | null;
  },
  tree: Ref<DirectoryNode[]>,
  filterKey: Ref<string>,
  expand: (keys: string[]) => void,
  select: (channel: MapDirectoryChannel, parent: DirectoryNode, withinScope: boolean) => void
) {
  const treeEl = ref<HTMLElement>();
  const branches = shallowReactive(new Map<string, Branch>());
  const selectedId = ref<number>();
  const revealKey = ref("");
  let action = 0;
  const view = computed(() => props.modelValue.view);
  const expanded = computed(() => props.modelValue.expandedKeys[view.value]);
  const canLoad = (node: DirectoryNode) => props.mapMode && Boolean((node.device && node.count > 0) || node.meta?.directKey);
  const branchFor = (node: DirectoryNode) =>
    canLoad(node) && expanded.value.includes(node.key) ? branches.get(node.key) : undefined;

  function clearSelection() {
    ++action;
    selectedId.value = undefined;
    revealKey.value = "";
  }
  function reset() {
    clearSelection();
    branches.clear();
  }
  watch([view, () => props.mapMode, filterKey], reset, { flush: "sync" });
  watch(
    () => props.modelValue.treeKeyword,
    () => {
      revealKey.value = "";
    }
  );
  onBeforeUnmount(reset);

  async function fetchPage(node: DirectoryNode, page = 1, focusId?: number) {
    if (!canLoad(node)) return;
    const old = branches.get(node.key);
    const request: Branch = { data: old?.data, loading: true, requestedAt: Date.now() };
    branches.set(node.key, request);
    try {
      const res = await listMapBranch({
        ...props.resourceFilter,
        ...(node.device
          ? {
              deviceId: node.device.deviceId,
              ...(isLocalView(view.value) ? { directoryView: view.value, directoryKey: node.key } : {})
            }
          : { directoryView: "administrative" as const, directoryKey: node.meta?.directKey }),
        page,
        focusId
      });
      if (branches.get(node.key) !== request) return;
      if (res.code !== 0 || !Array.isArray(res.data?.list)) throw new Error(res.message || "通道加载失败");
      branches.set(node.key, { ...request, data: res.data, loading: false });
    } catch {
      if (branches.get(node.key) === request) branches.set(node.key, { ...request, loading: false, retry: { page, focusId } });
    }
  }

  function openBranch(node: DirectoryNode) {
    if (!canLoad(node)) return;
    if (!expanded.value.includes(node.key)) expand([...expanded.value, node.key]);
    if (!branches.has(node.key)) void fetchPage(node);
  }

  // 保留目录展开状态，只有用户展开过的分支才加载。普通目录的默认全展开不会触发逐设备查询。
  function refreshBranches(background = false) {
    if (!props.mapMode) return;
    const wanted = new Set(expanded.value);
    // 每轮同步更新选中项，另轮询一个最久未刷新的展开分支，避免逐台并发刷新。
    let oldest: { node: DirectoryNode; branch: Branch } | undefined;
    const visit = (nodes: DirectoryNode[]) => {
      for (const node of nodes) {
        if (!wanted.has(node.key)) continue;
        const current = branches.get(node.key);
        if (canLoad(node) && (node.device || current || !node.children?.length)) {
          const selected =
            current?.data?.list.some(row => row.id === selectedId.value) || node.device?.id === props.selectedDeviceId;
          if (!current || (!current.loading && !current.retry && (!background || selected))) {
            void fetchPage(node, current?.data?.page);
          } else if (current.retry && !background) {
            void fetchPage(node, current.retry.page, current.retry.focusId);
          } else if (!current.loading && !current.retry && (!oldest || current.requestedAt < oldest.branch.requestedAt)) {
            oldest = { node, branch: current };
          }
        }
        if (node.children) visit(node.children);
      }
    };
    visit(tree.value);
    if (oldest) void fetchPage(oldest.node, oldest.branch.data?.page);
  }
  watch(
    () => props.mapMode,
    enabled => {
      if (!enabled) return;
      refreshBranches();
      if (props.selectedDeviceId == null) return;
      const path = findPath(tree.value, node => node.device?.id === props.selectedDeviceId);
      if (path && path.slice(0, -1).every(node => expanded.value.includes(node.key))) openBranch(path[path.length - 1]);
    },
    { flush: "post" }
  );

  function chooseChannel(channel: MapDirectoryChannel, parent: DirectoryNode) {
    ++action;
    const scope = props.modelValue.selectedKey[view.value];
    const path = findPath(tree.value, n => n.key === parent.key);
    const withinScope =
      props.selectedDeviceId != null
        ? parent.device?.id === props.selectedDeviceId &&
          (!isLocalView(view.value) || !scope || Boolean(path?.some(n => n.key === scope)))
        : !scope || Boolean(path?.some(n => n.key === scope));
    select(channel, parent, withinScope);
    selectedId.value = channel.id;
    revealKey.value = parent.key;
  }

  // 业务分组已包含通道叶子。沿用目录项，按关联主键读取最新坐标，不按名称或国标编码猜测。
  async function chooseBusinessChannel(node: DirectoryNode) {
    const id = Number(node.meta?.channelRowId);
    const version = ++action;
    try {
      const res = await getChannel(id);
      if (version !== action) return;
      if (res.code !== 0 || res.data?.id !== id) throw new Error();
      chooseChannel(res.data, node);
    } catch {
      if (version === action) Message.warning("通道信息加载失败，请刷新目录重试");
    }
  }

  async function revealChannel(target: MapChannelSelection) {
    if (!props.mapMode) return;
    const version = ++action;
    selectedId.value = target.id;
    const scope = props.modelValue.selectedKey[view.value];
    const subtree = scope ? findPath(tree.value, n => n.key === scope)?.at(-1) : undefined;
    const match = (node: DirectoryNode) =>
      Number(node.meta?.channelRowId) === target.id ||
      (node.device && node.device.deviceId === target.deviceId) ||
      Boolean(branches.get(node.key)?.data?.list.some(row => row.id === target.id));
    const hit = findPath(subtree ? [subtree] : tree.value, match)?.at(-1);
    let key = hit?.key;
    if (isLocalView(view.value) && !branches.get(key || "")?.data?.list.some(row => row.id === target.id)) {
      try {
        const res = await findMapChannelParent(target.id, props.resourceFilter, view.value);
        if (version !== action) return;
        if (res.code === 0) key = res.data?.key;
      } catch {
        if (version === action) Message.warning("未能找到通道所属目录");
        return;
      }
    } else if (!key && view.value === "administrative") {
      try {
        const res = await findMapChannelParent(target.id, props.resourceFilter);
        if (version !== action) return;
        if (res.code === 0) key = res.data?.key;
      } catch {
        if (version === action) Message.warning("未能找到通道所属区划");
        return;
      }
    }
    const path = key && findPath(tree.value, n => n.key === key);
    if (!path || version !== action) return;
    const node = path[path.length - 1];
    revealKey.value = node.key;
    const parents = node.meta?.channelRowId ? path.slice(0, -1) : path;
    expand([...new Set([...expanded.value, ...parents.map(item => item.key)])]);
    if (canLoad(node) && !branches.get(node.key)?.data?.list.some(row => row.id === target.id)) {
      await fetchPage(node, 1, target.id);
    }
    await nextTick();
    if (version !== action) return;
    const row = treeEl.value?.querySelector<HTMLElement>(`[data-map-channel-id="${target.id}"][aria-selected="true"]`);
    row?.scrollIntoView?.({ block: "nearest" });
  }

  return {
    treeEl,
    branches,
    selectedId,
    revealKey,
    clearSelection,
    canLoad,
    branchFor,
    openBranch,
    fetchPage,
    refreshBranches,
    chooseChannel,
    chooseBusinessChannel,
    revealChannel
  };
}
