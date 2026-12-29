import { mount, flushPromises, type VueWrapper } from "@vue/test-utils";
import { beforeEach, afterEach, describe, it, expect, vi } from "vitest";
import type { CascadeBusinessGroup } from "@/api/gb28181";
import { changeStructure, mappingError, publicationFrom, structureLabel } from "./publication";
import BusinessGroupManager from "./BusinessGroupManager.vue";
import ResourceTree from "../resources/ResourceTree.vue";
import { Checkbox } from "@arco-design/web-vue";

const api = vi.hoisted(() => ({
  getCascadeBusinessGroup: vi.fn(),
  getCascadePlatform: vi.fn(),
  previewCascadeDraft: vi.fn(),
  replaceCascadeBusinessGroup: vi.fn(),
  pushCascadeCatalog: vi.fn()
}));
const sources = vi.hoisted(() => ({ read: vi.fn(), listChannels: vi.fn(), getDevice: vi.fn() }));
vi.mock("@/api/gb28181", () => api);
vi.mock("../device-mgmt/api", () => sources);
vi.mock("@/utils/http", () => ({ http: { request: sources.read } }));
vi.mock("../useDeviceStatusDict", () => ({ useDeviceStatusLabel: () => () => "在线" }));
let w: VueWrapper;
const nodes = [
  { id: 1, parentId: 0, kind: "civil", code: "370103", name: "市中区" },
  { id: 2, parentId: 1, kind: "civil", code: "370103002", name: "大观园街道" },
  { id: 3, parentId: 1, kind: "civil", code: "370103004", name: "四里村街道" },
  { id: 4, parentId: 0, kind: "group", code: "37010000002150000001", name: "巡防组" },
  { id: 5, parentId: 0, kind: "area", code: "5", name: "自定义目录" },
  { id: 6, parentId: 0, kind: "department", code: "6", name: "部门目录" }
].map(n => ({ ...n, devices: 1, channels: 1 }));
const platform = {
  id: 7,
  enabled: true,
  configRevision: 8,
  publishCivil: true,
  publishGroup: false,
  localDeviceId: "37010000002000000001",
  effectiveVersion: "2022"
};
const channel = { id: 1, deviceId: "37010200001110000001", channelId: "37010200001320000011", name: "东门", status: 1 };

