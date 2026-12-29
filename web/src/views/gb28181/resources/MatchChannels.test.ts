import { mount, flushPromises } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import MatchChannels from "./MatchChannels.vue";
import type { Folder } from "./directory";
const { listChannels, readTree, saveTree } = vi.hoisted(() => ({
  listChannels: vi.fn(),
  readTree: vi.fn(),
  saveTree: vi.fn()
}));
vi.mock("../device-mgmt/api", () => ({ listChannels }));
vi.mock("./directory", () => ({ readTree, saveTree }));
const district: Folder = { id: 1, name: "历下区", kind: "civil", code: "370102", devices: 0, channels: 0, parentId: 0 };
const tree = {
  nodes: [district, { ...district, id: 2, readOnly: true }],
  deviceKeys: { north: 10 },
  links: [
    { targetKind: "device", nodeId: 1, targetId: 10 },
    { targetKind: "channel", nodeId: 1, targetId: 2 },
    { targetKind: "channel", nodeId: 2, targetId: 3 }
  ]
};
function channel(id: number, deviceId = "south") {
  return { id, deviceId, channelId: "3701020000132" + String(id).padStart(7, "0"), name: "球机 " + id };
}
const page = (list: unknown[], total = list.length) => ({ code: 0, data: { list, total } });
const render = () =>
  mount(MatchChannels, {
    props: { folders: [district] },
    global: {
      stubs: {
        "a-modal": { template: "<div><slot/><button @click=\"$emit('before-ok')\">关联</button></div>" },
        "a-spin": true,
        "a-alert": { template: "<div><slot/></div>" },
        "a-link": { template: "<a><slot/></a>" }
      }
    }
  });
beforeEach(() => {
  vi.resetAllMocks();
  readTree.mockResolvedValue(tree);
  saveTree.mockImplementation(({ targets }) => Promise.resolve({ assigned: targets.length }));
});
describe("按区县自动关联通道", () => {
  it("只匹配可维护的有效编号，确认前再次跳过已分配项，外部只读目录不会阻止本地归类", async () => {
    listChannels.mockResolvedValue(
      page([
        channel(1, "north"),
        channel(2),
        channel(3),
        channel(3),
        channel(4),
        { ...channel(5), sharedOnly: true },
        { ...channel(6), channelId: "370102" },
        { ...channel(7), channelId: "37010300001320000007" }
      ])
    );
    const view = render();
    await flushPromises();
    expect(view.text()).toContain("匹配到 2 路通道");
    readTree.mockResolvedValue({ ...tree, links: [...tree.links, { targetKind: "channel", nodeId: 1, targetId: 4 }] });
    await view.get("button").trigger("click");
    await flushPromises();
    expect(saveTree).toHaveBeenCalledExactlyOnceWith({
      action: "match",
      kind: "civil",
      id: 1,
      targetKind: "channel",
      targets: [3]
    });
    expect(view.emitted("done")).toEqual([[1]]);
    view.unmount();
  });
  it("翻页时只渲染可视行，提交时每批不超过 500 路", async () => {
    listChannels.mockImplementation(({ page: p }) =>
      page(
        Array.from({ length: p === 6 ? 1 : 100 }, (_, i) => channel(100 * p + i)),
        501
      )
    );
    const view = render();
    await flushPromises();
    expect(view.text()).toContain("匹配到 501 路通道");
    expect(listChannels).toHaveBeenCalledTimes(6);
    expect(view.findAll(".match-row").length).toBeLessThan(50);
    await view.get("button").trigger("click");
    await flushPromises();
    expect(saveTree.mock.calls.map(([change]) => change.targets.length)).toEqual([500, 1]);
    expect(view.emitted("done")).toEqual([[501]]);
    view.unmount();
  });
  it("关闭后不会继续读取下一页或提交分配", async () => {
    let release!: (result: ReturnType<typeof page>) => void;
    listChannels.mockReturnValueOnce(
      new Promise(resolve => {
        release = resolve;
      })
    );
    const view = render();
    await flushPromises();
    expect(listChannels).toHaveBeenCalledTimes(1);
    view.unmount();
    release(page([channel(10)], 101));
    await flushPromises();
    expect(listChannels).toHaveBeenCalledTimes(1);
    expect(saveTree).not.toHaveBeenCalled();
  });
  it("分页中断时不提交不完整的结果，重试只使用新结果", async () => {
    listChannels
      .mockResolvedValueOnce(page([channel(15)], 101))
      .mockRejectedValueOnce(Error("offline"))
      .mockResolvedValueOnce(page([channel(16)]));
    const view = render();
    await flushPromises();
    expect(view.text()).toContain("无法读取待关联通道");
    expect(view.text()).not.toContain("匹配到");
    await view.get("a").trigger("click");
    await flushPromises();
    await view.get("button").trigger("click");
    await flushPromises();
    expect(saveTree.mock.calls[0][0].targets).toEqual([16]);
    view.unmount();
  });
});
