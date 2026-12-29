<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from "vue";
import { useDebounceFn, useMediaQuery } from "@vueuse/core";
import { Checkbox, Message } from "@arco-design/web-vue";
import { Search } from "@lucide/vue";
import AssetKindSwitch from "../components/AssetKindSwitch.vue";
import { useCrossPageSelection } from "../device-assignment/useCrossPageSelection";
import {
  assetName,
  channelDeviceName,
  isChannel,
  listAssets,
  folderOptions,
  saveTree,
  type Asset,
  type TargetKind,
  type Folder,
  type Kind,
  type DirectoryIndex
} from "./directory";
import { viewLabels } from "../components/directoryViews";
import AssetName from "./AssetName.vue";
import AssetStatus from "./AssetStatus.vue";
const props = defineProps<{
  kind: Kind;
  node?: Folder;
  nodes: Folder[];
  index: DirectoryIndex;
  type: TargetKind;
  items: Asset[];
}>();
const emit = defineEmits<{ close: []; done: [target: number] }>();
const fixed = props.items.length > 0;
const narrow = useMediaQuery("(max-width: 640px)");
const type = ref(props.type),
  target = ref<number | undefined>(fixed ? undefined : props.node?.id);
const options = computed(() => folderOptions(props.nodes));
const destination = computed(() => props.nodes.find(n => n.id === target.value));
const keyword = ref(""),
  assignment = ref<"all" | "assigned" | "unassigned">("all"),
  page = ref(1),
  pageSize = ref(10),
  total = ref(0),
  busy = ref(false),
  saving = ref(false),
  error = ref("");