async function render(overrides: Partial<CascadeBusinessGroup> = {}, canManage = true) {
  const stored: CascadeBusinessGroup = {
    platformId: 7,
    revision: 3,
    configRevision: 8,
    publishCivil: true,
    publishGroup: false,
    directoryOptions: { streetMode: "standard", groupSource: "resource" },
    nodes: [],
    bindings: [],
    channels: [],
    ...overrides
  };
  api.getCascadePlatform.mockResolvedValue(platform);
  api.getCascadeBusinessGroup.mockResolvedValue(stored);
  api.replaceCascadeBusinessGroup.mockImplementation(async (_, request) => ({
    ...stored,
    ...request,
    revision: 4,
    configRevision: 9
  }));
  api.previewCascadeDraft.mockResolvedValue({
    list: [
      {
        channelId: 1,
        publishedId: channel.channelId,
        name: "东门",
        civil: "市中区 / 大观园街道",
        civilPath: [
          { name: "市中区", code: "370103" },
          { name: "大观园街道", code: "370103002" }
        ]
      }
    ]
  });
  sources.read.mockResolvedValue({ code: 0, data: { nodes, links: [] } });
  sources.listChannels.mockResolvedValue({ code: 0, data: { list: [channel], total: 1 } });
  w = mount(BusinessGroupManager, {
    props: {
      visible: true,
      platformId: 7,
      platformName: "上级A",
      canManage,
      canWrite: true,
      localDeviceId: platform.localDeviceId
    },
    global: {
      stubs: {
        "a-modal": { template: "<div class='settings-dialog'><slot/><slot name='footer'/></div>" },
        "a-spin": { template: "<div><slot/></div>" },
        "a-button": { props: ["disabled"], template: "<button :disabled='disabled'><slot/></button>" },
        "a-alert": { template: "<div><slot/></div>" },
        "a-link": { template: "<a><slot/></a>" },
        "a-tooltip": { template: "<span><slot/></span>" },
        "a-tree": true,
        "a-empty": true,
        "a-table": true,
        "a-tag": { template: "<span><slot/></span>" }
      }
    }
  });
  await flushPromises();
}
async function click(selector: string) {
  await w.get(selector).trigger("click");
  await flushPromises();
}
beforeEach(() => vi.clearAllMocks());
afterEach(() => {
  w?.unmount();
  document.body.innerHTML = "";
});
describe("发布结构与街道", () => {
  it("only browses civil and business trees and keeps scope independent of publication", async () => {
    await render();
    expect(w.findAll(".cascade-views button").map(el => el.text())).toEqual(["行政区划", "业务分组"]);
    const tree = w.getComponent(ResourceTree);
    expect(tree.props("nodes").map(n => n.kind)).toEqual(["civil", "civil", "civil"]);
    tree.vm.$emit("pick", 2);
    await flushPromises();
    expect(sources.listChannels).toHaveBeenCalledWith(
      expect.objectContaining({ directoryKey: "civil:node:2", directoryView: "civil", page: 1 })
    );
    await w.findAll(".cascade-views button")[1].trigger("click");
    await flushPromises();
    expect(tree.props("nodes").map(n => n.kind)).toEqual(["group"]);
    expect(w.get('[data-mode="civil"]').attributes("aria-pressed")).toBe("true");
    expect(w.find('[data-testid="change-summary"]').exists()).toBe(false);
    expect(sources.listChannels.mock.calls.at(-1)![0]).not.toHaveProperty("directoryKey");
  });
  it("previews selected channels under a local directory without creating a private root or saving", async () => {
    await render();
    const checkbox = w.findAllComponents(Checkbox).find(el => el.attributes("data-action") === "pick-page")!;
    checkbox.vm.$emit("change", true);
    await flushPromises();
    await click('[data-mode="both"]');
    expect(w.find(".business-group-tree-panel").exists()).toBe(false);
    await click('[data-action="publication-settings"]');
    await click('[data-street="uvp"]');
    expect(w.text()).toContain("9 位街道码");
    await click('[data-action="apply-settings"]');
    await click('[data-action="upstream-preview"]');
    const expected = expect.objectContaining({
      publishCivil: true,
      publishGroup: true,
      expectedConfigRevision: 8,
      expectedProjectionRevision: 3,
      directoryOptions: expect.objectContaining({ streetMode: "uvp", groupSource: "resource" }),
      nodes: [],
      bindings: [],
      resourceChanges: expect.objectContaining({ shareChannelIds: [1] })
    });
    expect(api.previewCascadeDraft).toHaveBeenCalledWith(7, expected);
    expect(api.replaceCascadeBusinessGroup).not.toHaveBeenCalled();
    expect(api.pushCascadeCatalog).not.toHaveBeenCalled();
    await w.get(".settings-dialog button:last-child").trigger("click");
    await click('[data-action="save"]');
    expect(api.replaceCascadeBusinessGroup).toHaveBeenCalledWith(7, expected);
  });
  it("can leave a partial mapping and publish a standard directory without persisting the bad entry", async () => {
    await render();
    await click('[data-action="publication-settings"]');
    await click('[data-street="mapping"]');
    await w.get(".mapping-row input").setValue("3701");
    expect(w.get('[data-action="apply-settings"]').attributes()).toHaveProperty("disabled");
    await click('[data-street="standard"]');
    expect(w.get('[data-action="apply-settings"]').attributes()).not.toHaveProperty("disabled");
    await click('[data-action="apply-settings"]');
    await click('[data-action="upstream-preview"]');
    expect(api.previewCascadeDraft).toHaveBeenCalledWith(
      7,
      expect.objectContaining({
        directoryOptions: expect.objectContaining({ streetMode: "standard", streetMappings: {} })
      })
    );
  });
  it("validates mappings, keeps unmapped streets and discards changes on cancel", async () => {
    await render();
    await click('[data-action="publication-settings"]');
    await click('[data-street="mapping"]');
    const inputs = w.findAll(".mapping-row input");
    expect(inputs).toHaveLength(2);
    // A pasted 9-digit street must not silently turn into a valid 8-digit unit.
    await inputs[0].setValue("370103012");
    expect((inputs[0].element as HTMLInputElement).value).toBe("370103012");
    expect(w.get('[data-action="apply-settings"]').attributes()).toHaveProperty("disabled");
    await inputs[0].setValue("37010301");
    await inputs[1].setValue("37010301");
    expect(w.text()).toContain("不能重复使用");
    expect(w.get('[data-action="apply-settings"]').attributes()).toHaveProperty("disabled");
    await inputs[1].setValue("");
    await click('[data-action="apply-settings"]');
    await click('[data-action="publication-settings"]');
    await click('[data-street="business"]');
    expect(w.get('.settings-dialog [data-mode="both"]').attributes("aria-pressed")).toBe("true");
    await w
      .findAll(".settings-dialog button")
      .find(b => b.text() === "取消")!
      .trigger("click");
    await click('[data-action="save"]');
    expect(api.replaceCascadeBusinessGroup).toHaveBeenCalledWith(
      7,
      expect.objectContaining({
        publishGroup: false,
        directoryOptions: { streetMode: "mapping", groupSource: "resource", streetMappings: { "370103002": "37010301" } }
      })
    );
  });
  it("leaves the existing private tree and bindings intact when switching to local", async () => {
    const root = { code: "37010300002150000001", kind: "group" as const, parentCode: "", name: "专属", sort: 0 };
    const sub = { ...root, code: "37010300002160000001", kind: "organization" as const, parentCode: root.code, name: "所属组织" };
    const bindings = [{ sourceChannelId: 1, nodeCode: sub.code }];
    const channels = [
      {
        sourceChannelId: 1,
        sourceDeviceId: 1,
        publishedChannelId: channel.channelId,
        name: "东门",
        parentOverride: "",
        ptzAllowed: false,
        active: true
      }
    ];
    await render({
      publishGroup: true,
      nodes: [root, sub],
      bindings,
      channels,
      directoryOptions: { streetMode: "standard", groupSource: "privateFirst" }
    });
    await click('[data-action="edit-private"]');
    expect(w.find(".business-group-tree-panel").exists()).toBe(true);
    await click('[data-action="back-to-shares"]');
    expect(w.find('[data-testid="change-summary"]').exists()).toBe(false);
    await click('[data-action="publication-settings"]');
    await click('[data-source="resource"]');
    await click('[data-action="apply-settings"]');
    await click('[data-action="save"]');
    expect(api.replaceCascadeBusinessGroup).toHaveBeenCalledWith(
      7,
      expect.objectContaining({
        nodes: [root, sub],
        bindings,
        directoryOptions: expect.objectContaining({ groupSource: "resource" })
      })
    );
  });
  it("keeps settings read-only without platform management rights", async () => {
    await render({}, false);
    expect(w.get('[data-mode="both"]').attributes()).toHaveProperty("disabled");
    await click('[data-action="publication-settings"]');
    expect(w.get('[data-street="uvp"]').attributes()).toHaveProperty("disabled");
    expect(w.find('[data-action="apply-settings"]').exists()).toBe(false);
  });
  it("rejects wrong district, short, reserved and duplicate units and resets dependent modes", () => {
    for (const unit of ["3701030", "37010401", "37010300", "37010301"]) {
      expect(mappingError({ "370103001": unit }, new Set(["37010301"]))).not.toBe("");
    }
    expect(mappingError({ "370103001": "37010303" }, new Set())).toBe("");
    const state = publicationFrom();
    state.directoryOptions.streetMode = "business";
    const result = changeStructure(state, "civil");
    expect(result.directoryOptions.streetMode).toBe("standard");
    expect(structureLabel(result)).toBe("行政区划");
  });
});
