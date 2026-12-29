import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import Arco from "@arco-design/web-vue";
import { afterEach, describe, expect, it, vi } from "vitest";
import StorageEditor from "./StorageEditor.vue";
import StorageCenter from "./StorageCenter.vue";
import { emptyOverview, NFS, type Pool } from "./api";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/http", () => ({ http: { request } }));
vi.mock("vue-router", () => ({
  useRouter: () => ({ push: vi.fn() }),
  useRoute: () => ({ query: {}, path: "/storage-center/pools" })
}));
enableAutoUnmount(afterEach);

const pool: Pool = {
  id: 7,
  name: "录像共享",
  type: NFS,
  cap: 2,
  limit: 85,
  acknowledged: 0,
  used: 0,
  path: "/video",
  endpoint: "nas.example:2049",
  bucket: "",
  region: "",
  address: "",
  nfs: { version: 4, mountPort: 0, reservedPort: false },
  nfsHealth: { online: false, checkedAt: "2026-12-29T08:00:00Z" }
};

function editor() {
  const data = emptyOverview();
  data.pools.push(pool, { ...pool, type: 2, name: "存储桶", id: 8, nfs: undefined });
  return mount(StorageEditor, {
    props: { data },
    global: { plugins: [Arco], stubs: { "a-drawer": { template: "<div><slot/><slot name='footer'/></div>" } } }
  });
}

describe("原生 NFS", () => {
  it("默认直连 v4，修改为 v3 后要求重新测试并提交 mountd 端口", async () => {
    request.mockResolvedValue({ data: pool });
    const wrapper = editor();
    wrapper.vm.editPool();
    await flushPromises();
    await wrapper
      .findAll(".arco-radio-button")
      .find(el => el.text() === "NFS")!
      .get("input")
      .setValue(true);
    expect(wrapper.text()).not.toContain("Access Key");
    await wrapper.get('input[placeholder*="园区"]').setValue(pool.name);
    await wrapper.get('input[placeholder*="2049"]').setValue(pool.endpoint);
    await wrapper.get('input[placeholder*="/video"]').setValue(pool.path);
    const button = (name: string) => wrapper.findAll("button").find(el => el.text() === name)!;
    await button("测试连接").trigger("click");
    await flushPromises();
    expect(request).toHaveBeenLastCalledWith(
      "post",
      expect.stringMatching(/storage\/test$/),
      expect.objectContaining({
        data: expect.objectContaining({ type: NFS, nfs: pool.nfs, endpoint: pool.endpoint, path: pool.path })
      }),
      { sensitive: true }
    );
    expect(button("保存").attributes("disabled")).toBeUndefined();
    await wrapper.get("select").setValue("3");
    expect(button("保存").attributes("disabled")).toBeDefined();
    await wrapper.get('input[placeholder*="rpcbind"]').setValue("20048");
    await button("测试连接").trigger("click");
    await flushPromises();
    await button("保存").trigger("click");
    await flushPromises();
    expect(request).toHaveBeenLastCalledWith(
      "post",
      expect.stringMatching(/storage\/pools$/),
      expect.objectContaining({ data: expect.objectContaining({ nfs: { version: 3, mountPort: 20048, reservedPort: false } }) }),
      { sensitive: true }
    );
  });

  it("从 NFS 创建策略时选择本地资源，双份保存只允许选择对象存储作为远端", async () => {
    const wrapper = editor();
    wrapper.vm.editPolicy(undefined, pool);
    await flushPromises();
    expect(wrapper.get("select").attributes("modelvalue")).toBe("7");
    await wrapper
      .findAll(".arco-radio-button")
      .find(el => el.text() === "双份保存")!
      .get("input")
      .setValue(true);
    const selects = wrapper.findAll("select");
    expect(selects[0].text()).toContain("录像共享");
    expect(selects[1].text()).toContain("存储桶");
    expect(selects[1].text()).not.toContain("录像共享");
  });

  it("资源列表显示服务器、共享路径和连接异常", async () => {
    const data = emptyOverview();
    data.pools.push(pool);
    request.mockResolvedValue({ data });
    const wrapper = mount(StorageCenter, {
      props: { page: "pools" },
      global: { plugins: [Arco], stubs: { StorageEditor: true, "a-drawer": true } }
    });
    await flushPromises();
    expect(wrapper.get("tbody").text()).toContain("nas.example:2049/video");
    expect(wrapper.get("tbody").text()).toContain("连接异常");
  });
});