const rows = shallowRef<Asset[]>([]);
const list = ref<HTMLElement>();
const selection = useCrossPageSelection<Asset>();
const selected = computed(() => (fixed ? props.items : selection.selectedDevices.value));
const selectable = computed(() => rows.value.filter(row => !row.sharedOnly));
const pageKeys = selection.currentPageKeys;
const allChecked = computed(() => selectable.value.length > 0 && pageKeys.value.length === selectable.value.length);
function selectPage(checked: unknown) {
  selection.applyPageSelection(selectable.value, checked ? selectable.value.map(row => row.id) : []);
}
const candidates = computed(() =>
  (fixed ? props.items : rows.value).map(row => {
    const folders = props.index.effective(row, props.kind);
    return {
      row,
      relation: isChannel(row) ? channelDeviceName(row) : String(row.channelCount ?? "—"),
      department: props.index.departmentName(row),
      label: row.sharedOnly ? "共享资源 · 只读" : folders.map(n => n.name).join("、") || "未分配",
      path: folders.map(props.index.path).join("、")
    };
  })
);
const unit = computed(() => (type.value === "device" ? "台设备" : "路通道"));
const title = computed(() => {
  if (!fixed) return "分配资源";
  if (props.kind === "group") return "加入业务分组";
  if (props.kind === "civil") return "关联行政区划";
  return "移动到" + viewLabels[props.kind];
});
const changes = computed(() => selected.value.filter(r => !props.index.direct(r).some(n => n.id === target.value)));
const moving = computed(() => changes.value.filter(r => props.index.direct(r).some(n => n.kind === props.kind)).length);
let seq = 0;
async function load() {
  if (fixed) return;
  const current = ++seq;
  busy.value = true;
  error.value = "";
  try {
    const data = await listAssets(type.value, {
      ...(assignment.value === "all" ? {} : { directoryView: props.kind, directoryKey: `${props.kind}:${assignment.value}:0` }),
      q: keyword.value.trim() || undefined,
      page: page.value,
      pageSize: pageSize.value
    });
    if (current !== seq) return;
    rows.value = data.list;
    total.value = data.total;
    for (const row of rows.value) if (row.sharedOnly) selection.remove(row.id);
    selection.setVisiblePage(selectable.value);
    if (list.value) list.value.scrollTop = 0;
  } catch (e) {
    if (current !== seq) return;
    rows.value = [];
    selection.setVisiblePage([]);
    error.value = e instanceof Error ? e.message : "加载失败";
  } finally {
    if (seq === current) busy.value = false;
  }
}
watch(type, () => {
  selection.clear();
  rows.value = [];
  total.value = 0;
  keyword.value = "";
  page.value = 1;
  void load();
});
function firstPage() {
  page.value = 1;
  void load();
}
watch(assignment, firstPage);
const search = useDebounceFn(firstPage, 240);
onMounted(load);
async function save() {
  if (saving.value || busy.value || !destination.value || !changes.value.length || changes.value.length > 500) return;
  const id = destination.value.id;
  saving.value = true;
  error.value = "";
  try {
    const r = await saveTree({
      action: "assign",
      kind: props.kind,
      id,
      targetKind: type.value,
      targets: changes.value.map(r => r.id)
    });
    Message.success("已分配 " + r.assigned + " " + unit.value);
    emit("done", id);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "保存失败";
  } finally {
    saving.value = false;
  }
}
</script>
<template>
  <a-modal
    visible
    role="dialog"
    aria-modal="true"
    :aria-label="title"
    modal-class="uvp-system-dialog resource-assign-dialog"
    :width="fixed ? 'min(620px, 94vw)' : 'min(760px, 94vw)'"
    :title="title"
    :esc-to-close="!saving"
    :closable="!saving"
    :mask-closable="false"
    @cancel="emit('close')"
  >
    <div class="assign-pane">
      <div class="destination">
        <span>{{ kind === "area" ? "目标目录" : "目标" + viewLabels[kind] }}</span>
        <a-tree-select
          v-model="target"
          :disabled="saving"
          allow-search
          placeholder="请选择目标目录"
          :data="options"
          :virtual-list-props="{ height: 260 }"
        />
        <small v-if="destination?.parentId" :title="index.path(destination)">{{ index.path(destination) }}</small>
      </div>
      <a-alert v-if="kind === 'group'">资源可加入多个业务分组，原有分组会保留。</a-alert>
      <a-alert v-else
        >{{ type === "device" ? "整机分配后，单独指定过目录的通道保持原位置。" : "单独分配后，通道优先使用本次指定的目录。"
        }}{{ moving ? "将移动 " + moving + " " + unit + "。" : "" }}</a-alert
      >
      <div v-if="!fixed" class="controls">
        <AssetKindSwitch v-model="type" :disabled="saving" />
        <a-select v-model="assignment" aria-label="分配状态" class="assignment-filter" :disabled="saving">
          <a-option value="all">全部分配状态</a-option>
          <a-option value="assigned">已分配</a-option>
          <a-option value="unassigned">未分配</a-option>
        </a-select>
        <a-input v-model="keyword" :disabled="saving" allow-clear placeholder="搜索名称或国标编号" @update:model-value="search">
          <template #prefix><Search :size="14" /></template>
        </a-input>
      </div>
      <div class="resource-choices">
        <a-spin :loading="busy" class="candidates">
          <div ref="list" class="candidate-list" :class="{ fixed }">
            <div class="selection-info">
              <div class="selection-summary">
                <a-checkbox
                  v-if="!fixed"
                  :model-value="allChecked"
                  :indeterminate="!allChecked && !!pageKeys.length"
                  :disabled="busy || saving || !selectable.length"
                  @change="selectPage"
                  >全选本页</a-checkbox
                >
                <span aria-live="polite">已选 {{ selected.length }} {{ unit }}</span>
                <a-link v-if="!fixed && selected.length" :disabled="saving" @click="selection.clear">清空选择</a-link>
              </div>
              <span class="status-title">状态</span>
              <span class="relation" :class="{ numeric: type === 'device' }">{{
                type === "device" ? "通道数" : "所属设备"
              }}</span>
              <span class="department">归属部门</span>
              <span class="placement">{{ kind === "area" ? "所在目录" : kind === "group" ? "所属分组" : "所在区划" }}</span>
            </div>
            <a-empty v-if="!candidates.length && !busy" description="暂无匹配资源" />
            <template v-for="{ row, relation, department, label, path } in candidates" :key="row.id">
              <component
                :is="fixed ? 'div' : Checkbox"
                class="candidate"
                :class="{ 'fixed-row': fixed }"
                v-bind="
                  fixed
                    ? {}
                    : {
                        modelValue: pageKeys.includes(row.id),
                        disabled: row.sharedOnly || busy || saving,
                        'aria-label': assetName(row),
                        onChange: (checked: unknown) => (checked ? selection.add(row) : selection.remove(row.id))
                      }
                "
              >
                <AssetName :row="row" />
                <AssetStatus :status="row.status" />
                <span class="relation" :class="{ numeric: type === 'device' }" :title="relation">{{ relation }}</span>
                <span class="department" :title="department">{{ department }}</span>
                <span class="placement" :title="path || label">{{ label }}</span>
              </component>
            </template>
          </div>
        </a-spin>
      </div>
      <a-pagination
        class="uvp-pagination-bar"
        v-if="!fixed && total > 10"
        size="small"
        :total="total"
        :current="page"
        :page-size="pageSize"
        :disabled="busy || saving"
        :simple="narrow"
        :show-page-size="!narrow"
        :show-jumper="!narrow && total > 5 * pageSize"
        :page-size-options="[10, 20, 50, 100]"
        @page-size-change="
          (s: number) => {
            page = 1;
            pageSize = s;
            load();
          }
        "
        show-total
        @change="
          (v: number) => {
            page = v;
            load();
          }
        "
      />
      <a-alert v-if="error || changes.length > 500" type="error">{{ error || "每次最多分配 500 项资源" }}</a-alert>
    </div>
    <template #footer>
      <div class="actions">
        <span v-if="destination && selected.length"
          >变更 {{ changes.length }} 项，跳过 {{ selected.length - changes.length }} 项</span
        >
        <a-button :disabled="saving" @click="emit('close')">取消</a-button>
        <a-button
          type="primary"
          :loading="saving"
          :disabled="busy || !destination || !changes.length || changes.length > 500"
          @click="save"
          >确认分配</a-button
        >
      </div>
    </template>
  </a-modal>
