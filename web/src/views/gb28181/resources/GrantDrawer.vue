<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from "vue";
import { Message, Modal } from "@arco-design/web-vue";
import { useDebounceFn } from "@vueuse/core";
import { Building2, FolderTree, Search, UserRound } from "@lucide/vue";
import { searchPermissionWorkbenchGrantTargets, type GrantTargetOption, type GrantTargetType } from "../device-assignment/api";
import {
  applyGrants,
  assetName,
  folderOptions,
  isChannel,
  readGrants,
  type Asset,
  type Directory,
  type DirectoryIndex,
  type Folder,
  type GrantItem,
  type Rights,
  type SourceKind
} from "./directory";

const props = defineProps<{
  all?: boolean;
  items: Asset[];
  node?: Folder;
  nodes: Folder[];
  index: DirectoryIndex;
  data: Directory;
}>();
const emit = defineEmits<{ close: []; legacy: [] }>();
const tab = ref(props.all ? "list" : "add");
const grants = shallowRef<GrantItem[]>([]),
  revoke = ref<number[]>([]),
  grantsQuery = ref(""),
  loading = ref(false),
  saving = ref(false);
const kind = ref<GrantTargetType>("user"),
  q = ref(""),
  page = ref(1),
  pageSize = ref(10),
  total = ref(0),
  options = ref<GrantTargetOption[]>([]),
  searching = ref(false);
