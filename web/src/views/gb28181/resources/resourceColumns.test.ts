import { describe, expect, it } from "vitest";
import { resourceColumns } from "./resourceColumns";

describe("资源目录表格列宽", () => {
  it("为常用宽度保留核心列，在宽屏上补充类型、厂商和归属部门", () => {
    expect(resourceColumns(656, "area", true, 176)).toMatchObject({ department: 0, kind: 0, vendor: 0 });
    expect(resourceColumns(764, "area", true, 176).department).toBeGreaterThan(0);
    const wide = resourceColumns(1108, "area", true, 200);
    expect(wide.kind).toBeGreaterThan(0);
    expect(wide.vendor).toBeGreaterThan(0);
    expect(wide.department).toBeGreaterThan(0);
    expect(resourceColumns(1108, "department", true, 200).department).toBe(0);
  });

  it("为目录和操作列预留宽度，分组的长按钮与只读布局也能完整显示", () => {
    for (const [view, showCheckbox, actions] of [
      ["area", true, 176],
      ["group", true, 226],
      ["civil", false, 80],
      ["department", true, 200]
    ] as const) {
      for (const width of [390, 656, 764, 838, 910, 1108, 1440, 1800]) {
        const cols = resourceColumns(width, view, showCheckbox, actions);
        const fixed =
          actions + (showCheckbox ? 42 : 0) + cols.name + cols.kind + cols.status + cols.relation + cols.vendor + cols.department;
        const directory = Math.max(width, cols.minimum) - fixed;
        expect(directory).toBeGreaterThanOrEqual(90);
        expect(directory).toBeLessThanOrEqual(cols.name);
      }
    }
  });
});
