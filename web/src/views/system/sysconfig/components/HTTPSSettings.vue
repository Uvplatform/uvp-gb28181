<template>
  <a-card :bordered="false" class="uvp-system-panel uvp-system-panel--dense mb-4 https-settings">
    <Teleport :to="actionsTarget || 'body'" :disabled="!actionsTarget">
      <a-button class="uvp-refresh-btn" data-testid="refresh" :loading="loading" @click="refresh">
        <template #icon><IconRefresh /></template>
        刷新状态
      </a-button>
      <a-button
        data-testid="apply"
        type="primary"
        :loading="busy"
        :disabled="disabled || validating || !!((certificate || privateKey) && !uploaded)"
        @click="confirmApply"
      >
        <template #icon><IconSave /></template>
        {{ canToggle ? "应用 HTTPS 配置" : "更换证书并生效" }}
      </a-button>
    </Teleport>
    <a-alert v-if="status && !status.supported" type="info" class="mb-4">{{ status.reason }}</a-alert>
    <a-alert v-if="status?.supported && status.restriction" type="info" class="mb-4">{{ status.restriction }}</a-alert>
    <a-alert v-if="error" type="error" class="mb-4">{{ error }}</a-alert>
    <a-alert v-if="notice || targetAddress" type="info" class="mb-4" data-testid="https-notice">
      <div v-if="notice">{{ notice }}</div>
      <a v-if="targetAddress" :href="targetAddress" target="_blank" rel="noopener noreferrer">打开新入口：{{ targetAddress }}</a>
    </a-alert>
    <a-alert v-if="status?.operation?.error" type="warning" class="mb-4">{{ status.operation.error }}</a-alert>
    <a-form class="uvp-system-form" :layout="layout" :model="draft" auto-label-width>
      <a-row v-if="canToggle" :gutter="24">
        <a-col :span="columnSpan">
          <a-form-item field="enabled" label="启用 HTTPS">
            <a-switch type="circle" v-model="draft.enabled" :disabled="disabled">
              <template #checked>开启</template>
              <template #unchecked>关闭</template>
            </a-switch>
            <template #extra>仅影响管理页面，ZLMediaKit 的 HTTPS/WSS 保持开启。</template>
          </a-form-item>
        </a-col>
        <a-col :span="columnSpan">
          <a-form-item field="port" :label="draft.enabled ? 'HTTPS 端口' : 'HTTP 端口'">
            <div class="https-settings__port">
              <s-number-field
                :key="draft.enabled ? `https-${portVersion}` : 'http'"
                ref="portField"
                v-model="displayPort"
                :min="1"
                :max="65535"
                required
                placeholder="请输入 1–65535 之间的端口"
                :disabled="disabled || !draft.enabled"
              />
              <a-button v-if="draft.enabled" data-testid="check-port" :loading="checking" :disabled="disabled" @click="checkPort"
                >检测端口</a-button
              >
            </div>
            <template #extra>
              <span v-if="draft.enabled">关闭 HTTPS 后使用 HTTP 端口 {{ status?.httpPort || "—" }}。</span>
              <span v-else>HTTP 端口由安装配置指定。再次开启将恢复 HTTPS 端口 {{ draft.port }}。</span>
            </template>
          </a-form-item>
        </a-col>
      </a-row>
      <a-row v-if="status?.supported" :gutter="24">
        <a-col v-if="canToggle" :span="columnSpan">
          <a-form-item label="应用后地址">
            <span data-testid="access-preview">{{ portError ? "—" : previewAddress }}</span>
          </a-form-item>
        </a-col>
        <a-col v-if="status.certificate" :span="columnSpan">
          <a-form-item label="当前证书">
            <span>{{ status.certificate.subject }} · 有效期至 {{ formatDate(status.certificate.notAfter) }}</span>
          </a-form-item>
        </a-col>
      </a-row>
      <a-row :key="`upload-${uploadVersion}`" :gutter="24">
        <a-col v-for="field in uploadFields" :key="field.key" :span="columnSpan">
          <a-form-item :label="field.label">
            <div class="https-settings__upload">
              <label
                :data-testid="`${field.key}-dropzone`"
                class="https-settings__dropzone"
                :class="{ 'is-dragover': dragging === field.key, 'is-disabled': disabled }"
                @dragover.prevent="!disabled && (dragging = field.key)"
                @dragleave.prevent="dragging = undefined"
                @drop.prevent="dropFile($event, field.key)"
              >
                <input
                  :data-testid="field.key"
                  :aria-label="field.label"
                  type="file"
                  :accept="field.accept"
                  :disabled="disabled"
                  @change="chooseFile($event, field.key)"
                />
                <IconUpload class="https-settings__upload-icon" aria-hidden="true" />
                <span class="https-settings__upload-text">拖入文件或<strong>点击选择</strong></span>
              </label>
              <div v-if="field.file" class="https-settings__selected-file">
                <IconFile aria-hidden="true" />
                <span class="https-settings__file-name" :title="field.file.name">{{ field.file.name }}</span>
                <span class="https-settings__file-size">{{ Math.max(1, Math.ceil(field.file.size / 1024)) }} KB</span>
                <a-button
                  :data-testid="`remove-${field.key}`"
                  :aria-label="`移除${field.label}`"
                  type="text"
                  size="small"
                  :disabled="disabled"
                  @click="selectFile(undefined, field.key)"
                  >移除</a-button
                >
              </div>
            </div>
            <template #extra>{{ field.hint }}，单文件最大 1 MiB</template>
          </a-form-item>
        </a-col>
      </a-row>
      <a-form-item v-if="validating || uploaded" label="证书校验">
        <span v-if="validating">正在校验证书与私钥…</span>
        <span v-else-if="uploaded">新证书：{{ uploaded.subject }} · 有效期至 {{ formatDate(uploaded.notAfter) }}</span>
      </a-form-item>
      <a-form-item v-if="canSyncZLM && (certificate || privateKey)" label="证书同步">
        <a-checkbox v-model="syncZlm" data-testid="sync-zlm" :disabled="disabled">同时同步到 ZLMediaKit</a-checkbox>
        <template #extra>
          <span v-if="syncZlm" class="https-settings__warning"
            >同步需要重启 ZLMediaKit，正在进行的预览、回放、推流及对讲可能中断，需要重新连接。</span
          >
          <span v-else>仅更新 Nginx 证书，ZLMediaKit 保留原证书。</span>
        </template>
      </a-form-item>
    </a-form>
    <div v-if="status?.supported" class="https-settings__status">
      <a-row :gutter="[24, 16]">
        <a-col :span="columnSpan">
          <div class="https-settings__service">
            <span
              data-testid="nginx-status"
              class="https-settings__health"
              :class="{ 'https-settings__warning': !status.nginxHealthy }"
              >Nginx 管理入口：{{ status.nginxHealthy ? "探测正常" : "尚未确认生效" }}</span
            >
            <span v-if="status.probeError" class="https-settings__warning">{{ status.probeError }}</span>
            <span v-if="status.nginxFingerprint" class="https-settings__fingerprint"
              >Nginx 指纹：{{ status.nginxFingerprint }}</span
            >
          </div>
        </a-col>
        <a-col
          v-if="status.zlmHealthy !== undefined || status.zlmEndpoints?.length || status.zlmFingerprint || status.zlmProbeError"
          :span="columnSpan"
        >
          <div class="https-settings__service">
            <span
              v-if="status.zlmHealthy !== undefined"
              data-testid="zlm-status"
              class="https-settings__health"
              :class="{ 'https-settings__warning': !status.zlmHealthy }"
              >ZLMediaKit HTTPS/WSS：{{ status.zlmHealthy ? "探测正常" : "探测失败" }}</span
            >
            <span v-if="status.zlmProbeError" class="https-settings__warning">{{ status.zlmProbeError }}</span>
            <div v-for="endpoint in status.zlmEndpoints" :key="endpoint.port" :data-testid="`zlm-endpoint-${endpoint.port}`">
              <span :class="{ 'https-settings__warning': !endpoint.healthy }"
                >ZLMediaKit TLS 端口 {{ endpoint.port }}：{{ endpoint.healthy ? "探测正常" : "探测失败" }}</span
              >
              <div v-if="endpoint.fingerprint" class="https-settings__fingerprint">证书指纹：{{ endpoint.fingerprint }}</div>
              <div v-if="endpoint.error" class="https-settings__warning">{{ endpoint.error }}</div>
            </div>
            <span v-if="!status.zlmEndpoints?.length && status.zlmFingerprint" class="https-settings__fingerprint"
              >ZLMediaKit 指纹：{{ status.zlmFingerprint }}</span
            >
          </div>
        </a-col>
      </a-row>
    </div>
  </a-card>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from "vue";
