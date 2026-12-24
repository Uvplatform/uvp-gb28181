import { flushPromises, mount } from "@vue/test-utils";
import { expect, it, vi } from "vitest";
import SnapshotUploadPanel from "./SnapshotUploadPanel.vue";

const mocks = vi.hoisted(() => ({
  listChannels: vi.fn(),
  createDeviceSnapshotSession: vi.fn(),
  getDeviceSnapshotSession: vi.fn()
}));
vi.mock("../device-mgmt/api", () => ({ listChannels: mocks.listChannels }));
vi.mock("@/api/gb28181", () => mocks);
vi.mock("@/hooks/usePermission", () => ({ hasPermission: () => true }));

const stubs = {
  "a-button": { template: "<button v-bind='$attrs'><slot /></button>" },
  "a-modal": {
    props: ["visible", "modalClass"],
    template: "<div v-if='visible' :class='modalClass'><slot /><footer><slot name='footer' /></footer></div>"
  },
  "a-select": { template: "<select><slot /></select>" },
  "a-option": { props: ["value"], template: "<option :value='value'><slot /></option>" },
  "a-card": { template: "<div><slot /></div>" },
  "a-form": { template: "<form><slot /></form>" },
  "a-form-item": { template: "<div><slot /></div>" },
  "a-radio-group": true,
  "a-radio": true
};

it("keeps advanced settings collapsed unless automatic detection fails", () => {
  const base = { manual: false, address: "", disabled: false, unsaved: false, savedManual: false };
  const wrapper = mount(SnapshotUploadPanel, {
    props: { ...base, effectiveAddress: "http://203.0.113.10:51065" },
    global: { stubs }
  });
  const toggle = wrapper.findAll("button").find(button => button.text() === "高级")!;
  const editor = wrapper.get(`[id='${toggle.attributes("aria-controls")}']`);
  expect(editor.attributes("style")).toContain("display: none");
  wrapper.unmount();

  const failed = mount(SnapshotUploadPanel, {
    props: { ...base, automaticError: "未配置公网收图入口" },
    global: { stubs }
  });
  const collapse = failed.findAll("button").find(button => button.text() === "收起")!;
  const failedEditor = failed.get(`[id='${collapse.attributes("aria-controls")}']`);
  expect(failedEditor.attributes("style") ?? "").not.toContain("display: none");
  failed.unmount();
});

it("tests the saved address and waits for a stored image", async () => {
  vi.useFakeTimers();
  const button = { template: "<button v-bind='$attrs'><slot /></button>" };
  const modal = {
    props: ["visible", "modalClass"],
    template: "<div v-if='visible' :class='modalClass'><slot /><footer><slot name='footer' /></footer></div>"
  };
  const select = { template: "<select @change='$emit(\"update:modelValue\", Number($event.target.value))'><slot /></select>" };
  const option = { props: ["value"], template: "<option :value='value'><slot /></option>" };
  const wrapper = mount(SnapshotUploadPanel, {
    props: {
      effectiveAddress: "http://capture.internal:51065",
      savedManual: false,
      manual: false,
      address: "",
      disabled: false,
      unsaved: true
    },
    global: {
      stubs: {
        "a-button": button,
        "a-modal": modal,
        "a-select": select,
        "a-option": option,
        "a-card": { template: "<div><slot /></div>" },
        "a-form": { template: "<form><slot /></form>" },
        "a-form-item": { template: "<div><slot /></div>" },
        "a-radio-group": true,
        "a-radio": true
      }
    }
  });
  try {
    const testButton = wrapper.findAll("button").find(item => item.text() === "测试抓拍")!;
    expect(testButton.attributes("disabled")).toBeDefined();
    await wrapper.setProps({ unsaved: false });
    mocks.listChannels.mockResolvedValue({ code: 0, data: { list: [{ id: 4, channelId: "37010301021320000002" }] } });
    mocks.createDeviceSnapshotSession.mockResolvedValue({ code: 0, data: { sessionId: "capture" } });
    mocks.getDeviceSnapshotSession
      .mockResolvedValueOnce({ code: 0, data: { state: "waiting", notifiedCount: 1, files: [] } })
      .mockResolvedValueOnce({ code: 0, data: { state: "completed", files: [{ name: "capture.jpg" }] } });
    await testButton.trigger("click");
    await flushPromises();
    expect(mocks.listChannels).toHaveBeenCalledWith(expect.objectContaining({ status: "online" }));
    const footer = wrapper.get(".uvp-system-dialog footer");
    await wrapper.get("select").setValue("4");
    await footer
      .findAll("button")
      .find(item => item.text() === "抓拍一张")!
      .trigger("click");
    await flushPromises();
    expect(mocks.createDeviceSnapshotSession).toHaveBeenCalledWith(4, { snapNum: 1, interval: 1 });
    expect(wrapper.text()).toContain("等待设备回传图片");
    await vi.advanceTimersByTimeAsync(1000);
    expect(wrapper.text()).toContain("已收到并入库 1 张图片");
  } finally {
    wrapper.unmount();
    vi.useRealTimers();
  }
});