</template>
<style scoped lang="scss">
.assign-pane {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-height: calc(100dvh - 200px);
  overflow-y: auto;
  font-size: 13px;
  color: var(--uvp-text-primary);
  > * {
    flex-shrink: 0;
  }
}
.destination {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 4px 12px;
  align-items: center;
  font-size: 14px;
  small {
    grid-column: 2;
  }
}
.controls,
.selection-summary,
.actions {
  display: flex;
  gap: 10px;
  align-items: center;
}
.controls,
.actions {
  justify-content: space-between;
}
.actions {
  justify-content: flex-end;
  width: 100%;
  span {
    margin-right: auto;
    font-size: 12px;
    color: var(--uvp-text-secondary);
  }
}
.controls :deep(.assignment-filter) {
  flex: none;
  width: 140px;
  margin-left: auto;
}
.controls :deep(.arco-input-wrapper) {
  flex: 1 1 auto;
  min-width: 0;
  max-width: 300px;
}
.resource-choices {
  container-type: inline-size;
  overflow: hidden;
  border: 1px solid var(--uvp-panel-border);
  border-radius: 8px;
}
.candidates {
  display: block;
  width: 100%;
}
.candidate-list {
  --choice-columns: minmax(0, 1fr) 60px 98px 108px 114px;

  height: clamp(202px, calc(100dvh - 428px), 522px);
  overflow-y: auto;
  overscroll-behavior: contain;
  &.fixed {
    height: auto;
    max-height: calc(40vh + 42px);
  }
  :deep(.arco-empty) {
    padding-block: 40px;
  }
}
.selection-info,
.fixed-row,
.candidate :deep(.arco-checkbox-label) {
  display: grid;
  grid-template-columns: var(--choice-columns);
  gap: 10px;
  align-items: center;
  font-size: 13px;
  color: var(--uvp-text-secondary);
}
.selection-info {
  position: sticky;
  top: 0;
  z-index: 1;
  padding: 8px 12px;
  font-weight: 500;
  background: var(--uvp-list-toolbar-bg);
  border-bottom: 1px solid var(--uvp-panel-border);
}
.selection-summary {
  gap: 8px;
  font-size: 12px;
  font-weight: 400;
  white-space: nowrap;
  :deep(.arco-checkbox) {
    padding: 0;
    margin: 0;
  }
  :deep(.arco-link) {
    padding: 0;
    font-size: 12px;
  }
}
.candidate {
  box-sizing: border-box;
  width: 100%;
  min-height: 48px;
  padding: 5px 12px;
  margin: 0;
  & + & {
    border-top: 1px solid var(--uvp-panel-border);
  }
  :deep(.arco-checkbox-label) {
    flex: 1;
    min-width: 0;
    margin-left: 12px;
  }
  &:is(.arco-checkbox-checked, .arco-checkbox:not(.arco-checkbox-disabled):hover) {
    background: var(--uvp-brand-soft);
  }
}
.relation,
.department,
.placement {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.status-title,
.resource-status,
.numeric {
  justify-self: center;
  font-variant-numeric: tabular-nums;
}

@container (width < 670px) {
  .candidate-list {
    --choice-columns: minmax(0, 1fr) 56px 98px 114px;
  }
  .department {
    display: none;
  }
}

@container (width < 556px) {
  .candidate-list {
    --choice-columns: minmax(0, 1fr) 56px 104px;
  }
  .relation {
    display: none;
  }
}

@container (width < 458px) {
  .selection-info {
    display: block;
    .status-title,
    .placement {
      display: none;
    }
  }
  .selection-summary :deep(.arco-checkbox) {
    margin-right: auto;
  }
  .fixed-row,
  .candidate :deep(.arco-checkbox-label) {
    grid-template-columns: minmax(0, 1fr) minmax(0, 30%);
    gap: 2px 6px;
    font-size: 12px;
  }
  .asset {
    grid-row: span 2;
  }
  .resource-status,
  .placement {
    justify-self: end;
    max-width: 100%;
  }
}
small {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  color: var(--uvp-text-secondary);
  white-space: nowrap;
}
.uvp-pagination-bar {
  justify-content: flex-end;
}

@media (width <= 640px) {
  .assign-pane {
    gap: 10px;
  }
  .controls,
  .actions {
    flex-wrap: wrap;
  }
  .controls :deep(.assignment-filter) {
    width: 132px;
  }
  .controls :deep(.arco-input-wrapper) {
    flex-basis: 100%;
    max-width: none;
  }
  .candidate-list:not(.fixed) {
    height: clamp(196px, calc(100dvh - 478px), 522px);
  }
  .actions span {
    text-align: left;
  }
}
</style>
