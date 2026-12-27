<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Message, Modal } from "@arco-design/web-vue";
import { AlertCircle, Bell, ChevronLeft, ChevronRight, Save } from "lucide-vue-next";
import DeploymentStep from "@/views/gb28181/sip/steps/DeploymentStep.vue";
import NetworkStep from "@/views/gb28181/sip/steps/NetworkStep.vue";
import IdentityStep from "@/views/gb28181/sip/steps/IdentityStep.vue";
import ConfirmStep from "@/views/gb28181/sip/steps/ConfirmStep.vue";
import { useSipSetup } from "@/views/gb28181/sip/useSipSetup";
import { identityCanContinue, networkCanContinue } from "@/views/gb28181/sip/sipSetupRules";
import { mediaAddressesCanContinue, resolveMediaAddressPolicy } from "@/views/gb28181/sip/mediaNetworkAddress";

const props = withDefaults(
  defineProps<{
    visible: boolean;
    // editing=true:从"编辑配置"入口进,标题/文案切换成编辑态,隐藏"稍后再配"按钮.
    // editing=false(默认):首装引导,允许"稍后再配".
    editing?: boolean;
  }>(),
  { editing: false }
);
const emit = defineEmits<{
  close: [];
  saved: [];
}>();

const modalTitle = computed(() => (props.editing ? "编辑平台接入配置" : "平台接入配置"));

const setup = useSipSetup();
// runtime.state=failed 时后端其实已配置好、只是 SIP 服务没起来：别再拿
// 「首次接入」文案冒充，直接把失败原因摆出来（否则用户以为配置丢了要重走引导）。
const runtimeFailed = computed(() => setup.status.value?.runtime?.state === "failed");
const runtimeError = computed(() => setup.status.value?.runtime?.errorSummary ?? "");
const step = ref(1);
// reloadError 用于保存后热启动失败时,把后端的错误信息展示在 Modal 里,让用户改端口/IP 后重试.
const reloadError = ref("");
const stepBody = ref<HTMLElement | null>(null);

// 切换步骤或启动失败后，从顶部展示新内容，避免沿用上一步的滚动位置。
watch([step, reloadError], () => {
  const body = stepBody.value?.closest(".arco-modal-body");
  if (body) body.scrollTop = 0;
});

const canNext = computed(() => {
  if (step.value === 1) return setup.form.deploymentMode !== "";
  if (step.value === 2)
    return (
      networkCanContinue(setup.form.deploymentMode, setup.form.listenIp, setup.form.advertiseIp) &&
      // 三个媒体地址是否必填由「当前选中的网卡」决定（虚拟网卡 / 0.0.0.0 ⇒ 必填），
      // 判据包在 resolveMediaAddressPolicy 里，与 NetworkStep 的提示同源。
      mediaAddressesCanContinue(
        resolveMediaAddressPolicy({
          deploymentMode: setup.form.deploymentMode,
          listenIp: setup.form.listenIp,
          advertiseIp: setup.form.advertiseIp,
          networkItems: setup.network.value?.items
        }),
        setup.form.hookIp,
        setup.form.sdpIp,
        setup.form.streamIp
      )
    );
  if (step.value === 3)
    return identityCanContinue(
      setup.form.port,
      setup.form.serverId,
      setup.form.domain,
      setup.form.password,
      setup.hasExistingPassword.value
    );
  return true;
});

// 每次 Modal 打开都拉一次最新配置 + 网络接口,避免用先前会话残留.
watch(
  () => props.visible,
  async open => {
    if (!open) return;
    step.value = 1;
    reloadError.value = "";
    try {
      await Promise.all([setup.loadStatus(), setup.loadNetwork()]);
    } catch {
      Message.warning(setup.error.value || "部分配置数据加载失败,可以先手动填写");
    }
  }
);

async function save() {
  if (setup.saving.value) return;
  reloadError.value = "";
  try {
    const result = await setup.save();
    if (result.reloadedOk) {
      if (result.reloading) {
        Message.info("SIP 配置已保存，SIP 服务正在重启，请稍候查看状态");
      } else if (result.mediaDefaultsApplied === false) {
        Message.warning(`SIP 服务已启动，但媒体节点默认值更新失败：${result.mediaDefaultsError || "请检查媒体节点状态"}`);
      } else {
        Message.success("SIP 配置已保存并成功启动");
      }
      emit("saved");
      emit("close");
    } else {
      // 保存到 DB 成功,但热启动失败(端口冲突/IP 不可达等).
      // Modal 保持打开,把错误显示在 banner 里,用户改一个字段就能再点保存.
      reloadError.value = result.reloadError || "SIP 服务启动失败,请检查配置";
      if (result.mediaDefaultsApplied === false) {
        Message.warning(`媒体节点默认值更新也失败：${result.mediaDefaultsError || "请检查媒体节点状态"}`);
      }
      step.value = 4; // 停留在确认页,让用户看到当前 payload
    }
  } catch {
    Message.error(setup.error.value || "保存失败");
  }
}

