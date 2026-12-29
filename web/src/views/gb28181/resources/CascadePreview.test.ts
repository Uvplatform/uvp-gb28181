import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import CascadePreview from "./CascadePreview.vue";

const { previewCascade, previewPlatforms } = vi.hoisted(() => ({ previewCascade: vi.fn(), previewPlatforms: vi.fn() }));
vi.mock("./directory", () => ({ previewCascade, previewPlatforms }));

async function render() {
  previewPlatforms.mockResolvedValue({
    list: [
      { id: 3, name: "131", publishCivil: true, publishGroup: true },
      { id: 7, name: "其他上级", publishCivil: false, publishGroup: false }
    ]
  });
  const view = mount(CascadePreview, {
    global: {
      stubs: {
        "a-modal": { template: "<section><slot/></section>" },
        "a-select": { template: `<button class="switch" @click="$emit('change', 7)">切换</button>` },
        "a-checkbox": true,
        "a-alert": { template: "<div><slot/><slot name='action'/></div>" },
        "a-link": { template: "<button class='retry'><slot/></button>" },
        "a-table": { props: ["data"], template: "<div class='published'>{{ data.map(row => row.name).join() }}</div>" }
      }
    }
  });
  await flushPromises();
  return view;
}

describe("级联目录预览", () => {
  it("显示有效通道及缺失映射提示，切换平台时清除之前的提示", async () => {
    previewCascade.mockResolvedValueOnce({ list: [{ name: "园区" }], skipped: 1 }).mockResolvedValueOnce({ list: [] });
    const view = await render();
    expect(previewCascade).toHaveBeenCalledWith(3, true, true, undefined);
    expect(view.get(".published").text()).toBe("园区");
    expect(view.text()).toContain("跳过 1 路缺少设备映射的通道");
    await view.get(".switch").trigger("click");
    await flushPromises();
    expect(previewCascade).toHaveBeenLastCalledWith(7, false, false, undefined);
    expect(view.text()).not.toContain("缺少设备映射");
    expect(view.get(".published").text()).toBe("");
    view.unmount();
  });

  it("显示服务端错误信息，重试成功后恢复列表", async () => {
    previewCascade
      .mockRejectedValueOnce({
        isAxiosError: true,
        message: "Request failed with status code 400",
        response: { data: { message: "请检查平台共享配置" } }
      })
      .mockResolvedValueOnce({ list: [{ name: "入口" }] });
    const view = await render();
    expect(view.text()).toContain("请检查平台共享配置");
    expect(view.text()).not.toContain("status code");
    await view.get(".retry").trigger("click");
    await flushPromises();
    expect(view.get(".published").text()).toBe("入口");
    expect(view.find(".retry").exists()).toBe(false);
    view.unmount();
  });
});
