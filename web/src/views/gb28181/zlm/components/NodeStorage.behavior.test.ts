import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import Panel from "./NodeConfigPanel.vue";

const mocks = vi.hoisted(() => ({
  load: vi.fn(),
  probe: vi.fn(),
  save: vi.fn(),
  warning: vi.fn(),
  error: vi.fn()
}));
vi.mock("@/api/gb28181-zlm", () => ({
  getZLMNodeConfig: mocks.load,
  checkZLMStoragePath: mocks.probe,
  updateZLMNodeConfig: mocks.save,
  testZLMNodeConnection: vi.fn()
}));
vi.mock("@arco-design/web-vue", () => ({
  Message: { success: vi.fn(), error: mocks.error },
  Modal: { warning: mocks.warning }
}));
const mp4 = "protocol.mp4_save_path";
const snap = "api.snapRoot";
const preview = (addDownloadRoot: boolean) => ({
  code: 0,
  data: { pathPreview: { path: "/disk/new", willCreate: true, addDownloadRoot } }
});
async function render(key: string) {
  mocks.load.mockResolvedValue({
    code: 0,
    data: { groups: [{ name: "录制与截图", items: [{ key, mode: "hot_reload", value: "/old" }] }] }
  });
  mocks.save.mockResolvedValue({ code: 0, data: { applied: [key], actual: { [key]: "/disk/new" } } });
  const view = mount(Panel, {
    props: { nodeId: 9 },
    global: {
      stubs: {
        "s-layout-search": { template: '<div><slot name="fields"/><slot name="actions"/></div>' },
        "a-table": {
          props: ["data"],
          provide() {
            return { rows: this.data };
          },
          template: '<div><slot name="columns"/></div>'
        },
        "a-table-column": { inject: ["rows"], template: '<div><slot v-for="row of rows" name="cell" :record="row"/></div>' },
        "a-spin": { template: "<div><slot/></div>" },
        "a-input-search": true,
        "a-alert": true,
        "a-empty": true,
        "icon-refresh": true
      }
    }
  });
  await flushPromises();
  const input = view.get(".config-input input");
  await input.setValue("/disk/new/");
  async function click(label: string) {
    const button = view.findAll("button").find(btn => btn.text() === label);
    if (!button) throw new Error("找不到按钮 " + label);
    await button.trigger("click");
    await flushPromises();
  }
  return { view, input, click };
}

describe("媒体节点存储目录", () => {
  beforeEach(() => vi.clearAllMocks());
  it("检测抓图目录不保存，保存时重新检测且不添加下载根", async () => {
    mocks.probe.mockResolvedValue(preview(false));
    const { view, click } = await render(snap);
    await click("检测目录");
    expect(view.text()).toContain("保存时将创建目录");
    expect(mocks.save).not.toHaveBeenCalled();
    await click("保存配置");
    expect(mocks.probe).toHaveBeenCalledTimes(2);
    expect(mocks.warning).not.toHaveBeenCalled();
    expect(mocks.save).toHaveBeenCalledWith(9, { [snap]: "/disk/new/" }, undefined);
    view.unmount();
  });
  it("录像下载授权绑定规范化路径，取消后保留草稿", async () => {
    mocks.probe.mockResolvedValue(preview(true));
    mocks.warning.mockImplementationOnce(options => options.onCancel()).mockImplementationOnce(options => options.onOk());
    const { view, click } = await render(mp4);
    await click("保存配置");
    expect(mocks.save).not.toHaveBeenCalled();
    expect(view.text()).toContain("1 项未保存");
    await click("保存配置");
    expect(mocks.save).toHaveBeenCalledWith(9, { [mp4]: "/disk/new/" }, "/disk/new");
    view.unmount();
  });
  it("权限错误仅在对应字段显示，重新编辑后清除", async () => {
    mocks.probe.mockRejectedValue({
      response: { status: 400, data: { message: "invalid_config_value: 路径配置错误：权限不足" } }
    });
    const { view, input, click } = await render(mp4);
    await click("保存配置");
    expect(view.get(".path-check").text()).toBe("路径配置错误：权限不足");
    expect(mocks.error).not.toHaveBeenCalled();
    expect(mocks.save).not.toHaveBeenCalled();
    await input.setValue("/other");
    expect(view.find(".path-check").exists()).toBe(false);
    view.unmount();
  });
});