function handleSave() {
  if (!props.editing) {
    void save();
    return;
  }

  Modal.confirm({
    title: "应用 SIP 配置会短暂中断信令",
    content:
      "确认后，系统会在后端进程内关闭并重新启动 SIP 服务。切换期间 SIP 信令会短暂中断，设备注册状态可能短暂变化并需要重新注册；正在进行的点播、回放、对讲等 SIP 操作可能失败。UVP 后端整体与 ZLMediaKit 不会重启。",
    okText: "确认保存并应用",
    cancelText: "取消",
    modalClass: "uvp-system-dialog",
    onOk: save
  });
}

function skipLater() {
  // 允许用户先进系统.status 保留 unconfigured,header 铃铛红点常亮.
  emit("close");
}
</script>

<template>
  <a-modal
    :visible="visible"
    :title="modalTitle"
    width="min(760px, calc(100vw - 24px))"
    :mask-closable="false"
    :esc-to-close="false"
    :closable="editing"
    modal-class="uvp-system-dialog sip-setup-dialog"
    unmount-on-close
    @cancel="skipLater"
  >
    <div
      v-if="!editing && !reloadError && (step < 4 || runtimeFailed)"
      class="sip-modal-intro"
      :class="{ 'sip-modal-intro--failed': runtimeFailed }"
    >
      <span class="sip-modal-intro-badge">
        <AlertCircle v-if="runtimeFailed" :size="14" />
        <Bell v-else :size="14" />
      </span>
      <div class="sip-modal-intro-text">
        <template v-if="runtimeFailed">
          <strong>SIP 服务启动失败</strong>
          <span>{{ runtimeError || "SIP 服务当前未运行，请核对下方配置后重新保存" }}</span>
        </template>
        <template v-else>
          <strong>首次接入国标设备前需要完成平台接入配置</strong>
          <span>点稍后再配也可以先进入系统,右上角铃铛会一直提醒你完成配置</span>
        </template>
      </div>
    </div>

    <a-steps :current="step" size="small" class="sip-modal-steps">
      <a-step title="部署方式" description="局域网 / 公网" />
      <a-step title="网络地址" description="接入与媒体地址" />
      <a-step title="SIP 身份" description="ID / 域 / 密码" />
      <a-step title="确认" description="核对信息" />
    </a-steps>

    <div v-if="reloadError" class="sip-modal-error">
      <span class="sip-modal-error-icon">
        <AlertCircle :size="18" />
      </span>
      <div class="sip-modal-error-body">
        <strong>SIP 服务启动失败</strong>
        <span>{{ reloadError }}</span>
        <em>配置已保存,请修改后再试.常见原因:端口被占用、监听 IP 不可达。</em>
      </div>
    </div>

    <div ref="stepBody" class="sip-modal-body">
      <DeploymentStep v-if="step === 1" v-model="setup.form.deploymentMode" />
      <NetworkStep
        v-else-if="step === 2"
        :form="setup.form"
        :network="setup.network.value"
        @update="Object.assign(setup.form, $event)"
      />
      <IdentityStep
        v-else-if="step === 3"
        :form="setup.form"
        :has-existing-password="setup.hasExistingPassword.value"
        @update="Object.assign(setup.form, $event)"
      />
      <ConfirmStep v-else :form="setup.form" :has-password="setup.hasExistingPassword.value" :network="setup.network.value" />
    </div>

    <template #footer>
      <a-button v-if="editing" type="text" class="sip-modal-skip" @click="skipLater">取消</a-button>
      <a-button v-else type="text" class="sip-modal-skip" @click="skipLater">稍后再配</a-button>
      <span class="sip-modal-spacer" />
      <a-button v-if="step > 1" @click="step--">
        <template #icon><ChevronLeft :size="16" /></template>
        上一步
      </a-button>
      <a-button v-if="step < 4" type="primary" :disabled="!canNext" @click="step++">
        下一步
        <template #icon><ChevronRight :size="16" /></template>
      </a-button>
      <a-button v-else type="primary" :loading="setup.saving.value" @click="handleSave">
        <template #icon><Save :size="16" /></template>
        {{ editing ? "保存并应用" : "保存并启动" }}
      </a-button>
    </template>
  </a-modal>
</template>

<style lang="scss">
/* uvp-system-dialog 大部分样式已由全局 arco-overrides / uvp-ui-language 提供;
   这里只补 SIP 引导页专有的排版. */
.arco-modal.sip-setup-dialog {
  box-sizing: border-box;
  display: inline-flex;
  flex-direction: column;
  max-height: calc(100vh - 24px);
  max-height: calc(100dvh - 24px);
}

