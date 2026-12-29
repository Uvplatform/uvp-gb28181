<script setup lang="ts">
import { computed, defineAsyncComponent, onActivated, onMounted, ref, shallowRef } from "vue";
import { useRoute } from "vue-router";
import { useDebounceFn, useElementSize, useWindowSize } from "@vueuse/core";
import { Message, Modal } from "@arco-design/web-vue";
import {
  ChevronDown,
  ChevronRight,
  Download,
  Ellipsis,
  Eye,
  FolderInput,
  FolderMinus,
  FolderPlus,
  FolderTree,
  Link2,
  ListChecks,
  ListTree,
  MapPinPlus,
  Network,
  Plus,
  RefreshCw,
  Search,
  Share2,
  ShieldCheck,
  Sheet,
  Upload,
  UsersRound,
  X,
  Zap
} from "@lucide/vue";
import { hasPermission } from "@/hooks/usePermission";
import { listDirectoryTree, type DirectoryNode, type OnlineStatus } from "../device-mgmt/api";
import { deviceTypeShortLabel } from "../device-mgmt/deviceType";
import { channelTypeLabel } from "../device-mgmt/channelType";
import { useDeviceStatusLabel } from "../useDeviceStatusDict";
import AssetKindSwitch from "../components/AssetKindSwitch.vue";
import { useCrossPageSelection } from "../device-assignment/useCrossPageSelection";
import type { AssignmentResult, GrantApplyResult } from "../device-assignment/api";
import type { AssignmentDepartment } from "../device-assignment/components/AssignmentDrawer.vue";
import { managedView, viewLabels } from "../components/directoryViews";
import {
  assetName,
  channelDeviceName,
  indexDirectory,
  listAssets,
  queryFor,
  readTree,
  saveTree,
  type Asset,
  type Directory,
  type Folder,
  type Kind,
  type TargetKind,
  type View
} from "./directory";
import ResourceTree, { type TreeAction } from "./ResourceTree.vue";
import AssetName from "./AssetName.vue";
import AssetStatus from "./AssetStatus.vue";
import { resourceColumns } from "./resourceColumns";
import NodeDialog from "./NodeDialog.vue";
import AssignResources from "./AssignResources.vue";
import OwnershipActions from "./OwnershipActions.vue";
import AssetDetails from "./AssetDetails.vue";
import GrantDrawer from "./GrantDrawer.vue";

const CivilPicker = defineAsyncComponent(() => import("./CivilPicker.vue"));
const MatchChannels = defineAsyncComponent(() => import("./MatchChannels.vue"));
const CascadePreview = defineAsyncComponent(() => import("./CascadePreview.vue"));
const route = useRoute();
const deviceStatusLabel = useDeviceStatusLabel();
const workspace = ref<HTMLElement>();
const { width: contentWidth } = useElementSize(workspace);
const { width } = useWindowSize();
const compact = computed(() => contentWidth.value < 820);
const mobile = computed(() => width.value < 840);
const iconActions = computed(() => mobile.value && contentWidth.value < 600);
const showTree = ref(false);
const canManage = computed(() => hasPermission("gb28181:resource:manage"));
const canShare = computed(() => hasPermission("gb28181:device:share"));
const canAssign = computed(() => hasPermission("gb28181:device:assign"));
// Tabs in the system are keyed by fullPath. Keep the switch inside this tab
// and accept a view from the originating device/playback tree on navigation.
const view = ref<View>(managedView(history.state?.directoryView ?? route.query.view));
const canPreview = computed(() => view.value !== "area" && hasPermission("gb28181:cascade:view"));
const selected = ref(0);
const data = shallowRef<Directory>({ nodes: [], links: [], home: 0 });
const departments = shallowRef<Folder[]>([]),
  deptTree = shallowRef<AssignmentDepartment[]>([]);
const nodes = computed(() =>
  view.value === "department" ? departments.value : data.value.nodes.filter(n => n.kind === view.value)
);
const localNodes = computed(() => nodes.value.filter(n => !n.readOnly));
const index = computed(() => indexDirectory(data.value, departments.value));
const node = computed(() => nodes.value.find(n => n.id === selected.value));
const breadcrumb = computed(() => (node.value ? index.value.chain(node.value) : []));
const nav = ref<HTMLElement>();
const { width: navWidth } = useElementSize(nav);
const folded = computed(() => {
  if (breadcrumb.value.length < 2) return false;
  const needed = breadcrumb.value.reduce((sum, n) => sum + n.name.length * 14 + 26, mobile.value ? 175 : 84);
  return needed + (node.value?.readOnly ? 88 : 0) > navWidth.value;
});
const breadcrumbs = computed(() => (folded.value ? breadcrumb.value.slice(-1) : breadcrumb.value));
const editable = computed(() => view.value !== "department" && canManage.value && !node.value?.readOnly);
const treeBusy = ref(false),
  loading = ref(false),
  error = ref("");
const type = ref<TargetKind>("device");
const keyword = ref(""),
  status = ref<OnlineStatus>(),
  assignment = ref<"all" | "assigned" | "unassigned">("all");
const rows = shallowRef<Asset[]>([]),
  page = ref(1),
  pageSize = ref(10);
