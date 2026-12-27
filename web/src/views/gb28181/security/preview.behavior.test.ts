import { Table, TableColumn } from "@arco-design/web-vue";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { afterEach, expect, it, vi } from "vitest";
import {
  getSecurityAgentHealth,
  listSecurityAccessRules,
  unbanSecurity,
  deleteSecurityAccessRule,
  type SecurityAccessRule,
  getSecuritySnapshot,
  getSecurityTrend,
  getSecurityPolicy,
  updateSecurityPolicy,
  type SecurityPolicy,
  type SecuritySnapshot
} from "@/api/gb28181-security";
import SecurityPreview from "./preview.vue";

const chartSpec = vi.hoisted(() => vi.fn());
vi.mock("@visactor/vchart", () => ({
  default: class {
    constructor(spec: unknown) {
      chartSpec(spec);
    }
    updateSpecSync = chartSpec;
    renderSync = vi.fn();
    release = vi.fn();
  }
}));
vi.mock("@/api/gb28181-security", () => {
  const empty = vi.fn().mockResolvedValue({ code: 0, data: { items: [], total: 0 } });
  return {
    createSecurityAccessRule: vi.fn(),
    deleteSecurityAccessRule: vi.fn(),
    getSecurityAgentHealth: vi.fn().mockResolvedValue({ code: 0, data: { connected: false, appliedRules: 0 } }),
    getSecurityPolicy: vi.fn(),
    getSecurityTrend: vi.fn().mockResolvedValue({ code: 0, data: { points: [], persistent: true, bucketSeconds: 300 } }),
    getSecuritySnapshot: vi.fn().mockResolvedValue({ code: 0, data: { events: [] } }),
    listSecurityAccessRules: vi.fn().mockResolvedValue({ code: 0, data: { items: [], total: 0 } }),
    listSecurityBans: empty,
    listSecurityEvents: empty,
    unbanSecurity: vi.fn(),
    updateSecurityAccessRule: vi.fn(),
    updateSecurityPolicy: vi.fn()
  };
});

enableAutoUnmount(afterEach);
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

it("returns the visible policy to observe on a firewall failure and allows retry", async () => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn();
      unobserve = vi.fn();
      disconnect = vi.fn();
    }
  );
  const observe: SecurityPolicy = {
    mode: "observe",
    window: 10,
    banScore: 100,
    maxPacketBytes: 65536,
    maxUdpPerWindow: 120,
    maxTcpConnections: 32,
    samplePerSource: 3,
    nonceTtl: 60,
    banTTLs: [{ score: 100, ttl: 0 }],
    allowlist: []
  };
  const protect: SecurityPolicy = { ...observe, mode: "protect" };
  const read = vi.mocked(getSecurityPolicy);
  read.mockResolvedValue({ code: 0, message: "", data: observe });
  const save = vi.mocked(updateSecurityPolicy);
  save.mockRejectedValueOnce({
    isAxiosError: true,
    response: { data: { errorCode: "firewall_activation_failed", message: "主机防火墙代理未启动。", data: observe } }
  });

  const wrapper = mount(SecurityPreview, {
    global: { stubs: { "a-alert": { template: "<div role='alert'><slot name='title' /><slot /></div>" } } }
  });
  await flushPromises();
  await wrapper.get(".advice-block").trigger("click");
  await wrapper.get("button.mode-protect").trigger("click");
  const saveButton = wrapper.findAll("button").find(button => button.text().includes("保存策略"));
  expect(saveButton).toBeDefined();
  await saveButton!.trigger("click");
  await flushPromises();

  expect(save).toHaveBeenCalledWith(protect);
  expect(wrapper.get("button.mode-observe").attributes("aria-checked")).toBe("true");
  const alert = wrapper.get('[role="alert"]');
  expect(alert.text()).toContain("当前仍为「观察」");
  expect(alert.text()).toContain("sudo ./uvp-gb28181-service-install.sh --firewall-only");
  expect(alert.get("a").attributes("href")).toContain("/blog/tutorials/linux-green-package-sip-firewall");

  save.mockResolvedValueOnce({ code: 0, message: "", data: protect });
  read.mockResolvedValue({ code: 0, message: "", data: protect });
  await wrapper.get("button.mode-protect").trigger("click");
  await saveButton!.trigger("click");
  await flushPromises();
  expect(wrapper.get("button.mode-protect").attributes("aria-checked")).toBe("true");
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
});

