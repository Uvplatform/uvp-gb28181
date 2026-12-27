import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";

vi.mock("@/views/gb28181/zlm/workbench/components/MediaVChart.vue", () => ({
  default: {
    props: ["spec", "status", "summary", "asOf"],
    template: `<div class="chart-stub" :data-status="status" :data-as-of="asOf || ''">{{ summary }}</div>`
  }
}));

import DashboardDrilldownDialog from "./DashboardDrilldownDialog.vue";

const AModal = {
  props: ["visible", "title", "modalClass"],
  emits: ["cancel"],
  template: `<section v-if="visible" class="modal-stub" :data-modal-class="modalClass"><h2>{{ title }}</h2><slot /></section>`
};
const APagination = {
  props: {
    current: Number,
    pageSize: Number,
    total: Number,
    showTotal: Boolean,
    showPageSize: Boolean,
    pageSizeOptions: Array
  },
  emits: ["change", "pageSizeChange"],
  template: `<div class="pagination-wrap"><button class="pagination-stub" @click="$emit('change', current + 1)">{{ current }}/{{ total }}</button><button class="page-size-stub" :data-page-size="pageSize" :data-show-page-size="String(!!showPageSize)" :data-options="(pageSizeOptions || []).join(',')" @click="$emit('pageSizeChange', 20)">每页条数</button></div>`
};
const AEmpty = {
  props: ["description"],
  template: `<div class="empty-stub"><i class="empty-icon" />{{ description }}</div>`
};
const result = {
  status: "partial" as const,
  asOf: "2026-09-04T10:00:00+08:00",
  scope: { type: "platform" as const },
  coverage: "partial" as const,
  data: {
    range: "24h" as const,
    from: "",
    to: "",
    bucketSeconds: 300,
    timezone: "Asia/Shanghai",
    status: "partial" as const,
    coverage: "partial" as const,
    points: [],
    ledger: [{ method: "REGISTER", direction: "in", requests: 10, transactions: 9, success: 8, failure: 1 }],
    gaps: [],
    todayRequests: 10,
    rollingRequests: 10
  }
};