const counts = ref({ device: 0, channel: 0 });
const selection = useCrossPageSelection<Asset>();
const checked = selection.selectedDevices;
const visibleSelectable = computed(() => rows.value.filter(r => !r.sharedOnly));
const selecting = computed(() => canShare.value || editable.value || (type.value === "device" && canAssign.value));
const allChecked = computed(
  () => visibleSelectable.value.length > 0 && selection.currentPageKeys.value.length === visibleSelectable.value.length
);
function paths(row: Asset) {
  return index.value.placements(row, view.value);
}
function pathLabel(row: Asset, full = false) {
  return paths(row)
    .map(n => (full ? index.value.path(n) : n.name) + index.value.placementNote(row, n))
    .join("、");
}
function removable(row: Asset) {
  return !!node.value && editable.value && !row.sharedOnly && index.value.direct(row).some(n => n.id === selected.value);
}
const removableItems = computed(() => checked.value.filter(removable));
const actionText = computed(() => (view.value === "group" ? "加入分组" : view.value === "civil" ? "关联区划" : "移动"));
const canDistribute = computed(() => editable.value && localNodes.value.length > 0);
const canTransfer = computed(() => type.value === "device" && canAssign.value);
const transferInMenu = computed(() => canTransfer.value && (mobile.value || view.value !== "department"));
const actionWidth = computed(() => {
  const primary = !mobile.value && (canDistribute.value || (view.value === "department" && canTransfer.value));
  const more = canShare.value || transferInMenu.value || (mobile.value && canDistribute.value) || (editable.value && node.value);
  if (iconActions.value) return more ? 80 : 56;
  const buttonWidth = compact.value ? 52 : 60;
  const extraText = primary && canDistribute.value && actionText.value.length > 2 ? 26 : 0;
  return 20 + buttonWidth * (1 + Number(primary) + Number(!!more)) + extraText;
});
const columns = computed(() => resourceColumns(contentWidth.value, view.value, selecting.value, actionWidth.value));
const unit = computed(() => (type.value === "device" ? "台设备" : "路通道"));
const pager = computed(() => ({
  total: counts.value[type.value],
  current: page.value,
  pageSize: pageSize.value,
  showTotal: true,
  showPageSize: true,
  showJumper: true,
  pageSizeOptions: [10, 20, 50, 100],
  size: "small" as const
}));
let listVersion = 0,
  treeVersion = 0;
function buildDepartments(list: DirectoryNode[]) {
  const folders: Folder[] = [];
  function convert(items: DirectoryNode[], parentId: number): AssignmentDepartment[] {
    return items
      .filter(n => n.type === "department")
      .map(n => {
        const id = Number(n.key.split(":").at(-1));
        folders.push({
          id,
          parentId,
          name: n.name,
          code: "",
          kind: "department",
          devices: n.count,
          channels: 0,
          directCount: n.children?.filter(c => c.device).length || 0
        });
        return { id, name: n.name, children: convert(n.children || [], id) };
      });
  }
  deptTree.value = convert(list, 0);
  departments.value = folders;
}
async function loadTree() {
  const seq = ++treeVersion;
  treeBusy.value = true;
  try {
    const [resources, depts] = await Promise.all([readTree(), listDirectoryTree("department")]);
    if (seq !== treeVersion) return;
    if (depts.code !== 0) throw Error(depts.message);
    data.value = resources;
    buildDepartments(depts.data?.list || []);
    if (selected.value && !node.value) selected.value = 0;
  } catch (e) {
    if (seq === treeVersion) Message.error(e instanceof Error ? e.message : "目录加载失败");
  } finally {
    if (seq === treeVersion) treeBusy.value = false;
  }
}
async function loadRows() {
  const seq = ++listVersion;
  const active = type.value;
  loading.value = true;
  error.value = "";
  const scope = { ...queryFor(node.value), q: keyword.value.trim() || undefined, status: status.value };
  const params = {
    ...scope,
    assignment: view.value === "department" && active === "device" ? assignment.value : undefined,
    page: page.value,
    pageSize: pageSize.value
  };
  const other = active === "channel" ? "device" : "channel";
  try {
    const [list, summary] = await Promise.all([
      listAssets(active, params),
      listAssets(other, { ...scope, page: 1, pageSize: 1 })
    ]);
    if (seq !== listVersion) return;
    if (page.value > 1 && !list.list.length) {
      page.value = Math.max(1, Math.ceil(list.total / pageSize.value));
      return await loadRows();
    }
    rows.value = list.list;
    counts.value[active] = list.total;
    counts.value[other] = summary.total;
    selection.setVisiblePage(visibleSelectable.value);
  } catch (e) {
    if (seq !== listVersion) return;
    rows.value = [];
    selection.setVisiblePage([]);
    counts.value = { device: 0, channel: 0 };
    error.value = e instanceof Error ? e.message : "资源加载失败";
  } finally {
    if (seq === listVersion) loading.value = false;
  }
}
async function refresh() {
  await loadTree();
  await loadRows();
}
function resetRows() {
  selection.clear();
  page.value = 1;
  assignment.value = "all";
  void loadRows();
}
function pick(id: number) {
  selected.value = id;
  showTree.value = false;
  resetRows();
}
function changeView(next: View) {
  if (next === view.value) return;
  preview.value = false;
  view.value = next;
  selected.value = 0;
  keyword.value = "";
  status.value = undefined;
  resetRows();
}
function showKind(k: TargetKind) {
  if (type.value !== k) {
    type.value = k;
    resetRows();
  }
}
const search = useDebounceFn(() => {
  page.value = 1;
  void loadRows();
}, 240);
function selectAll(value: unknown) {
  selection.applyPageSelection(visibleSelectable.value, value ? visibleSelectable.value.map(r => r.id) : []);
}
function check(r: Asset, value: unknown) {
  if (value) selection.add(r);
  else selection.remove(r.id);
}
function locate(n: Folder) {
  detail.value = undefined;
  changeView(n.kind);
  pick(n.id);
}
const editing = ref<{ kind: Kind; parentId: number; editing?: Folder }>();
const civil = ref<{ mode: "pick" | "quick" | "import"; start: string; lock: boolean }>();
const match = ref(false),
  preview = ref(false);
