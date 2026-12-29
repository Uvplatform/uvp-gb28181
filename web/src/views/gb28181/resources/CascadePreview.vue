<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from "vue";
import { isAxiosError } from "axios";
import { streetModes } from "../cascade/publication";
const streetLabels = Object.fromEntries(streetModes.map(v => [v.key, v.label]));

import { previewPlatforms, type PreviewPlatform, previewCascade, type PreviewRow, type Folder } from "./directory";
const props = defineProps<{ node?: Folder }>();
defineEmits<{ close: [] }>();
const platforms = shallowRef<PreviewPlatform[]>([]);
const active = ref<number>();
const civil = ref(false),
  group = ref(false),
  busy = ref(false),
  error = ref("");
const rows = shallowRef<PreviewRow[]>([]);
const skipped = ref(0);
const page = ref(1),
  size = ref(10);
const visible = computed(() => rows.value.slice((page.value - 1) * size.value, page.value * size.value));
let seq = 0;
function select(id: number) {
  const platform = platforms.value.find(v => v.id === id);
  if (!platform) return;
  active.value = platform.id;
  civil.value = platform.publishCivil;
  group.value = platform.publishGroup;
  void refresh();
}
async function refresh() {
  if (!active.value) return;
  const current = ++seq;
  error.value = "";
  busy.value = true;
  page.value = 1;
  rows.value = [];
  skipped.value = 0;
  try {
    const data = await previewCascade(active.value, civil.value, group.value, props.node);
    if (seq !== current) return;
    rows.value = data.list || [];
    skipped.value = data.skipped || 0;
  } catch (e) {
    if (seq !== current) return;
    const message = isAxiosError(e) ? e.response?.data?.message : e instanceof Error ? e.message : "";
    error.value = message || "级联目录预览失败，请检查平台共享配置后重试";
  } finally {
    if (seq === current) busy.value = false;
  }
}
async function load() {
  busy.value = true;
  error.value = "";
  try {
    platforms.value = (await previewPlatforms()).list || [];
    if (platforms.value.length) {
      select(platforms.value[0].id);
      return;
    }
  } catch {
    error.value = "上级平台加载失败，请稍后重试";
  }
  busy.value = false;
}
onMounted(load);
</script>
<template>
  <a-modal
    :visible="true"
    title="级联目录预览"
    modal-class="uvp-system-dialog"
    width="min(820px, 94vw)"
    :mask-closable="false"
    @cancel="$emit('close')"
  >
    <div class="preview-body">
      <div v-if="platforms.length" class="bar">
        <a-select aria-label="上级平台" class="platform" :model-value="active" @change="select(Number($event))">
          <a-option v-for="item in platforms" :key="item.id" :value="item.id">{{ item.name }}</a-option>
        </a-select>
        <a-checkbox v-model="civil" @change="refresh">发布区划</a-checkbox>
        <a-checkbox v-model="group" @change="refresh">发布分组</a-checkbox>
      </div>
      <a-alert v-if="error" type="error"
        >{{ error }}<template #action><a-link @click="active ? refresh() : load()">重试</a-link></template></a-alert
      >
      <a-empty v-else-if="!busy && !platforms.length" description="暂无上级平台，请先在国标级联中添加平台并授权通道" />
      <template v-else>
        <a-alert>
          {{ node?.name || "全部资源" }}中可预览 {{ rows.length }} 路通道。开关只影响本次预览，不会修改平台配置或发送目录。
        </a-alert>
        <a-alert v-if="skipped" type="warning"> 已跳过 {{ skipped }} 路缺少设备映射的通道，请在国标级联中检查共享配置。 </a-alert>
        <a-table
          class="uvp-data-table"
          row-key="channelId"
          :loading="busy"
          :bordered="false"
          :data="visible"
          :pagination="false"
          :scroll="{ x: 640, y: 380 }"
        >
          <template #columns>
            <a-table-column title="通道名称 / 发布编码" :width="225"
              ><template #cell="{ record }"
                >{{ record.name }}<small>{{ record.publishedId }}</small></template
              ></a-table-column
            >
            <a-table-column title="发布区划" data-index="civil"
              ><template #cell="{ record }"
                >{{ record.civil || "—" }}
                <small v-if="record.street && record.street.mode !== 'business'">
                  {{
                    record.street.mode === "standard"
                      ? record.street.name + " · 按上级区划发布"
                      : streetLabels[record.street.mode] + " · " + record.street.target
                  }}
                </small></template
              ></a-table-column
            >
            <a-table-column title="发布父节点" data-index="group"
              ><template #cell="{ record }"
                >{{ record.group || "—" }}
                <small v-if="record.street?.mode === 'business'">{{ record.street.target }}</small></template
              ></a-table-column
            >
          </template>
          <template #empty><a-empty description="当前目录中没有可预览的通道" /></template>
        </a-table>
        <a-pagination
          class="uvp-pagination-bar"
          v-if="rows.length > 10"
          v-model:current="page"
          :total="rows.length"
          v-model:page-size="size"
          :page-size-options="[10, 20, 50, 100]"
          show-total
          show-page-size
          show-jumper
          @page-size-change="page = 1"
          size="small"
        />
      </template>
    </div>
    <template #footer><a-button type="primary" @click="$emit('close')">关闭</a-button></template>
  </a-modal>
</template>
<style scoped>
.preview-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-height: 165px;
  max-height: 68vh;
  overflow: auto;
}
.bar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
}
.platform {
  width: min(300px, 100%);
}
small {
  display: block;
  margin-top: 4px;
  font-variant-numeric: tabular-nums;
  color: var(--color-text-3);
}
</style>
