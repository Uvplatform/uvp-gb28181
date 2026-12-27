import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import Arco from "@arco-design/web-vue";
import { afterEach, describe, expect, it, vi } from "vitest";
import StorageCenter from "./StorageCenter.vue";
import { bindPlans, emptyOverview, saveStorage } from "./api";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/http", () => ({ http: { request } }));
vi.mock("vue-router", () => ({
  useRouter: () => ({ push: vi.fn() }),
  useRoute: () => ({ query: {}, path: "/storage-center/policies" })
}));
enableAutoUnmount(afterEach);

function mountPage(page: string) {
  return mount(StorageCenter, {
    props: { page },
    global: { plugins: [Arco], stubs: { StorageEditor: true, OverviewCharts: true, "a-drawer": true } }
  });
}

describe("存储管理", () => {
  it("策略查询面板与台账分离，支持回车查询和重置", async () => {
    const data = emptyOverview();
    data.policies.push(
      { id: 7, name: "重点区域", mode: 3, local: 0, remote: 4, ld: 3, rd: 30, delay: 1 },
      { id: 8, name: "园区", mode: 0, local: 0, remote: 0, ld: 5, rd: 0, delay: 0 }
    );
    data.plans.push({ id: 9, name: "全天", policy: 7, slice: 5 });
    request.mockResolvedValue({ data });
    const wrapper = mountPage("policies");
    await flushPromises();
    expect(wrapper.find("h1").exists()).toBe(false);
    const panel = wrapper.get(".uvp-search-panel");
    expect(panel.find(".uvp-data-table").exists()).toBe(false);
    expect(panel.get(".uvp-create-btn").text()).toContain("新建策略");
    expect(wrapper.findAll(".uvp-data-table tbody tr")).toHaveLength(2);
    await panel.get("input").setValue("重点");
    expect(wrapper.findAll("tbody tr")).toHaveLength(2);
    await panel.get("input").trigger("keydown", { key: "Enter" });
    await flushPromises();
    expect(wrapper.findAll("tbody tr")).toHaveLength(1);
    expect(wrapper.get("tbody").text()).toContain("1 天后迁移");
    expect(wrapper.get("tbody").text()).toContain("1 个");
    await panel.get(".uvp-btn-neutral").trigger("click");
    await flushPromises();
    expect(wrapper.findAll("tbody tr")).toHaveLength(2);
  });

  it.each(["overview", "pools", "jobs", "alerts"])("%s 使用公共表格和操作列", async page => {
    request.mockImplementation(async (_m, path) => ({ data: path.endsWith("/jobs") ? { rows: [], total: 0 } : emptyOverview() }));
    const wrapper = mountPage(page);
    await flushPromises();
    expect(wrapper.find(".uvp-search-panel").exists()).toBe(page !== "overview");
    expect(wrapper.get(".uvp-data-table").text()).toContain("操作");
    expect(wrapper.find(".uvp-pagination-bar").exists()).toBe(page !== "overview");
    expect(wrapper.find(".uvp-create-btn").exists()).toBe(["overview", "pools"].includes(page));
  });

  it("告警合并容量和迁移异常，跨页不跳过任务", async () => {
    const data = emptyOverview();
    data.pools.push({
      id: 3,
      name: "磁盘 A",
      type: 0,
      limit: 80,
      cap: 1,
      used: 9e11,
      acknowledged: 0,
      address: "",
      path: "/data",
      region: "",
      endpoint: "",
      bucket: ""
    });
    request.mockImplementation(async (_m, path, { params } = {}) => {
      if (!path.endsWith("/jobs")) return { data };
      return {
        data: {
          total: 12,
          rows: Array.from({ length: 12 }, (_, i) => ({ id: String(i + 1), state: "failed", channel: "通道-" + (i + 1) })).slice(
            params.offset,
            params.offset + params.pageSize
          )
        }
      };
    });
    const wrapper = mountPage("alerts");
    await flushPromises();
    expect(wrapper.findAll("tbody tr")).toHaveLength(10);
    expect(wrapper.get("tbody").text()).toContain("磁盘 A");
    await wrapper
      .findAll(".arco-pagination-item")
      .find(node => node.text() === "2")!
      .trigger("click");
    await flushPromises();
    expect(request).toHaveBeenLastCalledWith("get", expect.stringMatching(/storage\/jobs$/), {
      params: expect.objectContaining({ state: "failed", offset: 9, pageSize: 10 })
    });
    expect(wrapper.findAll("tbody tr")).toHaveLength(3);
    expect(wrapper.get("tbody").text()).toContain("通道-10");
    expect(wrapper.get("tbody").text()).not.toContain("磁盘 A");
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
