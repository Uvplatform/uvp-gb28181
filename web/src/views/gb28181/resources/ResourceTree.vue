<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { useVirtualList } from "@vueuse/core";
import {
  ChevronsDownUp,
  ChevronsUpDown,
  ChevronRight,
  Ellipsis,
  Folder,
  FolderTree,
  FolderPlus,
  Info,
  MapPin,
  Search
} from "@lucide/vue";
import DirectoryChooser from "../components/DirectoryChooser.vue";
import { managedView, treeIndent, viewLabels } from "../components/directoryViews";
import { ancestry, visibleRows, type Folder as Node, type View } from "./directory";
export type TreeAction = "create" | "quick" | "manual" | "edit" | "delete" | "assign" | "share" | "transfer";
const props = defineProps<{
  nodes: Node[];
  view: View;
  selected: number;
  busy: boolean;
  manage: boolean;
  share: boolean;
  assign: boolean;
  cascade?: boolean;
}>();
const emit = defineEmits<{ pick: [id: number]; view: [view: View]; action: [action: TreeAction, node?: Node] }>();
const expanded = ref(new Set<number>()),
  keyword = ref(""),
  hide = ref(false),
  menu = ref(0);
const rows = computed(() => visibleRows(props.nodes, keyword.value, hide.value && props.view === "civil", expanded.value));
const rowHeight = 32;
const { list, containerProps, wrapperProps, scrollTo } = useVirtualList(rows, { itemHeight: rowHeight, overscan: 8 });
const openAll = computed(() => rows.value.some(r => r.branch && !r.open));
function reset() {
  keyword.value = "";
  hide.value = false;
  menu.value = 0;
  expanded.value = new Set(props.view === "civil" && !props.cascade ? [] : props.nodes.filter(n => !n.parentId).map(n => n.id));
  if (containerProps.ref.value) scrollTo(0);
}
watch(() => props.view, reset, { immediate: true });
watch(
  () => props.nodes,
  (nodes, old) => {
    if (!old.length && nodes.length) reset();
  }
);
watch(
  () => [props.nodes, props.selected] as const,
  async () => {
    const chain = ancestry(props.nodes, props.selected);
    for (const n of chain.slice(0, -1)) expanded.value.add(n.id);
    if (!chain.length) return;
    if (!chain.at(-1)?.devices) hide.value = false;
    await nextTick();
    const index = rows.value.findIndex(row => row.node.id === props.selected);
    const el = containerProps.ref.value;
    if (index < 0 || !el) return;
    if (index * rowHeight < el.scrollTop || (index + 1) * rowHeight > el.scrollTop + el.clientHeight)
      scrollTo(Math.max(0, index - 2));
  },
  { immediate: true }
);
watch([keyword, hide], () => {
  if (containerProps.ref.value) scrollTo(0);
  menu.value = 0;
});
function toggle(id: number) {
  if (expanded.value.has(id)) expanded.value.delete(id);
  else expanded.value.add(id);
}
function pick(n: Node) {
  expanded.value.add(n.id);
  emit("pick", n.id);
}
function canOpen(n: Node) {
  return !n.readOnly && (props.share || (n.kind === "department" ? props.assign : props.manage));
}
function onAction(action: unknown, node: Node) {
  menu.value = 0;
  emit("action", action as TreeAction, node);
}
function showMenu(n: Node) {
  if (canOpen(n)) menu.value = n.id;
}
function changeHide(value: unknown) {
  hide.value = Boolean(value);
  if (hide.value && !props.nodes.find(n => n.id === props.selected)?.devices) emit("pick", 0);
}
</script>

