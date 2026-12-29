import type { View } from "./directory";

// 选择框和操作按钮始终单独留宽。其余列随右侧面板伸缩，折叠目录树也会重新计算。
export function resourceColumns(width: number, view: View, showCheckbox: boolean, actions: number) {
  const reserved = (showCheckbox ? 42 : 0) + actions;
  const minimum = reserved + 186 + 64 + 96 + 90;
  let space = Math.max(0, Math.floor(width) - minimum);
  const department = view !== "department" && space >= 110 ? 100 : 0;
  space -= department;
  const kind = space >= 128 ? 92 : 0;
  space -= kind;
  const vendor = space >= 196 ? 144 : 0;
  space -= vendor;
  const status = space >= 64 ? 76 : 64;
  space -= status - 64;
  // 名称、所属设备、部门、厂商和目录平分余量，最后一列接收舍入余数。
  const grow = Math.floor(space / (3 + Number(!!department) + Number(!!vendor)));
  return {
    minimum,
    name: 186 + grow,
    status,
    relation: 96 + grow,
    kind,
    department: department && department + grow,
    vendor: vendor && vendor + grow
  };
}
