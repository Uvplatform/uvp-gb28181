import { Checkbox, Message } from "@arco-design/web-vue";
import { mount, flushPromises } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AssignResources from "./AssignResources.vue";
import { indexDirectory, type Asset, type Folder } from "./directory";

const { request, listDevices, listChannels } = vi.hoisted(() => ({
  request: vi.fn(),
  listDevices: vi.fn(),
  listChannels: vi.fn()
}));
vi.mock("@/api/utils", () => ({ baseUrlApi: (path: string) => path }));
vi.mock("@/utils/http", () => ({ http: { request } }));
vi.mock("../device-mgmt/api", () => ({ listDevices, listChannels }));

const node: Folder = { id: 8, parentId: 0, kind: "area", name: "园区", code: "", devices: 1, channels: 1 };
const device = (id: number, sharedOnly = false) =>
  ({
    id,
    name: "设备" + id,
    deviceId: "NVR" + id,
    deviceType: "nvr",
    status: 1,
    channelCount: 4,
    ownerDeptId: 17,
    sharedOnly
  }) as Asset;
const result = (list: Asset[]) => ({ code: 0, data: { total: 13, list } });

async function render(items: Asset[] = []) {
  const wrapper = mount(AssignResources, {
    props: {
      kind: "area",
      node,
      nodes: [node],
      type: "device",
      items,
      index: indexDirectory(
        {
          home: 1,
          nodes: [node],
          links: [{ nodeId: node.id, targetKind: "device", targetId: 2 }]
        },
        [{ ...node, id: 17, kind: "department", name: "安保部" }]
      )
    },
    global: {
      components: { "a-checkbox": Checkbox },
      stubs: {
        "a-checkbox": false,
        "a-select": {
          props: ["modelValue"],
          template: `<select :value="modelValue" @change="$emit('update:modelValue', $event.target.value)"><slot/></select>`
        },
        "a-option": { template: "<option><slot/></option>" },
        "a-modal": { template: "<section role='dialog'><slot/><slot name='footer'/></section>" },
        "a-tree-select": { template: "<button class='target' @click=\"$emit('update:modelValue', 8)\">目标目录</button>" },
        "a-alert": { template: "<div><slot/></div>" },
        "a-spin": { template: "<div><slot/></div>" },
        "a-link": { template: "<button><slot/></button>" },
        "a-empty": true,
        "a-pagination": {
          props: ["current"],
          template: "<button class='page' @click=\"$emit('change', current === 1 ? 2 : 1)\">切页</button>"
        }
      }
    }
  });
  await flushPromises();
  return wrapper;
}

beforeEach(() => {
  vi.spyOn(Message, "success").mockImplementation(vi.fn());
  listDevices.mockImplementation(({ page }) =>
    Promise.resolve(result(page === 1 ? [device(1), device(2), device(3, true)] : [device(11)]))
  );
  listChannels.mockResolvedValue(result([{ ...device(1), channelId: "CH1" } as Asset]));
  request.mockResolvedValue({ code: 0, data: { assigned: 2 } });
});

