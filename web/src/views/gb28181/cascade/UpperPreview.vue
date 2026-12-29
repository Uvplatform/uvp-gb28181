<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from "vue";
import { MapPin, Network, Search } from "@lucide/vue";
import { previewCascadeDraft, type BusinessNode, type BusinessBinding, type CascadePreviewRow } from "@/api/gb28181";
import { streetModes, structureLabel, type Publication } from "./publication";

const props = defineProps<{
  platformId: number;
  platformName: string;
  publication: Publication;
  revision: number;
  configRevision: number;
  nodes: BusinessNode[];
  bindings: BusinessBinding[];
  changes: {
    shareChannelIds: number[];
    unshareChannelIds: number[];
    channelPermissions: { sourceChannelId: number; ptzAllowed: boolean }[];
  };
  dirty: boolean;
}>();
defineEmits<{ close: [] }>();
const busy = ref(false);
const error = ref("");
const rows = shallowRef<CascadePreviewRow[]>([]);
const skipped = ref(0);
const view = ref<"civilPath" | "groupPath">(props.publication.publishCivil ? "civilPath" : "groupPath");
const selected = ref("");
const query = ref("");
const page = ref(1);
const size = ref(10);
const grouped = props.publication.publishCivil || props.publication.publishGroup;
const labels = Object.fromEntries(streetModes.map(m => [m.key, m.label]));
type Branch = { key: string; title: string; name: string; count: number; children: Branch[] };
const tree = computed(() => {
  const nodes = new Map<string, Branch>();
  const roots: Branch[] = [];
  for (const row of rows.value) {
    let level = roots;
    for (const n of row[view.value] || []) {
      let node = nodes.get(n.code);
      if (!node) {
        node = { key: n.code, name: n.name, title: n.name, count: 0, children: [] };
        nodes.set(n.code, node);
        level.push(node);
      }
      node.title = node.name + "  " + ++node.count;
      level = node.children;
    }
  }
  return roots;
});
const filtered = computed(() => {
  const q = query.value.trim().toLowerCase();
  return rows.value.filter(
    row =>
      (!selected.value || row[view.value]?.some(n => n.code === selected.value)) &&
      (!q ||
        [row.name, row.publishedId, row.civil, row.group, row.street?.code, row.street?.name].some(text =>
          text?.toLowerCase().includes(q)
        ))
  );
});
const pageRows = computed(() => filtered.value.slice((page.value - 1) * size.value, page.value * size.value));
const fallback = computed(
  () =>
    rows.value.filter(r => r.street?.mode === "standard" && props.publication.directoryOptions.streetMode === "mapping").length
);
watch(view, () => (selected.value = ""));
watch([selected, view, query, size], () => (page.value = 1));
async function load() {
  busy.value = true;
  error.value = "";
  try {
    const result = await previewCascadeDraft(props.platformId, {
      ...props.publication,
      nodes: props.nodes,
      bindings: props.bindings,
      resourceChanges: props.changes,
      expectedProjectionRevision: props.revision,
      expectedConfigRevision: props.configRevision
    });
    const data = (result as { data?: typeof result }).data ?? result;
    if (!data || !Array.isArray(data.list)) throw Error("预览数据无效，请重新加载。");
    rows.value = data.list;
    skipped.value = data.skipped || 0;
  } catch (e: any) {
    error.value =
      e?.response?.status === 409
        ? "平台配置已经更新，请返回并重新读取最新目录。"
        : e?.response?.data?.message || e?.response?.data?.msg || e?.message || "无法预览上级目录";
  } finally {
    busy.value = false;
  }
}
onMounted(load);
</script>
<template>
  <a-modal
    visible
    title="上级预览"
    modal-class="uvp-system-dialog"
    width="min(1060px, 95vw)"
    :mask-closable="false"
    @cancel="$emit('close')"
  >
    <div class="upper-preview">
      <div class="overview">
        <strong>{{ platformName }}</strong>
        <a-tag color="arcoblue">{{ structureLabel(publication) }}</a-tag>
        <a-tag v-if="dirty" color="orange">当前草稿</a-tag>
        <span v-if="!error && !busy">共 {{ rows.length }} 路</span>
        <a-input v-model="query" allow-clear placeholder="搜索名称、编号或路径" aria-label="搜索预览">
          <template #prefix><Search :size="15" /></template>
        </a-input>
      </div>
      <a-alert v-if="error" type="error"
        >{{ error }}<template #action><a-link @click="load">重试</a-link></template></a-alert
      >
      <a-spin v-else-if="busy" tip="正在生成发布目录…" />
      <template v-else>
        <a-alert v-if="skipped || fallback" type="warning">
          <span v-if="fallback">{{ fallback }} 路通道所在街道未配置映射，将按上级行政区划发布。</span>
          <span v-if="skipped">{{ skipped }} 路通道缺少设备映射，已跳过。</span>
        </a-alert>
        <div class="preview-grid">
          <aside v-if="grouped">
            <div class="view-tabs">
              <button
                v-if="publication.publishCivil"
                type="button"
                :aria-pressed="view === 'civilPath'"
                @click="view = 'civilPath'"
              >
                <MapPin :size="14" />行政区划
              </button>
              <button
                v-if="publication.publishGroup"
                type="button"
                :aria-pressed="view === 'groupPath'"
                @click="view = 'groupPath'"
              >
                <Network :size="14" />业务分组
              </button>
            </div>
            <a-link v-if="selected" @click="selected = ''">清除筛选</a-link>
            <a-tree
              v-if="tree.length"
              :key="view"
              :data="tree"
              default-expand-all
              :selected-keys="selected ? [selected] : []"
              @select="(keys: (string | number)[]) => (selected = String(keys[0] || ''))"
            >
              <template #title="node"
                ><span :title="node.key">{{ node.title }}</span></template
              >
            </a-tree>
            <a-empty v-else description="没有发布目录节点" />
          </aside>
          <main>
            <a-table
              class="uvp-data-table"
              row-key="channelId"
              :bordered="false"
              :data="pageRows"
              :pagination="false"
              :scroll="{ x: grouped ? 560 : 380, y: 360 }"
            >
              <template #columns>
                <a-table-column title="通道名称 / 发布编码" :width="205">
                  <template #cell="{ record }"
                    >{{ record.name }}<small>{{ record.publishedId }}</small></template
                  >
                </a-table-column>
                <a-table-column v-if="publication.publishCivil" title="行政区划">
                  <template #cell="{ record }"
                    >{{ record.civil || "—" }}
                    <small v-if="record.street && record.street.mode !== 'business'">
                      {{
                        record.street.mode === "standard"
                          ? record.street.name + " · 按上级区划发布"
                          : labels[record.street.mode] + " · " + record.street.target
                      }}
                    </small>
                  </template>
                </a-table-column>
                <a-table-column title="发布父节点" :min-width="184">
                  <template #cell="{ record }"
                    >{{ record.group || "直属平台" }}
                    <small v-if="record.street?.mode === 'business'" class="org-code">{{ record.street.target }}</small>
                  </template>
                </a-table-column>
              </template>
              <template #empty><a-empty :description="rows.length ? '没有符合条件的通道' : '暂无可发布的通道'" /></template>
            </a-table>
            <a-pagination
              v-if="filtered.length > 10"
              class="uvp-pagination-bar"
              v-model:current="page"
              v-model:page-size="size"
              :total="filtered.length"
              size="small"
              show-total
              show-page-size
              :page-size-options="[10, 20, 50, 100]"
            />
          </main>
        </div>
      </template>
    </div>
    <template #footer>
      <span class="preview-note">预览不会保存或推送。上级实际展示以对方解析结果为准。</span>
      <a-button type="primary" @click="$emit('close')">关闭</a-button>
    </template>
  </a-modal>