const assign = shallowRef<{ kind: Kind; node?: Folder; items: Asset[] }>();
const sharing = shallowRef<{ node?: Folder; items: Asset[]; all?: boolean }>();
const detail = shallowRef<{ row: Asset; scoped: boolean }>();
const ownership = ref<InstanceType<typeof OwnershipActions>>();
function share(items: Asset[] = [], folder = node.value, all = false) {
  detail.value = undefined;
  sharing.value = { node: folder, items, all };
}
function legacy(items: Asset[]) {
  sharing.value = undefined;
  void ownership.value?.open("legacy", items);
}
function transfer(items: Asset[], folder?: Folder) {
  if (!items.length && !folder) return;
  void ownership.value?.open("transfer", items, folder);
}
function distribute(items: Asset[] = [], folder = node.value) {
  if (view.value === "department") {
    transfer(items, items.length ? undefined : folder);
    return;
  }
  if (!localNodes.value.length) {
    treeAction("create");
    return;
  }
  assign.value = { kind: view.value, node: folder, items };
}
async function afterSave(id?: number, code?: string) {
  editing.value = undefined;
  civil.value = undefined;
  assign.value = undefined;
  selection.clear();
  page.value = 1;
  keyword.value = "";
  status.value = undefined;
  assignment.value = "all";
  await loadTree();
  const next = code ? localNodes.value.find(n => n.code === code)?.id : id;
  if (next != null) selected.value = next;
  await loadRows();
}
async function afterOperation(r: AssignmentResult | GrantApplyResult) {
  selection.applyOperationResult({ changed: r.results.filter(i => i.status !== "failed").map(i => i.deviceId) });
  await refresh();
}
async function remove(items: Asset[]) {
  const folder = node.value;
  if (!folder || folder.kind === "department") return;
  const kind = folder.kind,
    targetKind = type.value;
  Modal.warning({
    title: "移出当前目录",
    content:
      "将从“" +
      folder.name +
      "”移出 " +
      items.length +
      " " +
      unit.value +
      "。仅移除直属关系，设备和通道仍保留。" +
      (targetKind === "channel" ? "移出后将恢复从设备继承的目录。" : ""),
    okText: "确认移出",
    hideCancel: false,
    onBeforeOk: async () => {
      try {
        const result = await saveTree({ kind, action: "remove", id: folder.id, targetKind, targets: items.map(r => r.id) });
        Message.success("已移出 " + result.assigned + " 项");
        selection.clear();
        await refresh();
        return true;
      } catch (e) {
        Message.error(e instanceof Error ? e.message : "移出失败");
        return false;
      }
    }
  });
}
function treeAction(action: TreeAction, n?: Folder) {
  showTree.value = false;
  if (action === "share") {
    share([], n);
    return;
  }
  if (action === "transfer") {
    transfer([], n);
    return;
  }
  if (action === "assign") {
    distribute([], n);
    return;
  }
  const kind = view.value;
  if (kind === "department" || n?.readOnly || !canManage.value) return;
  if (action === "delete" && n) {
    Modal.warning({
      title: "删除空目录",
      content: "确认删除“" + n.name + "”？包含子目录、直属资源或授权的目录无法删除。",
      hideCancel: false,
      okButtonProps: { status: "danger" },
      okText: "确认删除",
      onBeforeOk: async () => {
        try {
          await saveTree({ kind, id: n.id, action: "delete" });
          Message.success("已删除目录");
          await afterSave(selected.value === n.id ? n.parentId : selected.value);
          return true;
        } catch (e) {
          Message.error(e instanceof Error ? e.message : "删除失败");
          return false;
        }
      }
    });
  } else if (kind === "civil" && (action === "create" || action === "quick")) {
    const defaultProvince = data.value.serverId?.slice(0, 2) || "";
    civil.value = {
      mode: action === "create" ? "pick" : "quick",
      start: n?.code || (action === "quick" ? defaultProvince : ""),
      lock: !!n
    };
  } else
    editing.value = {
      kind,
      parentId: action === "edit" ? n?.parentId || 0 : n?.id || 0,
      editing: action === "edit" ? n : undefined
    };
}
async function exportCivil(template = false) {
  const x = await import("xlsx");
  const sheet = x.utils.aoa_to_sheet([
    ["区划编码", "区划名称"],
    ...(template
      ? [
          ["37", "山东省"],
          ["3701", "济南市"]
        ]
      : localNodes.value.map(n => [n.code, n.name]))
  ]);
  sheet["!cols"] = [{ wch: 18 }, { wch: 32 }];
  const book = x.utils.book_new();
  x.utils.book_append_sheet(book, sheet, "行政区划");
  x.writeFile(book, template ? "行政区划导入模板.xlsx" : "行政区划.xlsx");
}
const canAddChild = computed(() => !!node.value && editable.value && (view.value !== "civil" || node.value.code.length < 8));
let mounted = false;
onMounted(async () => {
  await refresh();
  mounted = true;
});
onActivated(() => {
  if (!mounted) return;
  if (history.state?.directoryView) changeView(managedView(history.state.directoryView));
  void refresh();
});
</script>
<template>
  <div class="resource-shell" :class="{ mobile }">
    <s-layout-search class="resource-filters">
      <template #fields>
        <AssetKindSwitch :model-value="type" :counts="counts" @update:model-value="showKind" />
        <div class="asset-filters">
          <a-input
            v-model="keyword"
            allow-clear
            class="asset-search"
            placeholder="搜索名称或国标编号"
            @input="search"
            @clear="search"
            @press-enter="
              () => {
                page = 1;
                loadRows();
              }
            "
            ><template #prefix><Search :size="14" /></template
          ></a-input>
          <a-select
            v-if="view === 'department' && type === 'device'"
            v-model="assignment"
            class="filter"
            @change="
              () => {
                page = 1;
                loadRows();
              }
            "
          >
            <a-option value="all">全部归属</a-option><a-option value="assigned">已分配</a-option
            ><a-option value="unassigned">未分配</a-option>
          </a-select>
          <a-select
            v-model="status"
            class="filter"
            placeholder="全部状态"
            allow-clear
            @change="
              () => {
                page = 1;
                loadRows();
              }
            "
          >
            <a-option value="online">{{ deviceStatusLabel(true) }}</a-option
            ><a-option value="offline">{{ deviceStatusLabel(false) }}</a-option>
          </a-select>
          <a-tooltip content="刷新资源"
            ><a-button
              type="text"
              class="uvp-page-action-btn uvp-refresh-btn refresh-action"
              aria-label="刷新资源"
              @click="refresh"
              ><template #icon><RefreshCw :size="15" :class="{ spinning: loading || treeBusy }" /></template></a-button
          ></a-tooltip>
        </div>
      </template>
      <template #actions>
        <div class="tools" role="group" aria-label="资源操作">
          <a-button
            v-if="editable"
            class="uvp-page-action-btn uvp-create-btn"
            type="primary"
            @click="localNodes.length ? distribute() : treeAction('create')"
          >
            <template #icon><Plus :size="15" /></template>{{ localNodes.length ? "分配资源" : "新建" + viewLabels[view] }}
          </a-button>
          <a-button
            v-if="view === 'department' && canAssign && node"
            class="uvp-page-action-btn"
            type="primary"
            @click="transfer([], node)"
          >
            <template #icon><UsersRound :size="15" /></template>部门移交
          </a-button>
          <a-button
            v-if="canShare && (node ? !node.readOnly : localNodes.length)"
            class="uvp-page-action-btn uvp-select-btn"
            @click="share()"
          >
            <template #icon><Share2 :size="15" /></template>共享目录
          </a-button>
          <a-button v-if="canShare" class="uvp-page-action-btn uvp-sky-btn" @click="share([], undefined, true)">
            <template #icon><ShieldCheck :size="15" /></template>已有授权
          </a-button>
          <a-button v-if="canPreview" class="uvp-page-action-btn uvp-clear-btn" @click="preview = true">
            <template #icon><Network :size="15" /></template>级联预览
          </a-button>
        </div>
      </template>
    </s-layout-search>
    <s-fold-page class="resource-panels" :width="mobile ? 0 : width <= 1080 ? 260 : 320">
      <template #sider>
        <ResourceTree
          v-if="!mobile"
          :nodes="nodes"
          :view="view"
          :selected="selected"
          :busy="treeBusy"
          :manage="canManage"
          :share="canShare"
          :assign="canAssign"
          @view="changeView"
          @pick="pick"
          @action="treeAction"
        />
      </template>
      <template #content>
        <div ref="workspace" class="uvp-list-workspace resource-workspace">
          <div class="resource-top">
            <div class="path-line">
              <nav ref="nav" aria-label="目录位置">
                <a-button v-if="mobile" class="tree-trigger" type="text" aria-label="打开目录树" @click="showTree = true"
                  ><template #icon><ListTree :size="16" /></template
                  ><span v-if="!node || navWidth >= 214">{{ viewLabels[view] }}</span></a-button
                >
                <button class="crumb" type="button" aria-label="全部资源" title="全部资源" @click="pick(0)">
                  <FolderTree v-if="!mobile || node" :size="15" /><span v-if="!node || (!mobile && navWidth > 175)"
                    >全部资源</span
                  >
                </button>
                <a-dropdown v-if="folded" trigger="click" position="bl" @select="(id: unknown) => pick(Number(id))">
                  <button type="button" class="crumb" aria-label="上级目录"><Ellipsis :size="16" /></button>
                  <template #content>
                    <a-doption v-for="n in breadcrumb.slice(0, -1)" :key="n.id" :value="n.id">{{ n.name }}</a-doption>
                  </template>
                </a-dropdown>
                <template v-for="n in breadcrumbs" :key="n.id"
                  ><ChevronRight :size="13" /><button
                    class="crumb"
                    :class="{ current: n.id === selected }"
                    type="button"
                    :title="n.name"
                    @click="pick(n.id)"
                  >
                    <span>{{ n.name }}</span>
                  </button></template
                >
                <a-tag v-if="node?.readOnly" size="small" color="gray">共享 · 只读</a-tag>
              </nav>
              <a-button v-if="canAddChild" size="small" class="child-action uvp-sky-btn" @click="treeAction('create', node)">
                <template #icon><FolderPlus :size="14" /></template>
                {{ view === "group" ? "新建虚拟组织" : view === "civil" ? "添加下级区划" : "新建子目录" }}
              </a-button>
            </div>
            <div v-if="view === 'civil' && canManage" class="civil-tools">
              <div class="civil-group" role="group" aria-label="区划维护">
                <a-button size="small" class="uvp-clear-btn" @click="treeAction('quick')">
                  <template #icon><Zap :size="14" /></template>快速建树
                </a-button>
                <a-button size="small" aria-label="手动新增区划" title="手动新增区划" @click="treeAction('manual')">
                  <template #icon><MapPinPlus :size="14" /></template>手动新增
                </a-button>
                <a-button
                  size="small"
                  class="uvp-select-btn"
                  aria-label="自动关联区划"
                  title="自动关联区划"
                  :disabled="!localNodes.some(n => n.code.length === 6)"
                  @click="match = true"
                >
                  <template #icon><Link2 :size="14" /></template>自动关联
                </a-button>
              </div>
              <div class="civil-group" role="group" aria-label="区划文件">
                <a-button size="small" class="uvp-sky-btn" @click="civil = { mode: 'import', start: '', lock: false }">
                  <template #icon><Upload :size="14" /></template>导入 Excel
                </a-button>
                <a-button
                  size="small"
                  class="uvp-export-btn"
                  title="导出行政区划"
                  aria-label="导出行政区划"
                  :disabled="!localNodes.length"
                  @click="exportCivil()"
                >
                  <template #icon><Download :size="14" /></template>导出区划
                </a-button>
                <a-button size="small" title="下载导入模板" aria-label="下载导入模板" @click="exportCivil(true)">
                  <template #icon><Sheet :size="14" /></template>下载模板
                </a-button>
              </div>
            </div>
          </div>
          <a-alert v-if="view === 'department'" class="dept-note"
            >部门决定设备权属。移交整机时一并移交通道，原目录关系和资源授权会清除。</a-alert
          >
          <div v-if="checked.length" class="batch" role="group" aria-label="批量操作">
            <span class="batch-count" role="status">
              <ListChecks :size="16" aria-hidden="true" />
              <span
                >已选 <strong>{{ checked.length }}</strong> {{ unit }}</span
              >
            </span>
            <div class="batch-actions">
              <a-button v-if="canDistribute" size="small" @click="distribute(checked)">
                <template #icon>
                  <Link2 v-if="view === 'civil'" :size="14" />
                  <FolderPlus v-else-if="view === 'group'" :size="14" />
                  <FolderInput v-else :size="14" />
                </template>
                <span>{{ actionText }}</span>
              </a-button>
              <a-button v-if="canShare" size="small" class="uvp-select-btn" @click="share(checked)">
                <template #icon><Share2 :size="14" /></template>共享授权
              </a-button>
              <a-button v-if="canTransfer" size="small" class="uvp-stop-btn" @click="transfer(checked)">
                <template #icon><UsersRound :size="14" /></template>部门移交
              </a-button>
              <a-button v-if="removableItems.length" size="small" status="danger" @click="remove(removableItems)">
                <template #icon><FolderMinus :size="14" /></template>移出直属资源（{{ removableItems.length }}）
              </a-button>
            </div>
            <a-button size="small" type="text" class="batch-clear" @click="selection.clear()">
              <template #icon><X :size="14" /></template>清空选择
            </a-button>
          </div>
          <a-alert v-if="error" type="error">{{ error }} <a-link @click="refresh">重试</a-link></a-alert>
          <a-table
            class="uvp-data-table resource-table gb-asset-table"
            row-key="id"
            :key="type"
            :data="rows"
            :loading="loading"
            :pagination="pager"
            :scroll="{ x: columns.minimum, y: '100%' }"
            :bordered="false"
            @page-change="
              (p: number) => {
                page = p;
                loadRows();
              }
            "
            @page-size-change="
              (s: number) => {
                pageSize = s;
                page = 1;
                loadRows();
              }
            "
          >
            <template #columns>
              <a-table-column v-if="selecting" :width="42" align="center">
                <template #title
                  ><a-checkbox
                    aria-label="选择本页"
                    :disabled="!visibleSelectable.length"
                    :model-value="allChecked"
                    :indeterminate="!allChecked && !!selection.currentPageKeys.value.length"
                    @change="selectAll"
                /></template>
                <template #cell="{ record }"
                  ><a-checkbox
                    :aria-label="'选择' + assetName(record)"
                    :model-value="selection.currentPageKeys.value.includes(record.id)"
                    :disabled="record.sharedOnly"
                    @change="(v: unknown) => check(record, v)"
                /></template>
              </a-table-column>
              <a-table-column :title="(type === 'device' ? '设备' : '通道') + '名称 / 国标编号'" :width="columns.name">
                <template #cell="{ record }">
                  <button class="asset-link" type="button" @click="detail = { row: record, scoped: false }">
                    <AssetName :row="record" />
                  </button>
                </template>
              </a-table-column>
              <a-table-column
                v-if="columns.kind"
                :title="type === 'device' ? '设备类型' : '通道类型'"
                :width="columns.kind"
                ellipsis
                tooltip
              >
                <template #cell="{ record }">{{
                  type === "device" ? deviceTypeShortLabel(record.deviceType) : channelTypeLabel(record.channelType)
                }}</template>
              </a-table-column>
              <a-table-column title="状态" :width="columns.status" align="center">
                <template #cell="{ record }"><AssetStatus :status="record.status" /></template>
              </a-table-column>
              <a-table-column v-if="type === 'device'" title="所属 / 总通道" :width="columns.relation">
                <template #cell="{ record }">
                  <a-link
                    class="uvp-table-action--preview"
                    :disabled="!record.channelCount"
                    @click="detail = { row: record, scoped: true }"
                    >{{ record.directoryCount ?? record.channelCount }} / {{ record.channelCount }}<ChevronDown :size="13"
                  /></a-link>
                </template>
              </a-table-column>
              <a-table-column v-else title="所属设备" :width="columns.relation" ellipsis tooltip>
                <template #cell="{ record }">{{ channelDeviceName(record) }}</template>
              </a-table-column>
              <a-table-column v-if="columns.vendor" title="厂商 / 型号" :width="columns.vendor">
                <template #cell="{ record }">
                  <div v-if="!record.sharedOnly && (record.manufacturer || record.model)" class="vendor-info">
                    <span :title="record.manufacturer || record.model">{{ record.manufacturer || record.model }}</span>
                    <small v-if="record.manufacturer && record.model" :title="record.model">{{ record.model }}</small>
                  </div>
                  <span v-else class="muted">—</span>
                </template>
              </a-table-column>
              <a-table-column v-if="columns.department" title="归属部门" :width="columns.department" ellipsis tooltip>
                <template #cell="{ record }">{{ index.departmentName(record) }}</template>
              </a-table-column>
              <a-table-column
                :title="
                  view === 'department' ? '归属部门' : view === 'group' ? '所属分组' : view === 'civil' ? '所在区划' : '所在目录'
                "
                :min-width="90"
              >
                <template #cell="{ record }">
                  <span v-if="!paths(record).length" class="muted">{{ record.sharedOnly ? "共享资源" : "未分配" }}</span>
                  <a-tooltip v-else :content="pathLabel(record, true)"
                    ><span class="path">{{ pathLabel(record) }}</span></a-tooltip
                  >
                </template>
              </a-table-column>
              <a-table-column
                title="操作"
                :width="actionWidth"
                align="center"
                :fixed="mobile || contentWidth >= 640 ? 'right' : ''"
              >
                <template #cell="{ record }">
                  <div class="uvp-table-actions" :class="{ 'icon-actions': iconActions }">
                    <a-link
                      class="uvp-table-action uvp-table-action--detail"
                      :aria-label="assetName(record) + '详情'"
                      @click="detail = { row: record, scoped: false }"
                    >
                      <template #icon><Eye :size="iconActions ? 16 : 13" /></template><span v-if="!iconActions">详情</span>
                    </a-link>
                    <template v-if="!record.sharedOnly">
                      <a-link
                        v-if="!mobile && canDistribute"
                        class="uvp-table-action uvp-table-action--assign"
                        @click="distribute([record])"
                      >
                        <template #icon><FolderInput :size="13" /></template><span>{{ actionText }}</span>
                      </a-link>
                      <a-link
                        v-else-if="!mobile && view === 'department' && canTransfer"
                        class="uvp-table-action uvp-table-action--assign"
                        @click="transfer([record])"
                      >
                        <template #icon><UsersRound :size="13" /></template><span>移交</span>
                      </a-link>
                      <a-dropdown
                        v-if="canShare || removable(record) || transferInMenu || (mobile && canDistribute)"
                        trigger="click"
                        position="br"
                      >
                        <a-link class="uvp-table-action uvp-table-action--more" :aria-label="assetName(record) + '更多操作'">
                          <template #icon><Ellipsis :size="iconActions ? 16 : 13" /></template
                          ><span v-if="!iconActions">更多</span>
                        </a-link>
                        <template #content>
                          <a-doption v-if="mobile && canDistribute" class="device-action-menu-item" @click="distribute([record])"
                            ><FolderInput :size="14" /><span>{{ actionText }}</span></a-doption
                          >
                          <a-doption v-if="canShare" class="device-action-menu-item" @click="share([record])"
                            ><Share2 :size="14" /><span>共享授权</span></a-doption
                          >
                          <a-doption
                            v-if="canShare && type === 'device'"
                            class="device-action-menu-item"
                            @click="legacy([record])"
                            ><FolderTree :size="14" /><span>原整机共享</span></a-doption
                          >
                          <a-doption v-if="transferInMenu" class="device-action-menu-item" @click="transfer([record])"
                            ><UsersRound :size="14" /><span>部门移交</span></a-doption
                          >
                          <a-doption
                            v-if="removable(record)"
                            class="device-action-menu-item device-delete-menu-item"
                            @click="remove([record])"
                            ><FolderMinus :size="14" /><span>移出当前目录</span></a-doption
                          >
                        </template>
                      </a-dropdown>
                    </template>
                  </div>
                </template>
              </a-table-column>
            </template>
            <template #empty>
              <a-empty :description="keyword || status ? '没有匹配的资源' : node ? '当前目录暂无资源' : '暂无可见资源'">
                <template v-if="node && editable && !keyword && !status" #extra
                  ><a-link @click="distribute()">分配资源</a-link></template
                >
              </a-empty>
            </template>
          </a-table>
        </div>
      </template>
    </s-fold-page>
    <a-drawer v-if="mobile" v-model:visible="showTree" placement="left" :width="310" :header="false" :footer="false">
      <ResourceTree
        :nodes="nodes"
        :view="view"
        :selected="selected"
        :busy="treeBusy"
        :manage="canManage"
        :share="canShare"
        :assign="canAssign"
        @view="changeView"
        @pick="pick"
        @action="treeAction"
      />
    </a-drawer>
    <NodeDialog
      v-if="editing"
      v-bind="editing"
      :nodes="localNodes"
      :server-id="data.serverId"
      @close="editing = undefined"
      @saved="afterSave"
    />
    <CivilPicker
      v-if="civil"
      v-bind="civil"
      :nodes="localNodes"
      @close="civil = undefined"
      @saved="(code: string) => afterSave(undefined, code)"
    />
    <MatchChannels
      v-if="match"
      :folders="localNodes"
      @done="
        (n: number) => {
          match = false;
          if (n) {
            Message.success('已关联 ' + n + ' 路通道');
            refresh();
          }
        }
      "
    />
    <AssignResources
      v-if="assign"
      v-bind="assign"
      :type="type"
      :nodes="localNodes"
      :index="index"
      @close="assign = undefined"
      @done="afterSave"
    />
    <GrantDrawer
      v-if="sharing"
      v-bind="sharing"
      :nodes="localNodes"
      :index="index"
      :data="data"
      @close="sharing = undefined"
      @legacy="legacy(sharing.items)"
    />
    <AssetDetails
      v-if="detail"
      v-bind="detail"
      :index="index"
      :node="node"
      :can-share="canShare"
      @close="detail = undefined"
      @share="(r: Asset) => share([r])"
      @locate="locate"
    />
    <OwnershipActions ref="ownership" :departments="deptTree" @done="afterOperation" />
    <CascadePreview v-if="preview && canPreview" :node="node" @close="preview = false" />
  </div>
