import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import StorageCenter from "./StorageCenter.vue";
import { bindPlans, emptyOverview, saveStorage } from "./api";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/http", () => ({ http: { request } }));
vi.mock("vue-router", () => ({
  useRouter: () => ({ push: vi.fn() }),
  useRoute: () => ({ query: {}, path: "/storage-center/policies" })
}));
vi.mock("@arco-design/web-vue", () => ({ Message: { success: vi.fn() }, Modal: { confirm: vi.fn() } }));

describe("存储管理", () => {
  it("策略列表直接显示工具栏，在同一行搜索和新建策略", async () => {
    const data = emptyOverview();
    data.policies.push(
      { id: 7, name: "重点区域", mode: 3, local: 0, remote: 4, ld: 3, rd: 30, delay: 1 },
      { id: 8, name: "园区", mode: 0, local: 0, remote: 0, ld: 5, rd: 0, delay: 0 }
    );
    data.plans.push({ id: 9, name: "全天", policy: 7, slice: 5 });
    request.mockResolvedValueOnce({ data });
    const wrapper = mount(StorageCenter, {
      props: { page: "policies" },
      global: {
        stubs: {
          "a-input": { template: "<input @input=\"$emit('update:modelValue', $event.target.value)\" />" },
          "a-button": { template: "<button><slot /></button>" },
          "a-link": { template: "<a><slot /></a>" },
          "a-tag": { template: "<span><slot /></span>" },
          "a-select": true,
          "a-option": true,
          "a-alert": true,
          "a-drawer": true,
          "a-empty": true,
          "a-pagination": true,
          "a-space": true,
          StorageEditor: true
        }
      }
    });
    try {
      await flushPromises();
      expect(wrapper.find("h1").exists()).toBe(false);
      expect(wrapper.get(".tools").text()).toContain("新建策略");
      expect(wrapper.findAll("tbody tr")).toHaveLength(2);
      await wrapper.get(".tools input").setValue("重点");
      expect(wrapper.findAll("tbody tr")).toHaveLength(1);
      expect(wrapper.get("tbody").text()).toContain("1 天后迁移");
      expect(wrapper.get("tbody").text()).toContain("1 个");
    } finally {
      wrapper.unmount();
    }
  });

  it("关联策略保留录像切片时长", async () => {
    request.mockResolvedValueOnce({ data: null });
    await bindPlans([{ id: 5, policy: 7, slice: 15, name: "园区" }]);
    expect(request).toHaveBeenLastCalledWith(
      "post",
      expect.stringMatching(/\/storage\/bindings$/),
      expect.objectContaining({ data: [{ planId: 5, policyId: 7, sliceMinutes: 15 }] }),
      { sensitive: true }
    );
  });

  it.each(["test", "pools"])("凭据请求 %s 开启敏感信息保护", async key => {
    request.mockResolvedValueOnce({ data: { id: 2 } });
    await saveStorage(key, { secret: "fixture" });
    expect(request).toHaveBeenLastCalledWith("post", expect.any(String), expect.any(Object), { sensitive: true });
  });
});