<template>
  <aside class="resource-tree" aria-label="资源目录树">
    <header class="directory-head">
      <template v-if="cascade">
        <strong class="cascade-tree-title"><FolderTree :size="16" />本地资源</strong>
        <a-link v-if="selected" @click="emit('pick', 0)">清除筛选</a-link>
      </template>
      <DirectoryChooser v-else :view="view" management @select="emit('view', managedView($event))" />
      <div class="directory-actions">
        <a-tooltip :content="openAll ? '展开全部' : '折叠全部'">
          <button
            class="icon-button"
            type="button"
            :aria-label="openAll ? '展开全部' : '折叠全部'"
            :disabled="!nodes.length || !!keyword"
            @click="expanded = openAll ? new Set(nodes.map(n => n.id)) : new Set()"
          >
            <component :is="openAll ? ChevronsUpDown : ChevronsDownUp" :size="14" />
          </button>
        </a-tooltip>
        <a-tooltip v-if="manage && view !== 'department'" :content="'新建' + viewLabels[view]">
          <button
            class="icon-button create"
            type="button"
            :aria-label="'新建' + viewLabels[view]"
            @click="emit('action', 'create')"
          >
            <FolderPlus :size="14" />
          </button>
        </a-tooltip>
      </div>
    </header>
    <div v-if="cascade" class="cascade-views" role="group" aria-label="本地资源筛选">
      <button
        v-for="key in ['civil', 'group'] as const"
        :key="key"
        type="button"
        :aria-pressed="view === key"
        @click="emit('view', key)"
      >
        {{ viewLabels[key] }}
      </button>
    </div>
    <label class="directory-search">
      <Search :size="13" />
      <input v-model="keyword" type="search" placeholder="搜索目录名称或编码" aria-label="搜索目录名称或编码" />
    </label>
    <a-checkbox v-if="!cascade && view === 'civil'" class="hide-empty" :model-value="hide" @change="changeHide"
      >隐藏空区划</a-checkbox
    >
    <a-spin :loading="busy" class="directory-tree-wrap">
      <div v-bind="containerProps" class="directory-tree" role="tree" @scroll.passive="menu = 0">
        <div v-bind="wrapperProps">
          <div
            v-for="{ data: { node, depth, open, branch } } in list"
            :key="node.id"
            role="treeitem"
            :aria-expanded="branch ? open : undefined"
            :aria-selected="node.id === selected"
            class="directory-row"
            :aria-level="depth + 1"
            :class="{ active: node.id === selected, context: menu === node.id }"
            :style="{ paddingLeft: treeIndent(Math.min(depth, 6)) }"
            @contextmenu.prevent="showMenu(node)"
          >
            <button
              class="twist-button"
              type="button"
              :class="{ hidden: !branch, expanded: open }"
              :disabled="!branch"
              :aria-label="open ? '折叠' : '展开'"
              @click="toggle(node.id)"
            >
              <ChevronRight :size="12" />
            </button>
            <button
              type="button"
              class="directory-node"
              :title="[node.name, node.code, node.readOnly ? '共享目录 · 只读' : ''].filter(Boolean).join(' · ')"
              @click="pick(node)"
            >
              <component :is="view === 'civil' ? MapPin : view === 'group' ? FolderTree : Folder" :size="13" />
              <span class="node-name">{{ node.name }}</span>
              <span class="node-count">{{ cascade ? node.channels : node.devices }}</span>
            </button>
            <a-dropdown
              v-if="canOpen(node)"
              trigger="click"
              position="br"
              :popup-visible="menu === node.id"
              @popup-visible-change="
                (v: boolean) => {
                  if (v) menu = node.id;
                  else if (menu === node.id) menu = 0;
                }
              "
              @select="onAction($event, node)"
            >
              <button type="button" class="icon-button more" :aria-label="node.name + '操作'"><Ellipsis :size="15" /></button>
              <template #content>
                <template v-if="view !== 'department' && manage">
                  <a-doption v-if="view !== 'civil' || node.code.length < 8" value="create">{{
                    view === "group" ? "新建虚拟组织" : view === "civil" ? "添加下级区划" : "新建子目录"
                  }}</a-doption>
                  <a-doption v-if="view === 'civil' && node.code.length <= 6" value="quick">快速补齐下级</a-doption>
                  <a-doption v-if="view === 'civil' && node.code.length < 8" value="manual">手动新增下级</a-doption>
                  <a-doption value="edit">编辑目录</a-doption>
                  <a-doption value="assign">分配资源</a-doption>
                </template>
                <a-doption v-if="view === 'department' && assign" value="transfer">移交本部门设备</a-doption>
                <a-doption v-if="share" value="share">共享目录</a-doption>
                <a-doption v-if="view !== 'department' && manage" value="delete" class="remove-option">删除空目录</a-doption>
              </template>
            </a-dropdown>
          </div>
        </div>
        <div v-if="!rows.length && !busy" class="tree-empty">
          <a-empty :description="keyword ? '没有匹配的目录' : hide ? '没有已关联资源的区划' : '暂无' + viewLabels[view]" />
          <a-button v-if="manage && view !== 'department' && !keyword && !hide" type="text" @click="emit('action', 'create')"
            >新建{{ viewLabels[view] }}</a-button
          >
        </div>
      </div>
    </a-spin>
    <footer>
      <Info :size="13" /><span>{{ cascade ? "含下级 · 按通道去重计数" : "含下级 · 按设备去重计数" }}</span>
    </footer>
  </aside>
</template>
<style scoped src="../components/directory-tree.css"></style>
<style scoped lang="scss">
.resource-tree {
  display: flex;
  flex-direction: column;
  min-width: 0;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  color: var(--uvp-text-secondary);
}
.cascade-tree-title {
  display: flex;
  gap: 6px;
  align-items: center;
  color: var(--uvp-text-primary);
  svg {
    color: var(--uvp-brand);
  }
}
.cascade-views {
  display: flex;
  gap: 2px;
  padding: 3px;
  margin: 10px 12px 0;
  background: var(--uvp-dialog-control-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 9px;
  button {
    flex: 1;
    padding: 5px 0;
    font-size: 13px;
    color: var(--uvp-text-secondary);
    cursor: pointer;
    background: transparent;
    border: 0;
    border-radius: 6px;
    &[aria-pressed="true"] {
      font-weight: 600;
      color: var(--uvp-brand-strong);
      background: var(--uvp-brand-soft);
    }
  }
}
.icon-button.create {
  color: var(--uvp-brand);
}
.icon-button:disabled {
  pointer-events: none;
  opacity: 0.5;
}
.hide-empty {
  align-self: flex-start;
  margin: 0 10px 8px;
  font-size: 12px;
}
.directory-tree-wrap {
  display: block;
}
.directory-row {
  &.context {
    color: var(--uvp-text-primary);
    background: var(--uvp-sidebar-active-bg);
  }
  .more {
    display: none;
    flex: none;
  }
  &:hover .more,
  &:focus-within .more,
  &.active .more,
  &.context .more {
    display: inline-grid;
  }
}
.remove-option {
  color: rgb(var(--danger-6));
}
footer {
  display: flex;
  gap: 6px;
  align-items: center;
  padding: 14px 12px;
  font-size: 12px;
  color: var(--uvp-text-tertiary);
  border-top: 1px solid var(--uvp-panel-border);
}
.tree-empty {
  padding: 30px 0;
  text-align: center;
}
</style>