import type { AxiosError } from "axios";
import { Message, Modal } from "@arco-design/web-vue";
import SNumberField from "@/components/s-number-field/index.vue";
import { IconFile, IconRefresh, IconSave, IconUpload } from "@arco-design/web-vue/es/icon";
import { hasPermission } from "@/hooks/usePermission";
import { applyHTTPS, checkHTTPSPort, getHTTPSStatus, validateHTTPSCertificate } from "@/api/https-management";
import type { HTTPSCertificate, HTTPSOperation, HTTPSStatus } from "@/api/https-management";

const props = withDefaults(defineProps<{ actionsTarget?: HTMLElement; layout?: "horizontal" | "vertical" }>(), {
  layout: "horizontal"
});
const columnSpan = computed(() => (props.layout === "vertical" ? 24 : 12));
const status = ref<HTTPSStatus>();
// 与后端默认保持一致：新装的管理页是明文 HTTP，开关由管理员在这里打开。
const draft = reactive({ enabled: false, port: 51000 });
const certificate = ref<File>();
const privateKey = ref<File>();
type UploadField = "certificate" | "privateKey";
const dragging = ref<UploadField>();
const uploadFields = computed(() => [
  {
    key: "certificate" as const,
    label: "证书文件",
    accept: ".pem,.crt,.cer",
    hint: "支持 PEM / CRT / CER",
    file: certificate.value
  },
  { key: "privateKey" as const, label: "私钥文件", accept: ".pem,.key", hint: "支持未加密 PEM / KEY", file: privateKey.value }
]);
const uploaded = ref<HTTPSCertificate>();
const syncZlm = ref(true);
const loading = ref(false);
const checking = ref(false);
const validating = ref(false);
const busy = ref(false);
const error = ref("");
const notice = ref("");
const targetAddress = ref("");
const uploadVersion = ref(0);
let submitted: { id: string; generation: number } | undefined;
const disabled = computed(() => !status.value?.supported || busy.value || !hasPermission("system:config:update"));
// 容器部署只开放"换证书"：端口与开关由编排固定（改端口会打断 SIP=HTTPS+64 的推导）。
// ⛔ 缺省视为可用，兼容老后端（没这个字段时行为与以前完全一致）。
const canToggle = computed(() => status.value?.capabilities?.toggle !== false);
const canSyncZLM = computed(() => status.value?.capabilities?.syncZlm !== false);
let timer: ReturnType<typeof setTimeout> | undefined;
let validationGeneration = 0;
let disposed = false;
const formatDate = (value: string) => new Date(value).toLocaleDateString();
const operationLabel = (state: HTTPSOperation["state"]) =>
  ({ running: "执行中", succeeded: "已生效", failed: "失败", partial: "部分成功", recovery_required: "需要检查恢复" })[state];
