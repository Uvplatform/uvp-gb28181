import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import DirectoryChooser from "./DirectoryChooser.vue";
import { directoryDropdownStubs } from "./directoryChooser.test-utils";

const { push, hasRoute } = vi.hoisted(() => ({ push: vi.fn(), hasRoute: vi.fn() }));
vi.mock("vue-router", () => ({ useRouter: () => ({ push, hasRoute }) }));
const render = (management: boolean) =>
  mount(DirectoryChooser, {
    props: { view: "civil", management, streams: true, favorites: true },
    global: { stubs: { ...directoryDropdownStubs, "a-divider": true } }
  });
describe("目录菜单", () => {
  it("管理页只展示四种目录，不能从菜单进入下级上报", async () => {
    hasRoute.mockReturnValue(true);
    const wrapper = render(true);
    expect(wrapper.findAll("[data-view]").map(el => el.attributes("data-view"))).toEqual([
      "area",
      "civil",
      "group",
      "department"
    ]);
    expect(wrapper.text()).not.toMatch(/上报|管理资源目录|收藏|推拉流/);
    await wrapper.get('[data-view="group"]').trigger("click");
    expect(wrapper.emitted("select")).toEqual([["group"]]);
  });
  it("浏览树只在有路由时显示管理入口，携带目录类型且不生成新标签地址", async () => {
    hasRoute.mockReturnValue(false);
    const hidden = render(false);
    expect(hidden.text()).not.toContain("管理资源目录");
    expect(hidden.text()).toMatch(/上报区划.*上报分组.*设备树.*我的收藏.*推拉流/);
    hasRoute.mockImplementation((name: string) => name === "gb28181-resources");
    const wrapper = render(false);
    await wrapper
      .findAll("button")
      .find(el => el.text() === "管理资源目录")!
      .trigger("click");
    expect(push).toHaveBeenCalledWith({ path: "/gb28181/resources", state: { directoryView: "civil" } });
  });
  it.each([
    ["administrative", "civil"],
    ["business", "group"],
    ["devices", "area"]
  ] as const)("从 %s 跳转到本地 %s，不传入上报节点", async (view, directoryView) => {
    hasRoute.mockReturnValue(true);
    const wrapper = render(false);
    await wrapper.setProps({ view });
    await wrapper
      .findAll("button")
      .find(el => el.text() === "管理资源目录")!
      .trigger("click");
    expect(push).toHaveBeenLastCalledWith({ path: "/gb28181/resources", state: { directoryView } });
  });
});