const targetMap = ref(new Map<string, GrantTargetOption>());
const key = (t: GrantTargetOption) => t.type + ":" + t.id;
const rights = ref<Rights>({ live: true, record: false, ptz: false });
const targetNode = ref(props.node?.id);
const folders = computed(() => folderOptions(props.nodes));
const node = computed(() => props.nodes.find(n => n.id === targetNode.value));
const sourceKind = computed<SourceKind>(() =>
  props.items.length
    ? isChannel(props.items[0])
      ? "channel"
      : "device"
    : node.value?.kind === "department"
      ? "department"
      : "node"
);
const sources = computed(() => (props.items.length ? props.items.map(r => r.id) : node.value ? [node.value.id] : []));
const legacy = computed(() => props.items.length > 0 && sourceKind.value === "device");
const labels = { live: "实时预览", record: "录像回放", ptz: "云台控制" } as const;
const keys = Object.keys(labels) as Array<keyof Rights>;
const subjectLabels = { node: "目录", department: "部门目录", device: "设备", channel: "通道" };
function direct(g: GrantItem) {
  return props.all || (g.sourceKind === sourceKind.value && sources.value.includes(g.sourceId));
}
function sourceFolder(g: GrantItem) {
  if (g.sourceKind === "node") return props.index.index.get(g.sourceId);
  if (g.sourceKind === "department") return props.index.depts.get(g.sourceId);
}
function sourceName(g: GrantItem) {
  const folder = sourceFolder(g);
  return folder ? props.index.path(folder) : g.sourceName || g.sourceCode || "资源已失效";
}
function related(g: GrantItem) {
  if (direct(g)) return true;
  const folder = sourceFolder(g);
  if (folder) {
    if (!props.items.length && node.value)
      return folder.kind === node.value.kind && props.index.chain(node.value).some(n => n.id === folder.id);
    return props.items.some(row => props.index.contains(folder, row));
  }
  return (
    g.sourceKind === "device" && props.items.some(row => isChannel(row) && props.data.deviceKeys?.[row.deviceId] === g.sourceId)
  );
}
const matches = computed(() => grants.value.filter(related));
const filtered = computed(() =>
  matches.value.filter(g =>
    (g.targetName + sourceName(g) + g.sourceCode).toLowerCase().includes(grantsQuery.value.trim().toLowerCase())
  )
);
const canSave = computed(() =>
  tab.value === "list"
    ? revoke.value.length > 0
    : !!sources.value.length && !!targetMap.value.size && keys.some(k => rights.value[k])
);
const error = ref("");
let request = 0;
async function search() {
  const seq = ++request;
  searching.value = true;
  try {
    const res = await searchPermissionWorkbenchGrantTargets({
      type: kind.value,
      q: q.value.trim() || undefined,
      page: page.value,
      pageSize: pageSize.value
    });
    if (seq !== request) return;
    if (res.code !== 0) throw Error(res.message);
    options.value = res.data.list || [];
    total.value = res.data.total;
  } catch (e) {
    if (seq === request) {
      options.value = [];
      Message.error(e instanceof Error ? e.message : "读取授权对象失败");
    }
  } finally {
    if (seq === request) searching.value = false;
  }
}
async function load() {
  loading.value = true;
  try {
    grants.value = (await readGrants()).list || [];
  } catch (e) {
    error.value = e instanceof Error ? e.message : "读取授权失败";
  } finally {
    loading.value = false;
  }
}
function confirm() {
  if (!canSave.value || saving.value) return;
  if (tab.value === "list") {
    Modal.warning({
      title: "收回所选授权",
      content: "将收回 " + revoke.value.length + " 条直接授权。通过其他目录或设备获得的权限仍然有效。",
      okText: "确认收回",
      hideCancel: false,
      onOk: () => void save()
    });
  } else void save();
}
async function save() {
  saving.value = true;
  error.value = "";
  const removing = tab.value === "list";
  try {
    const result = await applyGrants(
      removing
        ? { revoke: revoke.value }
        : {
            sourceKind: sourceKind.value,
            sources: sources.value,
            targets: [...targetMap.value.values()].map(({ type, id }) => ({ type, id })),
            ...rights.value
          }
    );
    Message.success(
      result.changed ? "已" + (removing ? "收回" : "更新") + " " + result.changed + " 条授权" : "所选权限已生效，无需重复授权"
    );
    targetMap.value.clear();
    revoke.value = [];
    grantsQuery.value = "";
    tab.value = "list";
    await load();
  } catch (e) {
    error.value = e instanceof Error ? e.message : "授权失败";
  } finally {
    saving.value = false;
  }
}
watch(kind, () => {
  q.value = "";
  page.value = 1;
  options.value = [];
  void search();
});
watch(
  q,
  useDebounceFn(() => {
    page.value = 1;
    void search();
  }, 240)
);
watch([targetNode, tab], () => {
  revoke.value = [];
  grantsQuery.value = "";
});
onMounted(() => {
  void load();
  if (!props.all) void search();
});
</script>
<template>
  <a-drawer
    visible
    class="uvp-system-drawer"
    body-class="uvp-system-dialog__body"
    :width="'min(570px, 100vw)'"
    :title="all ? '已有授权' : '共享授权'"
    :mask-closable="false"
    :closable="!saving"
    :esc-to-close="!saving"
    @cancel="emit('close')"
  >
    <div class="grant">
      <a-radio-group v-if="!all" v-model="tab" type="button"
        ><a-radio value="add">新增授权</a-radio><a-radio value="list">已有授权 {{ matches.length }}</a-radio></a-radio-group
      >
      <template v-if="!all && !items.length">
        <b>授权目录</b>
        <a-tree-select
          v-model="targetNode"
          :data="folders"
          allow-search
          placeholder="选择授权目录"
          :virtual-list-props="{ height: 240 }"
        />
        <a-alert
          ><template #icon><FolderTree :size="15" /></template>含下级目录{{
            node ? "，当前覆盖 " + node.devices + " 台设备" : ""
          }}。新加入的通道自动共享，移出后不再继承本目录的权限。</a-alert
        >
      </template>
      <template v-else-if="!all">
        <b>已选 {{ items.length }} {{ legacy ? "台设备" : "路通道" }}</b>
        <div class="items">{{ items.map(assetName).join("、") }}</div>
        <a-alert>{{
          legacy ? "整台设备下的通道均获得所选权限，包括后续新增的通道。" : "仅授权所选通道，同设备的其他通道不受影响。"
        }}</a-alert>
      </template>
      <template v-if="tab === 'add'">
        <b>操作权限</b>
        <div class="rights">
          <a-checkbox v-for="k in keys" :key="k" v-model="rights[k]">{{ labels[k] }}</a-checkbox>
        </div>
        <small>重复授权只增加勾选的权限。接收人仍需具备相应功能的菜单权限。</small>
        <div class="row">
          <b>接收对象</b><small>已选 {{ targetMap.size }} 个</small>
        </div>
        <div class="row">
          <a-radio-group v-model="kind" type="button" class="recipient-type"
            ><a-radio value="user">用户</a-radio><a-radio value="dept">部门</a-radio></a-radio-group
          >
          <a-input v-model="q" allow-clear :placeholder="kind === 'user' ? '搜索用户名或昵称' : '搜索部门名称'"
            ><template #prefix><Search :size="14" /></template
          ></a-input>
        </div>
        <div v-if="targetMap.size" class="chips">
          <a-tag v-for="[id, t] in targetMap" :key="id" closable @close="targetMap.delete(id)">{{ t.name }}</a-tag>
        </div>
        <a-spin :loading="searching">
          <a-empty v-if="!options.length && !searching" description="暂无可授权对象" />
          <label v-for="t in options" :key="key(t)" class="person">
            <a-checkbox
              :model-value="targetMap.has(key(t))"
              @change="(v: unknown) => (v ? targetMap.set(key(t), t) : targetMap.delete(key(t)))"
            />
            <component :is="t.type === 'user' ? UserRound : Building2" :size="15" />
            <span>{{ t.name }}</span
            ><small>{{ t.deptName }}</small>
          </label>
        </a-spin>
        <a-pagination
          class="uvp-pagination-bar"
          v-if="total > 10"
          :page-size="pageSize"
          show-page-size
          show-jumper
          :page-size-options="[10, 20, 50, 100]"
          @page-size-change="
            (s: number) => {
              page = 1;
              pageSize = s;
              search();
            }
          "
          :current="page"
          :total="total"
          size="small"
          show-total
          @change="
            (p: number) => {
              page = p;
              search();
            }
          "
        />
      </template>
      <template v-else>
        <a-input v-model="grantsQuery" allow-clear placeholder="搜索授权对象或资源"
          ><template #prefix><Search :size="14" /></template
        ></a-input>
        <a-spin :loading="loading">
          <a-empty v-if="!filtered.length && !loading" description="没有匹配的授权" />
          <div v-for="g in filtered" :key="g.id" class="person">
            <a-checkbox
              :aria-label="'选择授权 ' + g.targetName"
              :disabled="!direct(g)"
              :model-value="revoke.includes(g.id)"
              @change="(v: unknown) => (revoke = v ? [...revoke, g.id] : revoke.filter(id => id !== g.id))"
            />
            <div>
              <strong>{{ g.targetName || "已失效" }}{{ g.invalid && g.targetName ? "（已失效）" : "" }}</strong> ·
              {{
                keys
                  .filter(k => g[k])
                  .map(k => labels[k])
                  .join("、")
              }}
              <small
                >{{ subjectLabels[g.sourceKind] }} · {{ sourceName(g)
                }}{{ direct(g) ? "" : " · 继承授权，请在来源处收回" }}</small
              >
            </div>
          </div>
        </a-spin>
      </template>
      <a-alert v-if="error" type="error">{{ error }}</a-alert>
    </div>
    <template #footer>
      <div class="actions">
        <a-link v-if="legacy" :disabled="saving" @click="emit('legacy')">管理原整机共享</a-link>
        <a-button :disabled="saving" @click="emit('close')">关闭</a-button>
        <a-button
          type="primary"
          :status="tab === 'list' ? 'danger' : 'normal'"
          :disabled="!canSave"
          :loading="saving"
          @click="confirm"
          >{{ tab === "list" ? "收回所选 " + (revoke.length || "") : "确认授权" }}</a-button
        >
      </div>
    </template>
  </a-drawer>
</template>
<style scoped lang="scss">
.grant {
  display: flex;
  flex-direction: column;
  gap: 12px;
  font-size: 13px;
  color: var(--uvp-text-primary);
}
.row,
.person,
.actions,
.rights,
.chips {
  display: flex;
  gap: 10px;
  align-items: center;
}
.rights,
.chips {
  flex-wrap: wrap;
}
.recipient-type {
  flex: none;
  white-space: nowrap;
}
.row :deep(.arco-input-wrapper) {
  flex: 1;
  min-width: 0;
}
.person {
  min-height: 38px;
  padding: 7px 2px;
  border-bottom: 1px solid var(--uvp-panel-border);
}
.person small,
.row small {
  margin-left: auto;
}
.person div small {
  display: block;
  margin-top: 6px;
}
small,
.items {
  font-size: 12px;
  color: var(--uvp-text-secondary);
}
.items,
.chips {
  max-height: 96px;
  overflow: auto;
}
.actions {
  justify-content: flex-end;
  .arco-link {
    margin-right: auto;
  }
}
</style>