const serviceLabel = (state: string) =>
  ({ pending: "等待应用", unchanged: "未变更", applied: "已应用", restored: "已恢复", recovery_required: "需要检查恢复" })[
    state
  ] || state;
const portField = ref<InstanceType<typeof SNumberField>>();
const portVersion = ref(0);
const portError = computed(() => draft.enabled && portField.value?.error);
const displayPort = computed({
  get: () => (draft.enabled ? draft.port : status.value?.httpPort),
  set: (port: number | null | undefined) => {
    if (draft.enabled && port != null) draft.port = port;
  }
});
const previewAddress = computed(() => {
  const url = new URL(window.location.href);
  url.protocol = draft.enabled ? "https:" : "http:";
  url.port = String(draft.enabled ? draft.port : status.value?.httpPort);
  return url.href;
});
async function refresh() {
  loading.value = true;
  clearTimeout(timer);
  try {
    const response = await getHTTPSStatus();
    status.value = response.data;
    busy.value = response.data.operation?.state === "running";
    error.value = "";
    if (response.data.supported && !busy.value) {
      Object.assign(draft, response.data.settings);
      ++portVersion.value;
    }
    const operation = response.data.operation;
    if (submitted && operation?.id !== submitted.id) {
      submitted = undefined;
      targetAddress.value = "";
    }
    if (submitted && operation && operation.state !== "running") {
      if (operation.nginx !== "applied") targetAddress.value = "";
      if (operation.nginx === "applied" && submitted.generation === validationGeneration) {
        certificate.value = undefined;
        privateKey.value = undefined;
        uploaded.value = undefined;
        ++validationGeneration;
        ++uploadVersion.value;
      }
      submitted = undefined;
    }
    notice.value = busy.value
      ? "配置正在应用，请稍候。"
      : operation
        ? `最近操作${operationLabel(operation.state)}；Nginx：${serviceLabel(operation.nginx)}，ZLMediaKit：${serviceLabel(operation.zlm)}`
        : "";
    if (busy.value && !disposed) timer = setTimeout(refresh, 2000);
  } catch (e) {
    busy.value = false;
    const failure = e as AxiosError<{ message?: string }>;
    const disconnected = !failure.response && (failure.code === "ERR_NETWORK" || failure.message === "Network Error");
    if (submitted && targetAddress.value && disconnected) {
      // 旧入口断连只能说明无法继续轮询，不能据此认定新入口已生效。
      error.value = "";
      notice.value = targetAddress.value.startsWith("http:")
        ? "关闭 HTTPS 的请求已提交。切换到 HTTP 时原连接会断开，请在新入口登录并确认配置。"
        : "HTTPS 配置已提交。切换地址时原连接会断开，请在新入口登录并确认配置。";
    } else {
      notice.value = "";
      error.value = failure.response?.data?.message || "读取 HTTPS 状态失败，请稍后刷新重试。";
    }
  } finally {
    loading.value = false;
  }
}
async function checkPort() {
  if (portError.value) {
    Message.error(portError.value);
    return;
  }
  checking.value = true;
  try {
    await checkHTTPSPort(draft.port);
    Message.success("端口检测通过；应用时将再次校验");
  } catch (e) {
    Message.error((e as Error).message || "端口检测失败");
  } finally {
    checking.value = false;
  }
}
async function chooseFile(event: Event, field: "certificate" | "privateKey") {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (file) await selectFile(file, field);
}
async function dropFile(event: DragEvent, field: UploadField) {
  dragging.value = undefined;
  if (disabled.value) return;
  const files = event.dataTransfer?.files;
  if (!files?.length) return;
  if (files.length !== 1) {
    error.value = "每次只能选择一个文件";
    return;
  }
  await selectFile(files[0], field);
}
async function selectFile(file: File | undefined, field: UploadField) {
  if (disabled.value) return;
  if (file && !(field === "certificate" ? /\.(pem|crt|cer)$/i : /\.(pem|key)$/i).test(file.name)) {
    error.value = field === "certificate" ? "请选择 PEM、CRT 或 CER 格式的证书" : "请选择未加密 PEM 或 KEY 格式的私钥";
    return;
  }
  if (file && file.size > 1024 * 1024) {
    error.value = "每个证书或私钥文件不能超过 1 MiB";
    return;
  }
  if (field === "certificate") certificate.value = file;
  else privateKey.value = file;
  uploaded.value = undefined;
  error.value = "";
  const generation = ++validationGeneration;
  validating.value = false;
  if (!certificate.value || !privateKey.value) return;
  validating.value = true;
  try {
    const response = await validateHTTPSCertificate(certificate.value, privateKey.value);
    if (generation === validationGeneration) uploaded.value = response.data;
  } catch (e) {
    if (generation === validationGeneration) error.value = (e as Error).message || "证书校验失败";
  } finally {
    if (generation === validationGeneration) validating.value = false;
  }
}
function confirmApply() {
  if (disabled.value || validating.value || ((certificate.value || privateKey.value) && !uploaded.value)) return;
  if (portError.value) {
    Message.error(portError.value);
    return;
  }
  if (!Number.isInteger(draft.port) || draft.port < 1 || draft.port > 65535) {
    Message.error("请输入 1—65535 之间的 HTTPS 端口");
    return;
  }
  const synchronize = !!uploaded.value && syncZlm.value && canSyncZLM.value;
  const options = { ...draft, syncZlm: synchronize };
  const files = { certificate: certificate.value, privateKey: privateKey.value };
  const generation = validationGeneration;
  const nextAddress = previewAddress.value;
  const current = status.value?.settings;
  const switching =
    canToggle.value && current && (current.enabled !== options.enabled || (options.enabled && current.port !== options.port));
  Modal.confirm({
    title: canToggle.value ? "应用 HTTPS 配置" : "更换访问证书",
    content: canToggle.value
      ? (synchronize
          ? "本次将重载 Nginx 并重启 ZLMediaKit。预览、回放、推流及对讲可能中断，需要重新连接。"
          : "本次将重载 Nginx，管理页面连接可能断开。") + `应用后请访问：${nextAddress}。是否继续？`
      : "本次将替换 Nginx 使用的访问证书，几秒内自动重载生效，页面连接不会中断。是否继续？",
    onOk: async () => {
      if (disabled.value) return;
      busy.value = true;
      error.value = "";
      notice.value = "";
      targetAddress.value = "";
      submitted = undefined;
      try {
        const response = await applyHTTPS(options, files.certificate, files.privateKey);
        submitted = { id: response.data.id, generation };
        if (status.value) status.value.operation = response.data;
        if (switching) targetAddress.value = nextAddress;
        notice.value = canToggle.value ? "配置正在应用，请稍候。" : "证书正在应用，Nginx 会在几秒内自动重载，请等待状态确认。";
        if (!disposed) timer = setTimeout(refresh, 1500);
      } catch (e) {
        busy.value = false;
        const failure = e as AxiosError<{ message?: string }>;
        if (switching && !failure.response) targetAddress.value = nextAddress;
        error.value = failure.response?.data?.message || "未收到服务器响应，尚未确认生效。请刷新状态核对。";
      }
    }
  });
}
onMounted(refresh);
onBeforeUnmount(() => {
  disposed = true;
  ++validationGeneration;
  clearTimeout(timer);
});
</script>