const savedPolicy: SecurityPolicy = {
  mode: "observe",
  window: 10,
  banScore: 100,
  maxPacketBytes: 65536,
  maxUdpPerWindow: 120,
  maxTcpConnections: 32,
  samplePerSource: 3,
  nonceTtl: 60,
  banTTLs: [],
  allowlist: []
};
function mountPreview(snapshot: Partial<SecuritySnapshot> = {}) {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn();
      unobserve = vi.fn();
      disconnect = vi.fn();
    }
  );
  vi.mocked(getSecurityPolicy).mockResolvedValue({
    code: 0,
    message: "",
    data: { ...savedPolicy, mode: snapshot.mode ?? savedPolicy.mode }
  });
  vi.mocked(getSecuritySnapshot).mockResolvedValue({
    code: 0,
    message: "",
    data: {
      mode: "observe",
      persistent: true,
      autoBanEnabled: false,
      events: [],
      bans: [],
      dropped: 0,
      sampled: 0,
      agent: { connected: false, appliedRules: 0 },
      asOf: "",
      ...snapshot
    }
  });
  return mount(SecurityPreview, {
    global: {
      components: { "a-table": Table, "a-table-column": TableColumn },
      stubs: {
        "s-layout-search": { template: "<div><slot name='fields'/><slot name='actions'/></div>" },
        "a-alert": { template: "<div role='alert'><slot/></div>" }
      }
    }
  });
}
it("keeps a draft through polling and uses the saved mode for the live indicator", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  const wrapper = mountPreview();
  await flushPromises();
  await wrapper.get(".advice-block").trigger("click");
  await wrapper.get("button.mode-protect").trigger("click");
  await vi.advanceTimersByTimeAsync(10000);
  await flushPromises();
  expect(getSecurityPolicy).toHaveBeenCalledTimes(2);
  expect(wrapper.get("button.mode-protect").attributes("aria-checked")).toBe("true");
  expect(wrapper.get(".security-live-status").text()).toContain("观察");
  expect(wrapper.text()).toContain("未保存");
  await wrapper.get('[role="alert"] button').trigger("click");
  expect(wrapper.get("button.mode-observe").attributes("aria-checked")).toBe("true");
  expect(updateSecurityPolicy).not.toHaveBeenCalled();
});
it("shows memory fallback and prevents misleading policy saves", async () => {
  const wrapper = mountPreview({ persistent: false });
  await flushPromises();
  expect(wrapper.text()).toContain("内存降级");
  await wrapper.get(".advice-block").trigger("click");
  await wrapper.get("button.mode-protect").trigger("click");
  const save = wrapper.findAll("button").find(button => button.text().includes("保存策略"))!;
  await save.trigger("click");
  expect(updateSecurityPolicy).not.toHaveBeenCalled();
});
it("counts only actively enforced decisions from the unfiltered snapshot", async () => {
  const ban = {
    decision: {
      sourceIp: "192.0.2.1",
      decisionId: "one",
      score: 100,
      ttl: 0,
      reason: "unknown_method",
      createdAt: "2026-01-01T00:00:00Z"
    },
    status: "active",
    origin: "auto",
    agentState: "inactive",
    ruleId: "one"
  };
  const wrapper = mountPreview({
    mode: "protect_app",
    autoBanEnabled: true,
    bans: [
      { ...ban, applicationActive: true },
      { ...ban, applicationActive: false }
    ]
  });
  await flushPromises();
  expect(wrapper.findAll(".metric-grid article")[2].get("strong").text()).toBe("1");
});

function trendResponse(count: number, bucketSeconds = 300) {
  const start = "2026-12-26T05:00:00Z";
  return {
    code: 0,
    message: "",
    data: {
      from: start,
      asOf: "2026-12-26T05:10:04Z",
      persistent: true,
      bucketSeconds,
      points: [
        { bucketAt: start, detected: count, banned: 1 },
        { bucketAt: "2026-12-26T05:05:00Z", detected: 0, banned: 0 }
      ]
    }
  };
}

it("plots saved history with an empty snapshot and retains the last good chart through a failed poll", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  vi.mocked(getSecurityTrend)
    .mockResolvedValueOnce(trendResponse(41))
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(trendResponse(43));
  const wrapper = mountPreview();
  await flushPromises();
  expect(getSecurityTrend).toHaveBeenCalledWith("24h");
  expect(wrapper.find(".trend-chart").exists()).toBe(true);
  expect(chartSpec.mock.lastCall?.[0].data[0].values[0]).toMatchObject({ series: "识别", value: 41 });
  await vi.advanceTimersByTimeAsync(10000);
  await flushPromises();
  expect(wrapper.get(".chart-legend").text()).toContain("显示上次数据");
  expect(wrapper.find(".trend-chart").exists()).toBe(true);
  await vi.advanceTimersByTimeAsync(10000);
  await flushPromises();
  expect(wrapper.get(".chart-legend").text()).not.toContain("显示上次数据");
  expect(chartSpec.mock.lastCall?.[0].data[0].values[0].value).toBe(43);
});