describe("DashboardDrilldownDialog", () => {
  it("shows range controls, coverage notice, chart and ledger", async () => {
    const wrapper = mount(DashboardDrilldownDialog, {
      props: {
        visible: true,
        metric: "sip-rpm",
        range: "24h",
        ranges: ["1h", "24h", "7d"],
        loading: false,
        stale: false,
        error: "",
        result
      },
      global: { stubs: { "a-modal": AModal, "a-pagination": APagination, "a-empty": AEmpty } }
    });
    expect(wrapper.text()).toContain("统计覆盖不完整");
    expect(wrapper.text()).toContain("REGISTER");
    expect(wrapper.get(".modal-stub").attributes("data-modal-class")).toBe("uvp-system-dialog");
    // 2026-10-18 按老板要求不再展示「部分数据」角标:后端 status=partial 时图表仍按 ready 渲染,
    // 覆盖信息只保留上面那行文字提示(不改后端语义,其它页面照旧可用 partial)。
    expect(wrapper.get(".chart-stub").attributes("data-status")).toBe("ready");
    expect(wrapper.text()).not.toContain("部分数据");
    const buttons = wrapper.findAll(".drilldown-ranges button");
    expect(buttons).toHaveLength(3);
    await buttons[0].trigger("click");
    expect(wrapper.emitted("range")?.[0]).toEqual(["1h"]);
  });

  it("keeps last successful result visible when refresh becomes stale", () => {
    const wrapper = mount(DashboardDrilldownDialog, {
      props: {
        visible: true,
        metric: "sip-today",
        range: "24h",
        ranges: ["1h", "24h", "7d"],
        loading: false,
        stale: true,
        error: "network",
        result
      },
      global: { stubs: { "a-modal": AModal, "a-pagination": APagination, "a-empty": AEmpty } }
    });
    expect(wrapper.text()).toContain("继续展示上次数据");
    expect(wrapper.text()).toContain("REGISTER");
  });

  it("shows only the area chart for media traffic", () => {
    const wrapper = mount(DashboardDrilldownDialog, {
      props: {
        visible: true,
        metric: "media-traffic-today",
        range: "24h",
        ranges: ["24h", "7d"],
        loading: false,
        stale: false,
        error: "",
        result: {
          status: "partial",
          asOf: "2026-09-05T10:00:00+08:00",
          scope: { type: "platform" },
          coverage: "partial",
          data: {
            range: "24h",
            from: "",
            to: "",
            bucketSeconds: 3600,
            timezone: "Asia/Shanghai",
            status: "partial",
            coverage: "partial",
            points: [{ bucketStart: "2026-09-05T09:00:00+08:00", upstreamBytes: 1024, downstreamBytes: 512 }],
            gaps: [],
            summary: { upstreamBytes: 1024, downstreamBytes: 512 },
            ledger: {
              total: 1,
              page: 1,
              pageSize: 10,
              rows: [{ deviceCode: "device-1", channelCode: "channel-1", upstreamBytes: 1024, downstreamBytes: 512 }]
            }
          }
        }
      },
      global: { stubs: { "a-modal": AModal, "a-pagination": APagination, "a-empty": AEmpty } }
    });
    // ⛔ 防回归(2026-10-18):脚注必须写明「合计」及其时间范围,否则读者会拿它和
    //    悬浮窗里单个时间桶的值对照,误判成数据不一致。
    expect(wrapper.get(".chart-stub").text()).toContain(
      "每个点是该时间桶的流量；最近 24 小时合计：上行 1.0 KB，已结算下行 512 B"
    );
    expect(wrapper.get(".chart-stub").classes()).toContain("traffic-chart");
    expect(wrapper.get(".chart-stub").attributes("data-as-of")).toBe("");
    expect(wrapper.text()).not.toContain("统计覆盖不完整");
    expect(wrapper.text()).not.toContain("图中断点");
    expect(wrapper.text()).not.toContain("设备 / 通道台账");
    expect(wrapper.text()).not.toContain("device-1");
  });

  it("shows only the play ledger for point-play drilldown without chart or result distribution", () => {
    const wrapper = mount(DashboardDrilldownDialog, {
      props: {
        visible: true,
        metric: "play-success-24h",
        range: "24h",
        ranges: ["1h", "24h", "7d"],
        loading: false,
        stale: false,
        error: "",
        result: {
          status: "partial",
          asOf: "2026-09-05T10:00:00+08:00",
          scope: { type: "platform" },
          coverage: "partial",
          data: {
            range: "24h",
            from: "",
            to: "",
            bucketSeconds: 3600,
            timezone: "Asia/Shanghai",
            status: "partial",
            coverage: "partial",
            points: [],
            summary: { attempts: 1, success: 1, failure: 0, started: 1, staleStarted: 1, rate: 1 },
            failureStages: [],
            reuse: [],
            ledger: { rows: [], total: 0, page: 1, pageSize: 10 }
          }
        }
      },
      global: { stubs: { "a-modal": AModal, "a-pagination": APagination, "a-empty": AEmpty } }
    });
    expect(wrapper.find(".chart-stub").exists()).toBe(false);
    expect(wrapper.find(".drilldown-ranges").exists()).toBe(false);
    expect(wrapper.text()).not.toContain("结果分布");
    expect(wrapper.text()).not.toContain("趋势");
    expect(wrapper.text()).not.toContain("统计覆盖不完整");
    // 不再展示台账标题与口径说明行
    expect(wrapper.text()).not.toContain("列出最近 24 小时");
    expect(wrapper.text()).not.toContain("共 0 条");
    // 空台账时在表格内展示空提示，分页条照常渲染
    expect(wrapper.get(".drilldown-dialog").classes()).toContain("drilldown-dialog--ledger");
    expect(wrapper.get(".ledger-empty .empty-stub").text()).toContain("暂无点播记录");
    expect(wrapper.find(".ledger-empty .empty-icon").exists()).toBe(true);
    expect(wrapper.find(".pagination-stub").exists()).toBe(true);
  });

  it("renders the paged play ledger with outcome labels, names and explanation", async () => {
    const wrapper = mount(DashboardDrilldownDialog, {
      props: {
        visible: true,
        metric: "play-success-24h",
        range: "24h",
        ranges: ["1h", "24h", "7d"],
        loading: false,
        stale: false,
        error: "",
        result: {
          status: "partial",
          asOf: "2026-09-05T10:00:00+08:00",
          scope: { type: "user-visible" },
          coverage: "partial",
          data: {
            range: "24h",
            from: "",
            to: "",
            bucketSeconds: 3600,
            timezone: "Asia/Shanghai",
            status: "partial",
            coverage: "partial",
            points: [],
            summary: { attempts: 2, success: 1, failure: 1, started: 1, staleStarted: 1, rate: 0.5 },
            failureStages: [{ key: "invite", count: 1, rate: 1 }],
            reuse: [],
            ledger: {
              total: 3,
              page: 1,
              pageSize: 10,
              rows: [
                {
                  lifecycleId: "life-1",
                  deviceCode: "34020000001320000001",
                  deviceName: "南门设备",
                  channelCode: "34020000001310000001",
                  channelName: "南门通道",
                  outcome: "success",
                  failureStage: "",
                  reasonCode: "",
                  reasonMessage: "",
                  reused: true,
                  nodeId: 7,
                  nodeName: "zlm-bj",
                  streamId: "stream-1",
                  stale: false,
                  startedAt: "2026-09-05T09:00:00+08:00",
                  finishedAt: "2026-09-05T09:00:01+08:00"
                },
                {
                  lifecycleId: "life-2",
                  deviceCode: "dev-2",
                  deviceName: "dev-2",
                  channelCode: "ch-2",
                  channelName: "ch-2",
                  outcome: "failure",
                  failureStage: "invite",
                  reasonCode: "timeout",
                  reasonMessage: "INVITE 超时",
                  reused: false,
                  nodeId: 0,
                  nodeName: "",
                  streamId: "",
                  stale: false,
                  startedAt: "2026-09-05T09:01:00+08:00",
                  finishedAt: "2026-09-05T09:01:01+08:00"
                },
                {
                  lifecycleId: "life-3",
                  deviceCode: "dev-3",
                  deviceName: "dev-3",
                  channelCode: "ch-3",
                  channelName: "ch-3",
                  outcome: "started",
                  failureStage: "",
                  reasonCode: "",
                  reasonMessage: "",
                  reused: false,
                  nodeId: 0,
                  nodeName: "",
                  streamId: "",
                  stale: true,
                  startedAt: "2026-09-05T09:02:00+08:00",
                  finishedAt: null
                }
              ]
            }
          }
        }
      },
      global: { stubs: { "a-modal": AModal, "a-pagination": APagination, "a-empty": AEmpty } }
    });
    expect(wrapper.text()).not.toContain("列出最近 24 小时");
    expect(wrapper.text()).toContain("南门设备");
    expect(wrapper.text()).toContain("南门通道");
    expect(wrapper.text()).toContain("成功");
    expect(wrapper.text()).toContain("失败");
    expect(wrapper.text()).toContain("超时未终态");
    expect(wrapper.text()).toContain("invite");
    expect(wrapper.text()).toContain("timeout · INVITE 超时");
    expect(wrapper.text()).toContain("zlm-bj");
    expect(wrapper.text()).not.toContain("#7");
    expect(wrapper.text()).not.toContain("节点 #");
    expect(wrapper.find(".chart-stub").exists()).toBe(false);
    expect(wrapper.find(".drilldown-ranges").exists()).toBe(false);
    expect(wrapper.text()).not.toContain("结果分布");
    expect(wrapper.findAll(".play-ledger-table tbody tr")).toHaveLength(3);
    expect(wrapper.find(".ledger-empty").exists()).toBe(false);
    expect(wrapper.find(".play-ledger-scroll").exists()).toBe(true);
    const tones = wrapper.findAll(".ledger-outcome").map(node => node.attributes("data-tone"));
    expect(tones).toEqual(["success", "danger", "warning"]);
    const sizeButton = wrapper.get(".page-size-stub");
    expect(sizeButton.attributes("data-page-size")).toBe("10");
    expect(sizeButton.attributes("data-show-page-size")).toBe("true");
    expect(sizeButton.attributes("data-options")).toBe("10,20,50,100");
    await sizeButton.trigger("click");
    expect(wrapper.emitted("pageSize")?.[0]).toEqual([20]);
    await wrapper.get(".pagination-stub").trigger("click");
    expect(wrapper.emitted("page")?.[0]).toEqual([2]);
  });
});
