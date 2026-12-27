import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { reactive, nextTick, effectScope } from "vue";
import ArcoVue from "@arco-design/web-vue";
import ResourceStats from "./ResourceStats.vue";
import { useHeaderWidgets, metrics } from "../useHeaderWidgets";
import { line, speed } from "../resourceDisplay";

const getResources = vi.hoisted(() => vi.fn());
const account = reactive({ id: 1, permissions: ["*:*:*"] });
vi.mock("@/api/resources", () => ({ getResources }));
vi.mock("@/store/modules/user", () => ({ useUserStoreHook: () => ({ account }) }));
const sample = {
  scope: "docker-host",
  cpu: 32,
  memory: 512,
  total: 1024,
  cores: [35, 29],
  networks: { eth0: { in: 12500000, out: 100000 } },
  volumes: [
    { mount: "/record", free: 25, total: 100, recording: true },
    { mount: "/", total: 100, free: 65 }
  ],
  io: {}
};
const result = {
  code: 0,
  data: {
    current: sample,
    history: [
      { at: 1000, cpu: 32, memory: 512 },
      { at: 4000, cpu: 43, memory: 500 }
    ],
    network: "eth0",
    mount: "/record"
  }
};
beforeEach(() => {
  document.body.innerHTML = "";
  localStorage.clear();
  account.id = 1;
  account.permissions = ["*:*:*"];
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  getResources.mockReset().mockResolvedValue(result);
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});
it("keeps the tool default and isolates saved combinations and permission changes", async () => {
  const scope = effectScope();
  const w = scope.run(() => useHeaderWidgets())!;
  expect(w.visibleMetrics.value).toEqual([]);
  expect(w.enabled("cache")).toBe(true);
  w.select([...metrics, "cache"]);
  w.toggle("memory");
  expect(w.visibleMetrics.value).toEqual(["cpu", "disk", "network"]);
  account.id = 2;
  await nextTick();
  expect(w.visibleMetrics.value).toEqual([]);
  account.id = 1;
  await nextTick();
  expect(w.visibleMetrics.value).toEqual(["cpu", "disk", "network"]);
  account.permissions = [];
  expect(w.visibleMetrics.value).toEqual([]);
  expect(w.enabled("cache")).toBe(false);
  scope.stop();
});
function render() {
  return mount(ResourceStats, { attachTo: document.body, props: { metrics: [...metrics] }, global: { plugins: [ArcoVue] } });
}
it("opens the real Arco panel and switches from CPU to the recording disk and NIC", async () => {
  const w = render();
  try {
    await flushPromises();
    expect(w.text()).toContain("100 Mb/s");
    await w.get(".cpu").trigger("click");
    await flushPromises();
    expect(w.get(".cpu").attributes("aria-expanded")).toBe("true");
    expect(document.querySelector(".resource-panel")?.textContent).toContain("Docker 宿主机");
    expect(document.querySelector(".resource-panel")?.textContent).toContain("43%");
    await w.get(".disk").trigger("click");
    await flushPromises();
    expect(document.querySelectorAll(".volume")).toHaveLength(2);
    (document.querySelectorAll(".volume")[1] as HTMLButtonElement).click();
    await flushPromises();
    expect(getResources).toHaveBeenLastCalledWith("", "/", expect.anything());
    await w.get(".network").trigger("click");
    await flushPromises();
    expect(document.querySelector(".resource-panel select")?.textContent).toContain("eth0");
  } finally {
    w.unmount();
  }
});
it("never shows backend container usage as a host percentage and pauses hidden polling", async () => {
  getResources.mockResolvedValue({
    code: 0,
    data: { ...result.data, current: { ...sample, scope: "container", cpu: 0.27, total: undefined } }
  });
  const w = render();
  try {
    await flushPromises();
    expect(w.get(".cpu").text()).toContain("0.27 核");
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    document.dispatchEvent(new Event("visibilitychange"));
    vi.advanceTimersByTime(9000);
    expect(getResources).toHaveBeenCalledTimes(1);
    hidden.mockReturnValue(false);
    document.dispatchEvent(new Event("visibilitychange"));
    expect(getResources).toHaveBeenCalledTimes(2);
  } finally {
    w.unmount();
  }
  vi.advanceTimersByTime(6000);
  expect(getResources).toHaveBeenCalledTimes(2);
});
it("keeps missing values as gaps and uses decimal network units", () => {
  expect(speed(125000000)).toBe("1.0 Gb/s");
  expect(
    line(
      [
        { at: 1000, value: 5 },
        { at: 4000, value: null },
        { at: 7000, value: 1 }
      ],
      7000,
      100
    ).match(/M/g)
  ).toHaveLength(2);
});