.sip-setup-dialog .arco-modal-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.sip-setup-dialog .arco-modal-body > * {
  flex-shrink: 0;
}

.sip-setup-dialog .sip-modal-intro-text,
.sip-setup-dialog .sip-modal-error-body {
  min-width: 0;
  overflow-wrap: anywhere;
}

.sip-setup-dialog .sip-modal-intro {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 14px 16px;
  background: var(--uvp-brand-soft);
  border: 1px solid rgb(37 99 235 / 12%);
  border-radius: 10px;
}

.sip-setup-dialog .sip-modal-intro-badge {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  color: var(--uvp-solid-text);
  background: var(--uvp-solid-bg);
  border-radius: 8px;
}

.sip-setup-dialog .sip-modal-intro-text {
  display: flex;
  flex-direction: column;
  gap: 3px;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--uvp-text-secondary);
}

.sip-setup-dialog .sip-modal-intro-text strong {
  font-size: 13px;
  font-weight: 620;
  color: var(--uvp-text-primary);
}

.sip-setup-dialog .sip-modal-intro--failed {
  background: var(--uvp-danger-soft);
  border-color: var(--uvp-danger-border);
}

.sip-setup-dialog .sip-modal-intro--failed .sip-modal-intro-badge {
  color: var(--uvp-danger);
  background: transparent;
}

.sip-setup-dialog .sip-modal-intro--failed .sip-modal-intro-text strong,
.sip-setup-dialog .sip-modal-intro--failed .sip-modal-intro-text span {
  color: var(--uvp-danger);
}

.sip-setup-dialog .sip-modal-steps {
  padding: 6px 4px 4px;
}

.sip-setup-dialog .sip-modal-steps .arco-steps-item-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--uvp-text-primary);
}

.sip-setup-dialog .sip-modal-steps .arco-steps-item-description {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--uvp-text-tertiary);
}

.sip-setup-dialog .sip-modal-error {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 12px 14px;
  background: var(--uvp-danger-soft);
  border: 1px solid var(--uvp-danger-border);
  border-radius: 10px;
}

.sip-setup-dialog .sip-modal-error-icon {
  display: inline-flex;
  padding-top: 1px;
  color: var(--uvp-danger);
}

.sip-setup-dialog .sip-modal-error-body {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--uvp-danger);
}

.sip-setup-dialog .sip-modal-error-body strong {
  font-size: 13px;
  font-weight: 620;
}

.sip-setup-dialog .sip-modal-error-body em {
  font-size: 12px;
  font-style: normal;
  color: var(--uvp-text-tertiary);
}

.sip-setup-dialog .sip-modal-body {
  padding-top: 4px;
}

/* footer 通过 uvp-system-dialog 的 flex 布局排列.
   稍后再配按钮左对齐,占位符把主按钮推到右边 */
.sip-setup-dialog .arco-modal-footer {
  justify-content: flex-start !important;
}

.sip-setup-dialog .arco-modal-footer .sip-modal-skip {
  color: var(--uvp-text-tertiary);
}

.sip-setup-dialog .arco-modal-footer .sip-modal-skip:hover {
  color: var(--uvp-text-secondary);
  background: var(--uvp-shell-muted);
}

.sip-setup-dialog .arco-modal-footer .sip-modal-spacer {
  flex: 1;
}

@media (width <= 640px), (height <= 610px) {
  .sip-setup-dialog .sip-modal-steps .arco-steps-item-description {
    display: none;
  }
}

@media (height <= 610px) {
  .uvp-system-dialog.sip-setup-dialog .arco-modal-body {
    gap: 8px;
    padding-block: 12px !important;
  }

  .sip-setup-dialog .sip-modal-steps {
    padding-block: 0;
  }
}

@media (width <= 540px) {
  .sip-setup-dialog .sip-modal-steps .arco-steps-item {
    display: flex;
    flex: 1;
    flex-direction: column;
    align-items: center;
    margin-right: 0;
  }

  .sip-setup-dialog .sip-modal-steps .arco-steps-item-node {
    margin-right: 0;
  }

  .sip-setup-dialog .sip-modal-steps .arco-steps-item-title {
    padding-right: 0;
  }

  .sip-setup-dialog .sip-modal-steps .arco-steps-item:not(:last-child) .arco-steps-item-title::after {
    content: none;
  }
}

@media (width <= 440px) {
  .sip-setup-dialog .arco-modal-footer {
    flex-wrap: wrap;
    gap: 6px;
    padding-inline: 10px !important;
  }

  .uvp-system-dialog.sip-setup-dialog .arco-modal-footer > .arco-btn {
    margin-left: 0;
  }
}

@media (width <= 370px) {
  .sip-setup-dialog .arco-modal-footer > .arco-btn-primary {
    flex-basis: 100%;
  }
}
</style>
