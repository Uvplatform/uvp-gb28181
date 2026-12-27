import { flushPromises, mount } from "@vue/test-utils";
import { Modal } from "@arco-design/web-vue";
import { beforeEach, describe, expect, it, vi } from "vitest";
import SipSetupModal from "./SipSetupModal.vue";

const mocks = vi.hoisted(() => ({
  form: {
    deploymentMode: "public",
    listenIp: "192.168.1.10",
    advertiseIp: "203.0.113.10",
    hookIp: "192.0.2.11",
    sdpIp: "192.0.2.12",
    streamIp: "192.0.2.13",
    port: 5061,
    domain: "3402000000",
    serverId: "34020000002000000001",
    password: ""
  },
  save: vi.fn(),
  loadStatus: vi.fn(),
  loadNetwork: vi.fn(),
  status: null as unknown
}));

vi.mock("@/views/gb28181/sip/useSipSetup", async () => {
  const vue = await import("vue");
  const status = vue.ref(null);
  mocks.status = status;
  return {
    useSipSetup: () => ({
      form: vue.reactive(mocks.form),
      saving: vue.ref(false),
      status,
      network: vue.ref(null),
      hasExistingPassword: vue.ref(true),
      error: vue.ref(""),
      save: mocks.save,
      loadStatus: mocks.loadStatus,
      loadNetwork: mocks.loadNetwork
    })
  };
});

const ModalStub = {
  props: ["visible"],
  template: '<div v-if="visible"><div class="arco-modal-body"><slot /></div><footer><slot name="footer" /></footer></div>'
};

const ButtonStub = {
  props: ["disabled", "loading"],
  emits: ["click"],
  template: '<button :disabled="disabled" @click="$emit(\'click\')"><slot name="icon" /><slot /></button>'
};

function mountModal(editing: boolean) {
  return mount(SipSetupModal, {
    props: { visible: true, editing },
    global: { stubs: { "a-modal": ModalStub, "a-button": ButtonStub } }
  });
}

async function advanceToConfirmation(wrapper: ReturnType<typeof mountModal>) {
  for (let i = 0; i < 3; i++) {
    await wrapper
      .findAll("button")
      .find(button => button.text().includes("下一步"))!
      .trigger("click");
  }
}

describe("SipSetupModal SIP reload confirmation", () => {
  beforeEach(() => {
    mocks.save.mockReset().mockResolvedValue({ reloadedOk: true, mediaDefaultsApplied: true });
    mocks.loadStatus.mockReset().mockResolvedValue(undefined);
    mocks.loadNetwork.mockReset().mockResolvedValue(undefined);
    (mocks.status as { value: unknown }).value = null;
    vi.spyOn(Modal, "confirm").mockReset();
  });

  it("warns before applying edits and saves only after confirmation", async () => {
    const wrapper = mountModal(true);
    await advanceToConfirmation(wrapper);
    await wrapper
      .findAll("button")
      .find(button => button.text().includes("保存并应用"))!
      .trigger("click");

    expect(Modal.confirm).toHaveBeenCalledOnce();
    expect(mocks.save).not.toHaveBeenCalled();
    const confirmation = vi.mocked(Modal.confirm).mock.calls[0][0];
    expect(confirmation.content).toContain("SIP 信令会短暂中断");
    expect(confirmation.content).toContain("点播、回放、对讲");
    expect(confirmation.content).toContain("不会重启");

    await confirmation.onOk?.();
    await flushPromises();
    expect(mocks.save).toHaveBeenCalledOnce();
  });

  it("shows the real runtime failure instead of the first-time guide when SIP failed", async () => {
    (mocks.status as { value: unknown }).value = {
      configStatus: "configured",
      runtime: { state: "failed", errorSummary: "context deadline exceeded", updatedAt: "" }
    };
    const wrapper = mountModal(false);
    await flushPromises();

    expect(wrapper.text()).toContain("SIP 服务启动失败");
    expect(wrapper.text()).toContain("context deadline exceeded");
    expect(wrapper.text()).not.toContain("首次接入国标设备前需要完成平台接入配置");
  });

  it("keeps the first-time guide for an unconfigured platform", async () => {
    (mocks.status as { value: unknown }).value = {
      configStatus: "unconfigured",
      runtime: { state: "unconfigured", updatedAt: "" }
    };
    const wrapper = mountModal(false);
    await flushPromises();

    expect(wrapper.text()).toContain("首次接入国标设备前需要完成平台接入配置");
    expect(wrapper.text()).not.toContain("SIP 服务启动失败");

    await advanceToConfirmation(wrapper);
    expect(wrapper.find(".sip-modal-intro").exists()).toBe(false);
    expect(wrapper.get("footer").text()).toContain("保存并启动");
    await wrapper
      .findAll("button")
      .find(button => button.text().includes("上一步"))!
      .trigger("click");
    expect(wrapper.find(".sip-modal-intro").exists()).toBe(true);
  });

  it("shows the latest startup failure at the top of the scrollable confirmation", async () => {
    (mocks.status as { value: unknown }).value = { runtime: { state: "failed", errorSummary: "上次启动失败" } };
    mocks.save.mockResolvedValue({ reloadedOk: false, reloadError: "端口被占用" });
    const wrapper = mountModal(false);
    await advanceToConfirmation(wrapper);
    expect(wrapper.get(".sip-modal-intro").text()).toContain("上次启动失败");

    const body = wrapper.get(".arco-modal-body").element;
    body.scrollTop = 100;
    await wrapper.get("footer button:last-child").trigger("click");
    await flushPromises();
    expect(body.scrollTop).toBe(0);
    expect(wrapper.text()).not.toContain("上次启动失败");
    expect(wrapper.get(".sip-modal-error").text()).toContain("端口被占用");
    expect(wrapper.get("footer").text()).toContain("保存并启动");
  });

  it("closes with a restarting notice when the old SIP is still draining", async () => {
    mocks.save.mockResolvedValue({ reloadedOk: true, reloading: true, mediaDefaultsApplied: true });
    const wrapper = mountModal(false);
    await advanceToConfirmation(wrapper);
    await wrapper
      .findAll("button")
      .find(button => button.text().includes("保存并启动"))!
      .trigger("click");
    await flushPromises();

    expect(wrapper.emitted("saved")).toBeTruthy();
    expect(wrapper.emitted("close")).toBeTruthy();
  });

  it("starts the initial setup without a reload warning", async () => {
    const wrapper = mountModal(false);
    await advanceToConfirmation(wrapper);
    await wrapper
      .findAll("button")
      .find(button => button.text().includes("保存并启动"))!
      .trigger("click");
    await flushPromises();

    expect(Modal.confirm).not.toHaveBeenCalled();
    expect(mocks.save).toHaveBeenCalledOnce();
  });
});
