import { describe, expect, it, vi } from "vitest";
import { chain, children, parent, plan, validateImport } from "./civil";
import { folderOptions, indexDirectory, queryFor, visibleRows, type Asset, type Folder, type Directory } from "./directory";

vi.mock("@/api/utils", () => ({ baseUrlApi: (path: string) => path }));
vi.mock("@/utils/http", () => ({ http: {} }));
vi.mock("../device-mgmt/api", () => ({ listChannels: vi.fn(), listDevices: vi.fn() }));

function folder(id: number, parentId: number, name: string, options: Partial<Folder> = {}): Folder {
  return { id, parentId, name, kind: "area", code: "", devices: 1, channels: 1, ownerDeptId: 5, ...options };
}
const yard = folder(1, 0, "园区");
const north = folder(2, 1, "北门");
const south = folder(3, 1, "南门", { code: "A-27", devices: 0 });
const privateFolder = folder(4, 0, "共享入口", { ownerDeptId: 7, readOnly: true });
const group = folder(5, 0, "安防", { kind: "group" });
const subgroup = folder(6, 5, "重点区域", { kind: "group" });
const district = folder(7, 0, "历下区", { kind: "civil", code: "370102" });
const department = folder(2, 0, "技术部", { kind: "department" });
const device = { id: 10, deviceId: "recorder", ownerDeptId: 2 } as Asset;
const camera = { id: 20, deviceId: "recorder", channelId: "camera", ownerDeptId: 2 } as Asset;
function directory(): Directory {
  return {
    home: 5,
    nodes: [yard, north, south, privateFolder, group, subgroup, district],
    deviceKeys: { recorder: 10 },
    channelDevices: { 20: 10 },
    links: [
      { targetKind: "device", targetId: 10, nodeId: 2 },
      { targetKind: "device", targetId: 10, nodeId: 4 },
      { targetKind: "channel", targetId: 20, nodeId: 3 },
      { targetKind: "device", targetId: 10, nodeId: 5 },
      { targetKind: "channel", targetId: 20, nodeId: 5 },
      { targetKind: "channel", targetId: 20, nodeId: 6 },
      { targetKind: "channel", targetId: 20, nodeId: 7 }
    ]
  };
}
describe("资源目录", () => {
  it("只展示真实目录，按名称与编码搜索时保留上级，隐藏空区划时不会恢复空节点", () => {
    const rows = (q: string, hide = false, expanded: number[] = []) =>
      visibleRows([yard, north, south], q, hide, new Set(expanded)).map(row => [row.node.name, row.depth]);
    expect(rows("")).toEqual([["园区", 0]]);
    expect(rows(" a-2 ")).toEqual([
      ["园区", 0],
      ["南门", 1]
    ]);
    expect(rows("北")).toEqual([
      ["园区", 0],
      ["北门", 1]
    ]);
    expect(rows("南", true)).toEqual([]);
    expect(rows("", true, [1])).toEqual([
      ["园区", 0],
      ["北门", 1]
    ]);
  });
  it("只覆盖同一维护部门内的设备归类，分组叠加并去重，部门 ID 和本地 ID 分开查找", () => {
    const index = indexDirectory(directory(), [department]);
    expect(index.effective(camera, "area")).toEqual([south, privateFolder]);
    expect(index.effective(camera, "group")).toEqual([group, subgroup]);
    expect(index.effective(camera, "department")).toEqual([department]);
    expect(index.path(south)).toBe("园区 / 南门");
    expect(index.contains(yard, camera)).toBe(true);
    expect(index.contains(north, camera)).toBe(false);
    expect(index.placementNote(camera, privateFolder)).toBe("（继承设备）");
  });
  it("通过通道出现在目录中的设备不获得整机归属和可移除关系", () => {
    const index = indexDirectory(directory(), []);
    expect(index.placements(device, "civil")).toEqual([district]);
    expect(index.placementNote(device, district)).toBe("（仅通道）");
    expect(index.effective(device, "civil")).toEqual([]);
    expect(index.contains(district, device)).toBe(false);
    expect(index.direct(device)).not.toContain(district);
  });
  it("通道被转至不可见目录时不会继续显示共享设备的旧路径", () => {
    const data = directory();
    data.suppressed = { 20: [4] };
    const index = indexDirectory(data, []);
    expect(index.effective(camera, "area")).toEqual([south]);
    expect(index.contains(privateFolder, camera)).toBe(false);
  });
  it("父目录选项排除当前分支、下级和收到的只读目录", () => {
    expect(folderOptions([yard, north, south, privateFolder], 1)).toEqual([]);
    expect(folderOptions([yard, north, south, privateFolder], 2)).toEqual([
      { key: 1, title: "园区", children: [{ key: 3, title: "南门" }] }
    ]);
    expect(queryFor()).toEqual({});
    expect(queryFor(north)).toEqual({ directoryView: "area", directoryKey: "area:node:2" });
    expect(queryFor(department)).toEqual({ directoryView: "department", directoryKey: "department:dept:2" });
  });
});
describe("行政区划创建", () => {
  it("省市区县快速建树只补齐指定范围，勾选街道会自动带上父级", () => {
    const rows = plan(["3701", "370102"], 6);
    expect(rows).toEqual(
      expect.arrayContaining([
        { name: "山东省", code: "37" },
        { name: "济南市", code: "3701" },
        { name: "历下区", code: "370102" }
      ])
    );
    expect(rows.some(row => row.code === "3702" || row.code.length > 6)).toBe(false);
    expect(new Set(rows.map(r => r.code)).size).toBe(rows.length);
    const street = children.get("370102")![0];
    expect(chain(street)).toEqual(["37", "3701", "370102", street]);
    expect(plan([street]).map(r => r.code)).toEqual(chain(street));
  });
  it("直管街道使用所属地市，八位接入单位仍挂在区县下面", () => {
    expect(parent("441900003")).toBe("4419");
    expect(parent("442000001")).toBe("4420");
    expect(parent("460400001")).toBe("4604");
    expect(parent("37010201")).toBe("370102");
    expect(validateImport(plan(["37"], 6), [])).toHaveLength(168);
  });
  it("同名同码可重复导入，拒绝缺上级、无效编码及同码异名", () => {
    const root = { code: "37", name: "山东省" },
      city = { code: "3701", name: "济南市" };
    expect(validateImport([city, city], [root])).toEqual([city]);
    expect(() => validateImport([city], [])).toThrow("缺少上级区划 37");
    expect(() => validateImport([{ code: "37", name: "其他" }], [root])).toThrow("同一编码");
    expect(() => validateImport([{ code: "123", name: "其他" }], [])).toThrow("请检查编码");
  });
});