it("keeps late responses in the selected period's own history", async () => {
  let finish!: (value: ReturnType<typeof trendResponse>) => void;
  const delayed = new Promise<ReturnType<typeof trendResponse>>(resolve => {
    finish = resolve;
  });
  vi.mocked(getSecurityTrend).mockReturnValueOnce(delayed).mockResolvedValueOnce(trendResponse(87, 3600));
  const wrapper = mountPreview();
  await flushPromises();
  expect(wrapper.get(".chart-empty").text()).toContain("正在加载");
  await wrapper.findAll(".period-switch button")[2].trigger("click");
  await flushPromises();
  expect(getSecurityTrend).toHaveBeenLastCalledWith("7d");
  expect(wrapper.get(".chart-legend").text()).toContain("每小时统计");
  finish(trendResponse(9));
  await flushPromises();
  expect(chartSpec.mock.lastCall?.[0].data[0].values[0].value).toBe(87);
  await wrapper.findAll(".period-switch button")[0].trigger("click");
  await flushPromises();
  expect(getSecurityTrend).toHaveBeenLastCalledWith("1h");
  expect(wrapper.get(".chart-empty").text()).toContain("暂无趋势数据");
});

it("shows a failed history request separately from a period with no events", async () => {
  vi.mocked(getSecurityTrend).mockRejectedValueOnce(new Error("offline"));
  const wrapper = mountPreview();
  await flushPromises();
  expect(wrapper.get(".chart-empty").text()).toContain("趋势数据加载失败");
  expect(wrapper.text()).not.toContain("暂无趋势数据");
  expect(wrapper.get(".security-live-status").text()).toContain("观察");
});

it.each([
  ["windows", "Windows Defender 防火墙", "install-firewall.ps1"],
  ["docker", "Docker", "host-tools/uvp-firewall.sh install"],
  ["compose", "Docker Compose", "install.sh --firewall-only"]
] as const)("shows the %s host integration and deployment command", async (deployment, label, command) => {
  vi.mocked(getSecurityAgentHealth).mockResolvedValueOnce({
    code: 0,
    message: "",
    data: { deployment, capability: "unsupported", connected: false, appliedRules: 0 }
  });
  const wrapper = mountPreview({ mode: "protect", autoBanEnabled: true });
  await flushPromises();
  expect(wrapper.get(".security-live-status").text()).toContain("应用层防护运行中");
  expect(wrapper.get(".defense-chain").text()).toContain(label);
  await wrapper.get(".advice-block").trigger("click");
  expect(wrapper.get(".firewall-install").text()).toContain(command);
  expect(wrapper.get(".firewall-install").text()).not.toContain("gb28181-service-install.sh");
});

it("shows both origins for one IP and releases only the selected decision", async () => {
  const manual: SecurityAccessRule = {
    id: 8,
    origin: "manual",
    matchType: "ip",
    matchValue: "192.0.2.17",
    status: "enabled",
    scope: "all_sip",
    note: "测试规则",
    listType: "blacklist",
    createdBy: "1",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "",
    firewallState: "applied"
  };
  const ban = {
    decision: {
      sourceIp: manual.matchValue,
      decisionId: "auto-17",
      score: 100,
      ttl: 0,
      permanent: true,
      reason: "unknown_method",
      createdAt: manual.createdAt
    },
    status: "active",
    ruleId: "auto-17",
    origin: "auto",
    agentState: "applied",
    applicationActive: true
  };
  const auto: SecurityAccessRule = { ...manual, id: 0, origin: "auto", ban };
  vi.mocked(listSecurityAccessRules).mockImplementation(async (kind, params) => {
    const items = kind === "allowlist" ? [] : params?.origin === "auto" ? [auto] : [auto, manual];
    return { code: 0, message: "", data: { items, total: items.length, page: 1, pageSize: 10 } };
  });
  vi.mocked(unbanSecurity).mockResolvedValue({ code: 0, message: "", data: { id: "auto-17", status: "unbanned" } });
  const wrapper = mountPreview({ mode: "protect", autoBanEnabled: true, bans: [ban] });
  await flushPromises();
  expect(listSecurityAccessRules).toHaveBeenCalledWith("blacklist", expect.objectContaining({ origin: "all" }));
  await wrapper.get(".attention-row").trigger("click");
  await flushPromises();
  expect(listSecurityAccessRules).toHaveBeenCalledWith("blacklist", expect.objectContaining({ origin: "auto", page: 1 }));
  const reset = wrapper.findAll("button").find(b => b.text() === "重置")!;
  await reset.trigger("click");
  await flushPromises();
  const rows = wrapper.findAll(".arco-table-body tr.arco-table-tr");
  expect(rows).toHaveLength(2);
  expect(rows[0].text()).toContain("自动封禁");
  expect(rows[0].text()).toContain("拦截中");
  expect(rows[0].find("a-switch").exists()).toBe(false);
  expect(rows[1].text()).toContain("手动添加");
  expect(rows[1].text()).toContain("已生效");
  expect(rows[0].find('[aria-label="删除规则"]').exists()).toBe(false);
  expect(rows[1].find('[aria-label="解除自动封禁"]').exists()).toBe(false);
  await rows[0].get('[aria-label="解除自动封禁"]').trigger("click");
  await flushPromises();
  expect(unbanSecurity).toHaveBeenCalledWith("auto-17");
  expect(deleteSecurityAccessRule).not.toHaveBeenCalled();
});