</template>

<style scoped lang="scss">
.resource-shell {
  display: flex;
  flex-direction: column;
  min-width: 0;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}
.resource-panels {
  flex: 1;
  gap: 0;
  min-height: 0;
  background: transparent;
  :deep(.layout-sider) {
    box-sizing: border-box;
    background: transparent;
    border-right: 1px solid var(--uvp-panel-border);
  }
  :deep(.sider-content),
  :deep(.content) {
    padding: 0 !important;
  }
  :deep(.layout-sider .packup-btn) {
    z-index: 3;
    color: var(--uvp-text-secondary);
    background: var(--uvp-panel-bg);
    border: 1px solid var(--uvp-panel-border);
    box-shadow: 0 0 10px rgb(0 0 0 / 5%);
  }
}
.resource-workspace {
  min-height: 0;
  overflow: hidden;
  container: resource-table / inline-size;
}
.resource-top,
.path-line,
.civil-tools,
.civil-group,
nav,
.tools,
.batch-count,
.batch-actions,
.crumb {
  display: flex;
  align-items: center;
}
.resource-top {
  box-sizing: border-box;
  flex: none;
  flex-wrap: wrap;
  gap: 0 10px;
  padding: 0 14px;
  border-bottom: 1px solid var(--uvp-panel-border);
}
.path-line {
  flex: 1 1 112px;
  gap: 10px;
  min-width: 0;
  height: 41px;
  &:has(.child-action) {
    flex-basis: 232px;
  }
}
.resource-top .child-action,
.civil-group > button {
  min-width: 0;
  height: var(--uvp-btn-h-sm);
  padding-inline: 8px;
  font-size: var(--uvp-btn-fs-sm);
  white-space: nowrap;
  :deep(.arco-btn-icon) {
    margin-right: 5px;
  }
}
.child-action,
.path-line .tree-trigger {
  flex: none;
}
.path-line .tree-trigger {
  min-width: 0;
  padding-inline: 4px;
}
.civil-tools {
  flex: none;
  gap: 10px;
  max-width: 100%;
  min-height: 40px;
  margin-left: auto;
}
.civil-group {
  gap: 4px;
  & + & {
    position: relative;
    padding-left: 10px;
    &::before {
      position: absolute;
      left: 0;
      height: 16px;
      content: "";
      border-left: 1px solid var(--uvp-panel-border);
    }
  }
  > button:not(:hover, :focus-visible, :active) {
    background: transparent;
    border-color: transparent;
    box-shadow: none;
  }
}
nav {
  flex: 1;
  gap: 5px;
  min-width: 0;
  overflow-x: auto;
  font-size: 13px;
  color: var(--uvp-text-tertiary);
  scrollbar-width: thin;
  > svg {
    flex: none;
  }
}
.crumb,
.asset-link {
  min-width: 0;
  padding: 0;
  font: inherit;
  color: inherit;
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  &:hover {
    color: var(--uvp-brand);
  }
}
.crumb {
  flex: none;
  gap: 6px;
  padding: 4px 1px;
  white-space: nowrap;
}
.current {
  flex: 0 1 auto;
  font-size: 14px;
  font-weight: 650;
  color: var(--uvp-text-primary);
  span {
    overflow: hidden;
    text-overflow: ellipsis;
  }
}
.tools {
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
  max-width: 100%;
  &:empty {
    display: none;
  }
}
.tools .uvp-page-action-btn {
  padding-inline: 10px;
  font-size: 13px;
}
.resource-filters {
  container: directory-bar / inline-size;
  flex: none;
  margin: 0;
}
.resource-filters :deep(.uvp-search-panel__surface) {
  display: flex;
  align-items: center;
  padding: 12px 14px;
  background: transparent;
  border: 0;
  border-bottom: 1px solid var(--uvp-panel-border);
  border-radius: 0;
  box-shadow: none;
}
.resource-filters :deep(.uvp-search-panel__main) {
  display: flex;
  flex: 1;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: flex-end;
}
.resource-filters :deep(.uvp-search-panel__fields) {
  flex: 1 1 492px;
  flex-wrap: nowrap;
  gap: 8px;
  justify-content: flex-end;
  &:has(.filter + .filter) {
    flex-basis: 606px;
  }
}
.resource-filters :deep(.uvp-search-panel__actions) {
  justify-content: flex-end;
  max-width: 100%;
  &:not(:has(button)) {
    display: none;
  }
}
.asset-filters {
  display: flex;
  gap: 8px;
  align-items: center;
  min-width: 0;
}
.asset-filters .asset-search {
  width: 300px;
  min-width: 0;
}
.asset-filters :deep(.filter) {
  flex: none;
  width: 106px;
}
.resource-filters .asset-filters .refresh-action {
  width: 40px;
  min-width: 40px;
  padding: 0;
}
.dept-note {
  border-radius: 0;
}
.batch {
  display: grid;
  flex: none;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: 6px 14px;
  align-items: center;
  padding: 7px 14px;
  background: var(--uvp-sidebar-active-bg);
  border-bottom: 1px solid var(--uvp-panel-border);
  button {
    gap: 5px;
    min-width: 0;
    height: var(--uvp-btn-h-sm);
    padding-inline: var(--uvp-btn-pad-sm);
    font-size: var(--uvp-btn-fs-sm);
    border-radius: var(--uvp-btn-radius-sm);
    :deep(.arco-btn-icon) {
      margin-right: 0;
    }
  }
}
.batch-count {
  gap: 7px;
  font-size: 13px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--uvp-brand);
  white-space: nowrap;
  strong {
    font-size: 15px;
  }
}
.batch-actions {
  flex-wrap: wrap;
  gap: 8px;
  &:empty {
    display: none;
  }
  &::before {
    height: 16px;
    margin-right: 6px;
    content: "";
    border-left: 1px solid var(--uvp-secondary-action-border);
  }
}
.batch .batch-clear {
  grid-area: 1 / 3;
  color: var(--uvp-text-secondary);
  &:hover,
  &:focus-visible {
    color: var(--uvp-brand);
  }
}
.resource-table {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
}
.resource-table :deep(.arco-spin) {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
}
.resource-table :deep(.arco-table-container) {
  flex: 1;
  min-height: 0;
  border: 0;
  border-radius: 0;
  box-shadow: none;
}
.resource-table :deep(.arco-table-cell) {
  padding: 10px;
  font-size: 13px;
}