describe("分配资源对话框", () => {
  it("按当前目录类型筛选，回到第一页并保留跨页勾选，设备和通道分别查询", async () => {
    const view = await render();
    const filter = view.get('[aria-label="分配状态"]');
    expect(filter.text()).toBe("全部分配状态已分配未分配");
    expect(listDevices.mock.lastCall?.[0]).not.toHaveProperty("directoryKey");
    await view.get(".page").trigger("click");
    await flushPromises();
    await view.get(".candidate input").setValue(true);
    await filter.setValue("unassigned");
    await flushPromises();
    expect(listDevices.mock.lastCall?.[0]).toMatchObject({ page: 1, directoryView: "area", directoryKey: "area:unassigned:0" });
    expect(view.text()).toContain("已选 1 台设备");
    await filter.setValue("assigned");
    await flushPromises();
    expect(listDevices.mock.lastCall?.[0]).toMatchObject({ page: 1, directoryKey: "area:assigned:0" });
    await view.get('[data-asset-kind="channel"]').trigger("click");
    await flushPromises();
    expect(listChannels.mock.lastCall?.[0]).toMatchObject({ page: 1, directoryView: "area", directoryKey: "area:assigned:0" });
    expect(view.text()).toContain("已选 0 路通道");
    await filter.setValue("all");
    await flushPromises();
    expect(listChannels.mock.lastCall?.[0]).not.toHaveProperty("directoryKey");
    expect(listChannels.mock.lastCall?.[0]).not.toHaveProperty("directoryView");
    view.unmount();
  });
  it("设备与通道显示各自的归属信息，从新增字段点击也能勾选", async () => {
    listChannels.mockResolvedValueOnce(
      result([{ ...device(1), channelId: "CH1", deviceName: "录像机", deviceAlias: "南门 NVR", status: 0 } as Asset])
    );
    const view = await render();
    const [row, assigned, shared] = view.findAll(".candidate");
    expect(row.get(".asset span").text()).toBe("设备1");
    expect(row.get(".asset small").text()).toBe("NVR1");
    expect(row.find(".asset svg").exists()).toBe(false);
    expect(row.get(".resource-status").text()).toBe("在线");
    expect(row.get(".relation").text()).toBe("4");
    expect(row.get(".department").text()).toBe("安保部");
    expect(row.get(".placement").text()).toBe("未分配");
    expect(assigned.get(".placement").text()).toBe("园区");
    expect(shared.get(".department").text()).toBe("—");
    expect(shared.get(".placement").text()).toBe("共享资源 · 只读");
    await row.get(".department").trigger("click");
    expect(row.get<HTMLInputElement>("input").element.checked).toBe(true);
    await view.get('[data-asset-kind="channel"]').trigger("click");
    await flushPromises();
    expect(view.get(".candidate .asset small").text()).toBe("CH1");
    expect(view.find(".candidate .asset svg").exists()).toBe(false);
    expect(view.get(".selection-info .relation").text()).toBe("所属设备");
    expect(view.get(".candidate .relation").text()).toBe("南门 NVR");
    expect(view.get(".candidate .resource-status").text()).toBe("离线");
    expect(view.get<HTMLInputElement>(".candidate input").element.checked).toBe(false);
    view.unmount();
  });
  it("同页勾选与取消即时回显，全选排除只读项，跨页保留并仅提交需要变更的设备", async () => {
    const view = await render();
    expect(view.get('[role="dialog"]').attributes("modal-class")).toContain("uvp-system-dialog");
    const row = (id: number) => view.get('.candidate[aria-label="设备' + id + '"]');
    const check = (id: number) => row(id).get<HTMLInputElement>("input");
    const all = () => view.get<HTMLInputElement>(".selection-info input");
    expect(check(1).element.checked).toBe(false);
    expect(check(3).element.disabled).toBe(true);
    await check(1).setValue(true);
    expect(row(1).classes()).toContain("arco-checkbox-checked");
    expect(view.text()).toContain("已选 1 台设备");
    expect(view.get(".selection-info label").classes()).toContain("arco-checkbox-indeterminate");
    await check(1).setValue(false);
    expect(row(1).classes()).not.toContain("arco-checkbox-checked");
    await all().setValue(true);
    expect(check(1).element.checked).toBe(true);
    expect(check(2).element.checked).toBe(true);
    expect(check(3).element.checked).toBe(false);
    await view.get(".page").trigger("click");
    await flushPromises();
    expect(all().element.checked).toBe(false);
    await check(11).setValue(true);
    await view.get(".page").trigger("click");
    await flushPromises();
    expect(check(1).element.checked).toBe(true);
    expect(all().element.checked).toBe(true);
    expect(view.text()).toContain("已选 3 台设备");
    expect(view.text()).toContain("变更 2 项，跳过 1 项");
    await view.get(".actions button:last-child").trigger("click");
    await flushPromises();
    expect(request).toHaveBeenCalledExactlyOnceWith(
      "post",
      "gb28181/device-mgmt/resources",
      expect.objectContaining({
        data: { action: "assign", kind: "area", id: 8, targetKind: "device", targets: [1, 11] }
      }),
      expect.anything()
    );
    expect(view.emitted("done")).toEqual([[8]]);
    view.unmount();
  });
  it("清空后取消所有勾选，切换至同 ID 通道时不会复用设备的勾选状态", async () => {
    const view = await render();
    await view.get<HTMLInputElement>(".selection-info input").setValue(true);
    await view.get(".selection-info button").trigger("click");
    expect(view.findAll(".candidate.arco-checkbox-checked")).toHaveLength(0);
    await view.get(".candidate input").setValue(true);
    await view.get('[data-asset-kind="channel"]').trigger("click");
    await flushPromises();
    expect(view.text()).toContain("已选 0 路通道");
    expect(view.get(".candidate input").element).toHaveProperty("checked", false);
    expect(view.get(".actions button:last-child").attributes("disabled")).toBeDefined();
    await view.get(".candidate input").setValue(true);
    await view.get(".actions button:last-child").trigger("click");
    await flushPromises();
    expect(request.mock.calls[0][2].data).toMatchObject({ targetKind: "channel", targets: [1] });
    view.unmount();
  });
  it("从操作列移动时只展示指定设备，选好目录才允许提交", async () => {
    const view = await render([device(12)]);
    expect(view.find('[aria-label="分配状态"]').exists()).toBe(false);
    expect(listDevices).not.toHaveBeenCalled();
    expect(view.find(".candidate input").exists()).toBe(false);
    expect(view.get(".actions button:last-child").attributes("disabled")).toBeDefined();
    await view.get(".target").trigger("click");
    await view.get(".actions button:last-child").trigger("click");
    await flushPromises();
    expect(request.mock.calls[0][2].data).toMatchObject({ id: 8, targets: [12] });
    view.unmount();
  });
});
