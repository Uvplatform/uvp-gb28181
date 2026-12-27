import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import dayjs from "dayjs";

const api = vi.hoisted(() => ({
  listRecordingFiles: vi.fn(),
  listRecordingFileDates: vi.fn(),
  issueRecordingAccess: vi.fn(),
  contentURL: vi.fn((id: string, capability: string) => `/content/${id}?cap=${capability}`)
}));
const enqueueDownload = vi.hoisted(() => vi.fn());
const account = vi.hoisted(() => ({ permissions: ["gb28181:recording:download"] as string[] }));

vi.mock("../api", async importOriginal => ({ ...(await importOriginal<typeof import("../api")>()), ...api }));
vi.mock("../recordingDownloadService", () => ({ recordingDownloadCoordinator: { enqueue: enqueueDownload } }));
vi.mock("@/store/modules/user", () => ({ useUserStoreHook: () => ({ account }), registerUserLogoutCleanup: vi.fn() }));

import ChannelBrowseView from "./ChannelBrowseView.vue";

const source = readFileSync(
  resolve(process.cwd(), "src/views/gb28181/cloud-recordings/components/ChannelBrowseView.vue"),
  "utf8"
);

const treeStub = defineComponent({
  name: "ChannelSourceTree",
  emits: ["select", "selectGroup", "favoriteSaved"],
  template:
    "<div><button data-testid='pick-channel' @click=\"$emit('select', { id: 9, name: '东门', alias: '', channelId: '34020000001320000001', deviceId: '34020000001110000001' })\">东门</button></div>"
});

const stubs = {
  ChannelSourceTree: treeStub,

  "a-button": { template: "<button><slot /></button>" }
};

function segment(id: string, startTime: string, availability = "available") {
  return {
    id,
    fileKey: `key-${id}`,
    channelId: "9",
    channelCode: "34020000001320000001",
    channelName: "东门",
    deviceId: "34020000001110000001",
    deviceName: "一号 NVR",
    node: { id: "8", name: "边缘节点 A", state: "online" },
    fileName: `${id}.mp4`,
    startTime,
    endTime: new Date(Date.parse(startTime) + 30 * 60 * 1000).toISOString(),
    timeLen: 1800,
    fileSize: 104857600,
    source: "hook",
    metadataState: "complete",
    availability,
    recordDate: null,
    discoveredAt: null,
    lastSeenAt: null,
    missingAt: null
  };
}

function pageResult(list: unknown[], total = list.length) {
  return { code: 0, message: "", data: { list, total, page: 1, pageSize: 100 } };
}