@media (width <= 1379px) {
  .resource-table :deep(.arco-table-cell) {
    padding: 10px 6px;
  }
}
.resource-table :deep(.arco-table-td) {
  height: 60px;
}
.resource-table .icon-actions .uvp-table-action {
  box-sizing: border-box;
  width: 32px;
  min-height: 32px;
}
.resource-table :deep(.arco-table-pagination) {
  padding: 10px 14px;
  margin: 0;
  border-top: 1px solid var(--uvp-panel-border);
}
.vendor-info {
  display: grid;
  gap: 3px;
  min-width: 0;
  line-height: 1.35;
  span,
  small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  small {
    font-size: 12px;
    color: var(--uvp-text-tertiary);
  }
}
.asset-link,
.path {
  display: block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.muted {
  color: var(--uvp-text-tertiary);
}
.spinning {
  animation: rotate 0.8s linear infinite;
}

@keyframes rotate {
  to {
    transform: rotate(360deg);
  }
}
.mobile :deep(.layout-sider) {
  display: none;
}

@container directory-bar (width < 1100px) {
  .tools {
    gap: 6px;
  }
  .tools .uvp-page-action-btn {
    gap: 4px;
    padding-inline: 8px;
    font-size: 12px;
    :deep(.arco-btn-icon) {
      margin: 0;
    }
  }
}

@container directory-bar (width < 875px) {
  .resource-filters :deep(.uvp-search-panel__actions) {
    flex-basis: 100%;
  }
  .tools .uvp-page-action-btn {
    height: var(--uvp-btn-h-md);
  }
}

@container directory-bar (width < 555px) {
  .resource-filters :deep(.uvp-search-panel__surface) {
    padding: 10px;
  }
  .resource-filters :deep(.uvp-search-panel__fields) {
    flex-wrap: wrap;
  }
  .asset-filters {
    flex-basis: 100%;
    .asset-search {
      flex: 1;
    }
    &:has(.filter + .filter) {
      flex-wrap: wrap;
      .asset-search {
        flex-basis: 100%;
      }
      :deep(.filter) {
        flex: 1;
      }
    }
  }
  .tools {
    width: 100%;
  }
  .tools .uvp-page-action-btn {
    flex: 1 1 auto;
    min-width: 0;
    padding-inline: 4px;
  }
}

@container directory-bar (width < 395px) {
  .tools .uvp-page-action-btn :deep(.arco-btn-icon) {
    display: none;
  }
}

@container resource-table (width < 850px) {
  .resource-top {
    column-gap: 6px;
    padding-inline: 10px;
  }
  .civil-tools {
    gap: 6px;
  }
  .civil-group {
    gap: 2px;
    & + & {
      padding-left: 6px;
    }
    > button {
      padding-inline: 3px;
      :deep(.arco-btn-icon) {
        margin-right: 3px;
      }
    }
  }
}

@container resource-table (width < 750px) {
  .batch {
    column-gap: 10px;
    padding-inline: 10px;
    button {
      padding-inline: 5px;
    }
  }
  .batch-actions {
    gap: 6px;
    &::before {
      display: none;
    }
  }
}

@container resource-table (width < 650px) {
  .batch-actions:has(> :nth-child(4)) {
    grid-column: 1 / -1;
  }
}

@container resource-table (width < 575px) {
  .batch-actions {
    grid-column: 1 / -1;
  }
}

@container resource-table (width < 520px) {
  .batch-actions {
    button {
      flex: 1 0 auto;
    }
    &:has(> :nth-child(4)) button {
      flex-basis: 40%;
      min-width: max-content;
    }
  }
  .resource-top {
    padding-inline: 9px;
  }
  .civil-tools {
    display: grid;
    gap: 4px;
    width: 100%;
    padding-bottom: 6px;
  }
  .civil-group {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    & + & {
      padding-left: 0;
      &::before {
        display: none;
      }
    }
  }
}
</style>

<style scoped lang="scss" src="../components/asset-table-actions.scss"></style>
