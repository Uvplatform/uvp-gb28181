<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from "vue";
import { createDeviceSnapshotSession, getDeviceSnapshotSession } from "@/api/gb28181";
import { hasPermission } from "@/hooks/usePermission";
import { listChannels, type ChannelVO } from "../device-mgmt/api";

const props = defineProps<{
  effectiveAddress?: string;
  automaticAddress?: string;
  automaticError?: string;
  savedManual: boolean;
  layout?: "horizontal" | "vertical";
  disabled: boolean;
  unsaved: boolean;
}>();
const manual = defineModel<boolean>("manual", { required: true });
const address = defineModel<string>("address", { required: true });
// 自动识别失败时直接把「高级」区展开，让管理员看到原因并切手动兜底；
// 正常情况（自动地址已识别或已手动配置）默认收起，页面上只留一行摘要。
const expanded = ref(!props.savedManual && !!props.automaticError);
watch(
  () => props.automaticError,
  error => {
    if (error && !props.savedManual) expanded.value = true;
  }
);
const editorId = useId();
const summaryAddress = computed(() => props.effectiveAddress || (!props.savedManual && props.automaticError) || "未配置");
const visible = ref(false);
const channels = ref<ChannelVO[]>([]);
const selected = ref<number>();
const loading = ref(false);
const testing = ref(false);
const status = ref("");
let searchVersion = 0;
let testVersion = 0;
let pollTimer: ReturnType<typeof setTimeout> | undefined;
const canTest = computed(
  () => !!props.effectiveAddress && !props.unsaved && !props.disabled && hasPermission("gb28181:device:snapshot")
);

async function searchChannels(keyword = "") {
  const version = ++searchVersion;
  loading.value = true;
  try {
    const response = await listChannels({ q: keyword.trim(), status: "online", page: 1, pageSize: 30 });
    if (version !== searchVersion) return;
    if (response.code !== 0) throw new Error(response.message);
    channels.value = response.data?.list ?? [];
  } catch {
    if (version === searchVersion) status.value = "读取在线通道失败，请重试。";
  } finally {
    if (version === searchVersion) loading.value = false;
  }
}

function openTest() {
  visible.value = true;
  selected.value = undefined;
  status.value = "";
  void searchChannels();
}

function cancelTest() {
  searchVersion += 1;
  testVersion += 1;
  clearTimeout(pollTimer);
  testing.value = false;
}

async function testCapture() {
  const channel = selected.value;
  if (!canTest.value || !channel || testing.value) return;
  const version = ++testVersion;
  testing.value = true;
  status.value = "等待设备回传图片…";
  const deadline = Date.now() + 45_000;
  try {
    const response = await createDeviceSnapshotSession(channel, { snapNum: 1, interval: 1 });
    if (version !== testVersion) return;
    if (response.code !== 0 || !response.data) throw new Error(response.message);
    const { sessionId } = response.data;
    const poll = async () => {
      try {
        const result = await getDeviceSnapshotSession(channel, sessionId);
        if (version !== testVersion) return;
        if (result.code !== 0 || !result.data) throw new Error(result.message);
        if (result.data.files.length > 0) {
          status.value = "测试成功，已收到并入库 1 张图片。";
        } else if (["creating", "waiting", "receiving"].includes(result.data.state) && Date.now() < deadline) {
          pollTimer = setTimeout(() => void poll(), 1000);
          return;
        } else {
          status.value = result.data.error || "未收到图片，请检查设备到上传地址的网络连通性和证书信任。";
        }
      } catch {
        if (version !== testVersion) return;
        status.value = "读取测试结果失败，请查看抓拍任务。";
      }
      if (version === testVersion) testing.value = false;
    };
    void poll();
  } catch (error) {
    if (version !== testVersion) return;
    const failure = error as { response?: { data?: { message?: string } }; message?: string };
    status.value = failure.response?.data?.message || failure.message || "发起测试抓拍失败。";
    testing.value = false;
  }
}

onBeforeUnmount(cancelTest);
</script>

<template>
  <a-card :bordered="false" class="uvp-system-panel uvp-system-panel--dense mb-4">
    <div class="snapshot-upload-summary">
      <h3 class="snapshot-upload-title">抓拍上传地址</h3>
      <div class="snapshot-upload-value" role="group" aria-label="当前生效配置">
        <span>{{ savedManual ? "手动" : "自动" }} · {{ summaryAddress }}</span>
        <span v-if="unsaved" class="snapshot-upload-unsaved">未保存</span>
      </div>
      <div class="snapshot-upload-actions">
        <a-button
          size="small"
          :disabled="disabled"
          :aria-expanded="expanded"
          :aria-controls="editorId"
          @click="expanded = !expanded"
        >
          {{ expanded ? "收起" : "高级" }}
        </a-button>
        <a-button size="small" :disabled="!canTest" @click="openTest">测试抓拍</a-button>
      </div>
    </div>
    <div v-show="expanded" :id="editorId" class="snapshot-upload-editor">
      <a-form class="uvp-system-form" :layout="layout" auto-label-width>
        <a-form-item label="地址模式">
          <a-radio-group v-model="manual" :disabled="disabled">
            <a-radio :value="false">自动</a-radio>
            <a-radio :value="true">手动</a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item v-if="manual" label="上传地址" extra="填写设备可访问的协议、域名或 IP、端口。">
          <a-input allow-clear v-model="address" :disabled="disabled" placeholder="http://capture.example.com:51065" />
        </a-form-item>
        <a-form-item v-else label="自动识别结果">
          <span>{{ automaticAddress || automaticError || "未配置" }}</span>
        </a-form-item>
      </a-form>
    </div>
    <a-modal v-model:visible="visible" title="测试抓拍" modal-class="uvp-system-dialog" @close="cancelTest">
      <a-form layout="vertical">
        <a-form-item label="在线国标视频通道">
          <a-select
            v-model="selected"
            :loading="loading"
            :disabled="testing"
            :filter-option="false"
            allow-search
            placeholder="搜索通道名称或编码"
            @search="searchChannels"
          >
            <a-option v-for="channel in channels" :key="channel.id" :value="channel.id">
              {{ channel.alias || channel.name || channel.channelId }}（{{ channel.channelId }}）
            </a-option>
          </a-select>
        </a-form-item>
        <span v-if="status" role="status">{{ status }}</span>
      </a-form>
      <template #footer>
        <a-button class="uvp-btn-neutral" @click="visible = false">关闭</a-button>
        <a-button type="primary" :loading="testing" :disabled="!selected || !canTest" @click="testCapture">抓拍一张</a-button>
      </template>
    </a-modal>
  </a-card>
</template>

<style scoped>
.snapshot-upload-summary,
.snapshot-upload-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem;
  align-items: center;
}

.snapshot-upload-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--color-text-1);
}

.snapshot-upload-value {
  flex: 1 1 auto;
  min-width: 0;
  color: var(--color-text-2);
  overflow-wrap: anywhere;
}

.snapshot-upload-unsaved {
  margin-inline-start: 0.75rem;
  color: rgb(var(--warning-6));
}

.snapshot-upload-editor {
  padding-block-start: 0.75rem;
  margin-block-start: 0.75rem;
  border-block-start: 1px solid var(--color-border-2);
}

.snapshot-upload-editor :deep(.arco-input-wrapper) {
  max-width: 36rem;
}

.snapshot-upload-editor :deep(.arco-form-item:last-child) {
  margin-bottom: 0;
}
</style>