describe("channel browse view", () => {
  beforeEach(() => {
    api.listRecordingFiles.mockReset();
    api.listRecordingFileDates.mockReset();
    api.listRecordingFileDates.mockResolvedValue({ data: { dates: [] } });
    api.issueRecordingAccess.mockReset();
    api.contentURL.mockClear();
    api.issueRecordingAccess.mockResolvedValue({ data: { capability: "cap-1" } });
    enqueueDownload.mockReset();
    account.permissions = ["gb28181:recording:download"];
  });

  it("asks the user to pick a channel before querying", async () => {
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await flushPromises();

    expect(wrapper.get("[data-testid='channel-browse-hint']").text()).toContain("从左侧设备树选择一路通道");
    expect(api.listRecordingFiles).not.toHaveBeenCalled();
  });

  it("queries by channel primary key and lists segments in chronological order", async () => {
    api.listRecordingFiles.mockResolvedValue(
      pageResult([segment("2", "2026-12-05T10:30:00Z"), segment("1", "2026-12-05T10:00:00Z")])
    );
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    expect(api.listRecordingFiles).toHaveBeenCalledTimes(2);
    const query = api.listRecordingFiles.mock.calls.find(([q]) => q.start)![0];
    expect(api.listRecordingFiles.mock.calls.find(([q]) => !q.start)![0]).toMatchObject({ pageSize: 1, end: query.start });
    expect(dayjs(query.end).format("HH:mm:ss")).toBe("00:00:00");
    expect(query.channelId).toBe("9");
    expect(query.page).toBe(1);
    expect(query.pageSize).toBe(200);
    expect(query.start).toBeTruthy();
    expect(query.end).toBeTruthy();

    // 后端是 start_time DESC，界面上必须反过来（早 → 晚），播完才能顺着接下一段。
    const items = wrapper.findAll("[data-testid^='channel-segment-']");
    expect(items).toHaveLength(2);
    // 段卡显示的是**本地时间**，所以期望值也按本地时区格式化，别写死 UTC 小时数。
    expect(items[0].text()).toContain(dayjs("2026-12-05T10:00:00Z").format("HH:mm:ss"));
    expect(items[1].text()).toContain(dayjs("2026-12-05T10:30:00Z").format("HH:mm:ss"));
  });

  it("issues a one-shot access capability and mounts the video", async () => {
    api.listRecordingFiles.mockResolvedValue(pageResult([segment("1", "2026-12-05T10:00:00Z")]));
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    await wrapper.get("[data-testid='channel-segment-0']").trigger("click");
    await flushPromises();

    expect(api.issueRecordingAccess).toHaveBeenCalledWith("1", "play");
    expect(api.contentURL).toHaveBeenCalledWith("1", "cap-1");
    expect(wrapper.get("[data-testid='channel-browse-video']").attributes("src")).toBe("/content/1?cap=cap-1");
  });

  it("disables segments the node cannot serve", async () => {
    api.listRecordingFiles.mockResolvedValue(
      pageResult([segment("1", "2026-12-05T10:00:00Z", "node_offline"), segment("2", "2026-12-05T10:30:00Z")])
    );
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    const items = wrapper.findAll("[data-testid^='channel-segment-']");
    // 始终按实际开始时间排序，不依赖接口返回的顺序。
    expect(items[1].attributes("disabled")).toBeUndefined();
    expect(items[0].attributes("disabled")).toBeDefined();
    expect(items[0].text()).toContain("节点离线");
  });

  it("chains the next playable segment when one ends", async () => {
    api.listRecordingFiles.mockResolvedValue(
      pageResult([segment("2", "2026-12-05T10:30:00Z"), segment("1", "2026-12-05T10:00:00Z")])
    );
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    await wrapper.get("[data-testid='channel-segment-0']").trigger("click");
    await flushPromises();
    await wrapper.get("[data-testid='channel-browse-video']").trigger("ended");
    await flushPromises();

    expect(api.issueRecordingAccess).toHaveBeenNthCalledWith(2, "2", "play");
  });

  it("可收起通道目录和片段列表，保留时间轴", async () => {
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get('[title="收起通道目录"]').trigger("click");
    await wrapper.get('[title="收起录像片段"]').trigger("click");
    expect(wrapper.get(".channel-browse__tree").attributes("style")).toContain("display: none");
    expect(wrapper.get(".rail").attributes("style")).toContain("display: none");
    expect(wrapper.find(".timeline").exists()).toBe(true);
    wrapper.unmount();
  });
  it("不再对外暴露刷新入口（按通道没有顶部刷新按钮）", () => {
    expect(source).not.toMatch(/defineExpose\(\{\s*refresh/);
  });

  it("只按月查询当前展示月份有录像的日期，并在日期格上打点", async () => {
    const monthStart = dayjs().startOf("month");
    const nextMonthStart = monthStart.add(1, "month");
    api.listRecordingFiles.mockResolvedValue(pageResult([segment("1", "2026-12-05T10:00:00Z")]));
    api.listRecordingFileDates.mockResolvedValue({ data: { dates: [monthStart.format("YYYY-MM-DD")] } });
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });

    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    expect(api.listRecordingFileDates).toHaveBeenCalledTimes(1);
    expect(api.listRecordingFileDates).toHaveBeenCalledWith({
      channelId: "9",
      startDate: monthStart.format("YYYY-MM-DD"),
      endDate: nextMonthStart.format("YYYY-MM-DD")
    });
    expect(wrapper.find('[data-date="' + monthStart.format("YYYY-MM-DD") + '"] .recording-date-dot').exists()).toBe(true);
    expect(wrapper.findAll(".recording-date-dot").filter(n => n.element.parentElement?.tagName === "BUTTON")).toHaveLength(1);
    await wrapper.get('[title="上个月"]').trigger("click");
    await flushPromises();
    expect(api.listRecordingFileDates).toHaveBeenCalledTimes(2);
    expect(api.listRecordingFileDates.mock.calls[1][0]).toEqual({
      channelId: "9",
      startDate: monthStart.subtract(1, "month").format("YYYY-MM-DD"),
      endDate: monthStart.format("YYYY-MM-DD")
    });
  });

  it("段内下载按钮交给云端下载协调器，且不会顺带开始播放", async () => {
    api.listRecordingFiles.mockResolvedValue(pageResult([segment("1", "2026-12-05T10:00:00Z")]));
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    await wrapper.get("[data-testid='channel-download-0']").trigger("click");
    await flushPromises();

    expect(enqueueDownload).toHaveBeenCalledWith({ fileId: "1", fileName: "1.mp4" });
    expect(api.issueRecordingAccess).not.toHaveBeenCalled();
  });

  it("无下载权限或不可访问的段，下载按钮禁用", async () => {
    api.listRecordingFiles.mockResolvedValue(
      pageResult([segment("1", "2026-12-05T10:00:00Z", "node_offline"), segment("2", "2026-12-05T10:30:00Z")])
    );
    account.permissions = [];
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    // 反转后顺序是 [可播(10:30), 节点离线(10:00)]：无权限时两者都禁用
    expect(wrapper.get("[data-testid='channel-download-0']").attributes("disabled")).toBeDefined();
    expect(wrapper.get("[data-testid='channel-download-1']").attributes("disabled")).toBeDefined();
    await wrapper.get("[data-testid='channel-download-0']").trigger("click");
    expect(enqueueDownload).not.toHaveBeenCalled();

    account.permissions = ["gb28181:recording:download"];
    const allowed = mount(ChannelBrowseView, { global: { stubs } });
    await allowed.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();
    expect(allowed.get("[data-testid='channel-download-1']").attributes("disabled")).toBeUndefined();
    expect(allowed.get("[data-testid='channel-download-0']").attributes("disabled")).toBeDefined();
  });

  it("合并跨日片段和后续分页，末页重复 ID 只显示一次", async () => {
    const start = dayjs().startOf("day");
    const prev = segment("0", start.subtract(10, "minute").toISOString());
    const morning = segment("1", start.add(2, "hour").toISOString());
    const afternoon = segment("2", start.add(14, "hour").toISOString());
    api.listRecordingFiles.mockImplementation(async q =>
      !q.start ? pageResult([prev]) : q.page === 1 ? pageResult([afternoon], 101) : pageResult([afternoon, morning], 101)
    );
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();
    expect(wrapper.findAll(".segment-main")).toHaveLength(3);
    expect(wrapper.get(".segment-main").text()).toContain("昨日");
    expect(wrapper.findAll(".track i")).toHaveLength(3);
    await wrapper.get(".jump input").setValue("01:00:00");
    await wrapper.get(".jump input").trigger("blur");
    expect(wrapper.text()).toContain("当前时刻没有录像");
    expect(api.issueRecordingAccess).not.toHaveBeenCalled();
    await wrapper.get(".placeholder button").trigger("click");
    expect(api.issueRecordingAccess).toHaveBeenCalledWith("1", "play");
    wrapper.unmount();
  });

  it("快速切换日期时忽略旧请求，过期的播放凭据不能覆盖当前片段", async () => {
    const start = dayjs().startOf("day");
    let finish!: (value: ReturnType<typeof pageResult>) => void;
    const late = new Promise<ReturnType<typeof pageResult>>(resolve => {
      finish = resolve;
    });
    const old = segment("old", start.toISOString());
    const yesterday = start.subtract(1, "day");
    const a = segment("a", yesterday.toISOString()),
      b = segment("b", yesterday.add(2, "hour").toISOString());
    api.listRecordingFiles.mockImplementation(async q =>
      !q.start ? pageResult([]) : q.start === start.toISOString() ? late : pageResult([b, a])
    );
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await wrapper.get("[title='前一天']").trigger("click");
    finish(pageResult([old]));
    await flushPromises();
    expect(wrapper.findAll(".segment-main")).toHaveLength(2);
    let resolveAccess!: (value: unknown) => void;
    api.issueRecordingAccess.mockImplementationOnce(
      () =>
        new Promise(resolve => {
          resolveAccess = resolve;
        })
    );
    await wrapper.get("[data-testid='channel-segment-0']").trigger("click");
    await wrapper.get("[data-testid='channel-segment-1']").trigger("click");
    resolveAccess({ data: { capability: "obsolete" } });
    await flushPromises();
    expect(api.contentURL).toHaveBeenCalledTimes(1);
    expect(api.contentURL).toHaveBeenCalledWith("b", "cap-1");
    wrapper.unmount();
  });
  it("关闭连续播放后片段结束不申请下一段", async () => {
    const t = dayjs().startOf("day");
    api.listRecordingFiles.mockResolvedValue(
      pageResult([segment("1", t.toISOString()), segment("2", t.add(1, "hour").toISOString())])
    );
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();
    await wrapper.get("[role='switch']").setValue(false);
    await wrapper.get("[data-testid='channel-segment-0']").trigger("click");
    await flushPromises();
    await wrapper.get("video").trigger("ended");
    await flushPromises();
    expect(api.issueRecordingAccess).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });
  it("surfaces query failures instead of an empty list", async () => {
    api.listRecordingFiles.mockRejectedValue({ response: { status: 503 } });
    const wrapper = mount(ChannelBrowseView, { global: { stubs } });
    await wrapper.get("[data-testid='pick-channel']").trigger("click");
    await flushPromises();

    expect(wrapper.get("[data-testid='channel-browse-error']").text()).toContain("录像节点暂不可用");
  });
});
