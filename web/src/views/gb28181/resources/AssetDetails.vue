<script setup lang="ts">
import { onMounted, ref, shallowRef } from "vue";
import { Message } from "@arco-design/web-vue";
import { managedViews, viewLabels } from "../components/directoryViews";
import { channelDeviceName, isChannel, listAssets, queryFor, type Asset, type DirectoryIndex, type Folder } from "./directory";
import AssetName from "./AssetName.vue";
const props = defineProps<{ row: Asset; node?: Folder; index: DirectoryIndex; scoped: boolean; canShare: boolean }>();
const emit = defineEmits<{ close: []; share: [row: Asset]; locate: [node: Folder] }>();
const channels = shallowRef<Asset[]>([]);
const scoped = ref(props.scoped),
  page = ref(1),
  pageSize = ref(20),
  total = ref(0),
  loading = ref(false);
let version = 0;
async function load() {
  if (isChannel(props.row)) return;
  loading.value = true;
  const token = ++version;
  try {
    const data = await listAssets("channel", {
      ...queryFor(scoped.value ? props.node : undefined),
      deviceId: props.row.deviceId,
      page: page.value,
      pageSize: pageSize.value
    });
    if (token !== version) return;
    channels.value = data.list;
    total.value = data.total;
  } catch (e) {
    Message.error(e instanceof Error ? e.message : "通道列表加载失败");
  } finally {
    if (version === token) loading.value = false;
  }
}
onMounted(load);
</script>
<template>
  <a-drawer
    visible
    class="uvp-system-drawer"
    body-class="uvp-system-dialog__body"
    :width="'min(560px,100vw)'"
    :title="isChannel(row) ? '通道详情' : '设备详情'"
    :footer="false"
    @cancel="emit('close')"
  >
    <div class="asset-detail">
      <div class="line">
        <AssetName :row="row" /><a-badge
          :status="row.status === 1 ? 'success' : 'danger'"
          :text="row.status === 1 ? '在线' : '离线'"
        />
        <a-link v-if="canShare && !row.sharedOnly" @click="emit('share', row)">共享授权</a-link>
      </div>
      <a-alert v-if="row.sharedOnly">共享资源仅可在授权范围内使用。</a-alert>
      <div v-if="isChannel(row)" class="line"><small>所属设备</small>{{ channelDeviceName(row) }}</div>
      <div v-for="kind in managedViews" :key="kind" class="line">
        <small>{{ viewLabels[kind] }}</small>
        <div class="links">
          <span v-if="!index.placements(row, kind).length">{{
            kind === "department" && row.sharedOnly ? "共享来源" : "未分配"
          }}</span>
          <a-link v-for="n in index.placements(row, kind)" :key="n.id" @click="emit('locate', n)"
            >{{ index.path(n) }}{{ index.placementNote(row, n) }}</a-link
          >
        </div>
      </div>
      <template v-if="!isChannel(row)">
        <div class="line">
          <b>设备通道 · {{ total }}</b>
          <a-radio-group
            v-if="node"
            v-model="scoped"
            type="button"
            size="small"
            @change="
              () => {
                page = 1;
                load();
              }
            "
          >
            <a-radio :value="true">当前目录</a-radio><a-radio :value="false">全部可见</a-radio>
          </a-radio-group>
        </div>
        <a-spin :loading="loading">
          <a-empty v-if="!channels.length && !loading" description="暂无通道" />
          <div v-for="c in channels" :key="c.id" class="line child">
            <AssetName :row="c" />
            <small
              :title="
                index
                  .effective(c, node?.kind || 'area')
                  .map(index.path)
                  .join('、')
              "
              >{{
                index
                  .effective(c, node?.kind || "area")
                  .map(n => n.name)
                  .join("、") || "未分配"
              }}</small
            >
            <a-link v-if="canShare && !c.sharedOnly" @click="emit('share', c)">授权</a-link>
          </div>
        </a-spin>
        <a-pagination
          class="uvp-pagination-bar"
          show-total
          v-if="total > 10"
          :total="total"
          :current="page"
          :page-size="pageSize"
          show-page-size
          show-jumper
          :page-size-options="[10, 20, 50, 100]"
          @page-size-change="
            (s: number) => {
              page = 1;
              pageSize = s;
              load();
            }
          "
          size="small"
          @change="
            (p: number) => {
              page = p;
              load();
            }
          "
        />
      </template>
    </div>
  </a-drawer>
</template>
<style scoped lang="scss">
.asset-detail {
  display: flex;
  flex-direction: column;
  gap: 18px;
  font-size: 13px;
  color: var(--uvp-text-primary);
}
.line {
  display: flex;
  gap: 16px;
  align-items: center;
  min-width: 0;
  :first-child {
    margin-right: auto;
  }
  small {
    flex: none;
    font-size: 13px;
    color: var(--uvp-text-tertiary);
  }
}
.links {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
}
.child {
  padding: 10px 0;
  border-top: 1px solid var(--uvp-panel-border);
  small {
    max-width: 34%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}
</style>