<style scoped lang="scss">
.https-settings {
  overflow-wrap: anywhere;
}
.mb-4 {
  margin-bottom: 16px;
}
.https-settings a {
  color: var(--uvp-brand);
}
.https-settings__port {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  width: 100%;
  min-width: 0;
}
.https-settings__port .s-number-field {
  flex: 1;
  min-width: 0;
}
.https-settings__upload {
  width: 100%;
  min-width: 0;
}
.https-settings__dropzone {
  position: relative;
  box-sizing: border-box;
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: center;
  min-height: 76px;
  padding: 12px;
  text-align: center;
  background: var(--uvp-list-panel-bg);
  border: 1px dashed var(--uvp-search-secondary-btn-border);
  border-radius: 10px;
  transition:
    background 0.2s,
    border-color 0.2s;

  &:hover:not(.is-disabled),
  &:focus-within,
  &.is-dragover {
    outline: 2px solid var(--uvp-brand-soft);
    background: var(--uvp-brand-soft);
    border-color: var(--uvp-brand);
  }

  &.is-disabled {
    opacity: 0.5;
  }

  input {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    cursor: pointer;
    opacity: 0;

    &:disabled {
      cursor: not-allowed;
    }
  }
}
.https-settings__upload-icon {
  flex: none;
  font-size: 20px;
  color: var(--uvp-text-tertiary);
}
.https-settings__upload-text {
  font-size: 14px;
  color: var(--uvp-text-secondary);

  strong {
    font-weight: 500;
    color: var(--uvp-brand);
  }
}
.https-settings__selected-file {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 8px 12px;
  margin-top: 10px;
  background: var(--uvp-list-panel-bg);
  border-radius: 8px;
}
.https-settings__file-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.https-settings__file-size {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--uvp-text-tertiary);
}
.https-settings__status {
  padding-top: 16px;
  font-size: 13px;
  line-height: 20px;
  color: var(--uvp-text-secondary);
  border-top: 1px solid var(--uvp-panel-border);
}
.https-settings__service {
  display: grid;
  gap: 6px;
}
.https-settings__health {
  font-weight: 500;
  color: var(--uvp-text-primary);

  &::before {
    display: inline-block;
    width: 7px;
    height: 7px;
    margin: 0 8px 2px 0;
    content: "";
    background: var(--uvp-success);
    border-radius: 50%;
  }
}
.https-settings__warning {
  color: var(--uvp-warning);

  &::before {
    background: currentcolor;
  }
}
.https-settings__fingerprint {
  font-size: 12px;
  color: var(--uvp-text-tertiary);
  word-break: break-all;
}
</style>
