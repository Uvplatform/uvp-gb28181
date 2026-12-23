<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { createDeviceSnapshotSession, getDeviceSnapshotSession } from "@/api/gb28181";
import { hasPermission } from "@/hooks/usePermission";
import { listChannels, type ChannelVO } from "../device-mgmt/api";

const props = defineProps<{ effectiveAddress?: string; disabled: boolean; unsaved: boolean }>();
const manual = defineModel<boolean>("manual", { required: true });
const address = defineModel<string>("address", { required: true });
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
  <a-card title="抓拍上传地址" :bordered="false" class="uvp-system-panel uvp-system-panel--dense mb-4">
    <a-form class="uvp-system-form" auto-label-width>
      <a-form-item label="地址模式">
        <a-radio-group v-model="manual" :disabled="disabled">
          <a-radio :value="false">自动</a-radio>
          <a-radio :value="true">手动</a-radio>
        </a-radio-group>
      </a-form-item>
      <a-form-item v-if="manual" label="上传地址" extra="填写设备可访问的协议、域名或 IP、端口。">
        <a-input v-model="address" :disabled="disabled" placeholder="http://capture.example.com:51065" />
      </a-form-item>
      <a-form-item label="当前生效地址">
        <div class="snapshot-upload-actions">
          <span>{{ effectiveAddress || "未配置" }}</span>
          <a-button size="small" :disabled="!canTest" @click="openTest">测试抓拍</a-button>
        </div>
      </a-form-item>
    </a-form>
    <a-modal v-model:visible="visible" title="测试抓拍" :footer="false" @close="cancelTest">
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
        <div class="snapshot-upload-actions">
          <a-button type="primary" :loading="testing" :disabled="!selected || !canTest" @click="testCapture">抓拍一张</a-button>
          <span v-if="status" aria-live="polite">{{ status }}</span>
        </div>
      </a-form>
    </a-modal>
  </a-card>
</template>

<style scoped>
.snapshot-upload-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem;
  align-items: center;
}
</style>