</template>
<style scoped>
.upper-preview {
  display: grid;
  gap: 14px;
  max-height: 68vh;
  overflow: auto;
  color: var(--uvp-text-primary);
}
.overview,
.view-tabs,
.view-tabs button {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.overview :deep(.arco-input-wrapper) {
  width: 240px;
  margin-left: auto;
}
.preview-grid {
  display: flex;
  min-height: 230px;
  overflow: hidden;
  border: 1px solid var(--uvp-panel-border);
  border-radius: 9px;
}
aside {
  flex: none;
  width: 220px;
  max-height: 435px;
  padding: 12px;
  overflow: auto;
  border-right: 1px solid var(--uvp-panel-border);
}
.view-tabs {
  gap: 3px;
  margin-bottom: 12px;
}
.view-tabs button {
  flex: 1;
  gap: 3px;
  justify-content: center;
  padding: 7px 3px;
  font-size: 13px;
  color: var(--uvp-text-secondary);
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 6px;
}
.view-tabs button[aria-pressed="true"] {
  font-weight: 600;
  color: var(--uvp-brand-strong);
  background: var(--uvp-brand-soft);
}
main {
  flex: 1;
  min-width: 0;
}
small,
.preview-note {
  font-size: 12px;
  color: var(--uvp-text-tertiary);
}
.org-code {
  font-family: ui-monospace, monospace;
  white-space: nowrap;
}
small {
  display: block;
  margin-top: 3px;
  overflow-wrap: anywhere;
}
.preview-note {
  margin-right: auto;
}

@media (width <= 750px) {
  .preview-grid {
    flex-direction: column;
    overflow: auto;
  }
  aside {
    width: 100%;
    max-height: 180px;
    border: 0;
    border-bottom: 1px solid var(--uvp-panel-border);
  }
  main {
    flex: none;
  }
}
</style>
