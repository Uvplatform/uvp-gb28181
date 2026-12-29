import type { CascadeBusinessGroup, CascadeDirectoryOptions } from "@/api/gb28181";

export type Structure = "flat" | "civil" | "group" | "both";
export type StreetMode = CascadeDirectoryOptions["streetMode"];
export interface Publication {
  publishCivil: boolean;
  publishGroup: boolean;
  directoryOptions: CascadeDirectoryOptions;
}
export const structures = [
  { key: "flat", label: "仅通道", hint: "直接列出共享通道，不发布区划或业务分组。" },
  { key: "civil", label: "行政区划", hint: "沿用资源目录中的行政区划。" },
  { key: "group", label: "业务分组", hint: "按业务分组和虚拟组织发布。" },
  { key: "both", label: "区划 + 分组", hint: "同时发布两种目录关系，每路通道只上报一次。" }
] as const;
export const streetModes: { key: StreetMode; label: string; hint: string }[] = [
  { key: "standard", label: "标准行政区划", hint: "9 位街道下的通道归入所属区县，直管街道归入上级市。适合常规国标平台。" },
  { key: "mapping", label: "映射基层接入单位", hint: "按上级提供的 8 位编码发布。未映射的街道仍归入上级区划，不截取街道码。" },
  {
    key: "business",
    label: "转为业务分组",
    hint: "同时发布区划和分组。区划保留到区县，按区县和街道生成业务分组和虚拟组织，替代这些通道的本地分组。"
  },
  { key: "uvp", label: "UVP 扩展模式", hint: "保留 9 位街道码和完整层级。仅在上级 UVP 支持此扩展时使用，其他平台可能无法识别。" }
];
export function structureOf({ publishCivil, publishGroup }: Pick<Publication, "publishCivil" | "publishGroup">): Structure {
  return publishGroup ? (publishCivil ? "both" : "group") : publishCivil ? "civil" : "flat";
}
export function structureLabel(value: Pick<Publication, "publishCivil" | "publishGroup">) {
  return structures.find(mode => mode.key === structureOf(value))!.label;
}
export function changeStructure(value: Publication, next: Structure): Publication {
  const publishCivil = next === "civil" || next === "both";
  const publishGroup = next === "group" || next === "both";
  const directoryOptions = { ...value.directoryOptions };
  if (next !== "both" && directoryOptions.streetMode === "business") directoryOptions.streetMode = "standard";
  return { publishCivil, publishGroup, directoryOptions };
}
export function publicationFrom(result?: CascadeBusinessGroup | null, civil = false): Publication {
  const options = result?.directoryOptions;
  return {
    publishCivil: result?.publishCivil ?? civil,
    publishGroup: !!result?.publishGroup,
    directoryOptions: {
      groupSource: options?.groupSource ?? "privateFirst",
      streetMode: options?.streetMode ?? "standard",
      streetMappings: { ...options?.streetMappings }
    }
  };
}
export function publicationKey(p: Publication) {
  const { groupSource, streetMode, streetMappings } = p.directoryOptions;
  return JSON.stringify([p.publishCivil, p.publishGroup, groupSource, streetMode, Object.entries(streetMappings || {}).sort()]);
}
export function mappingError(mappings: Record<string, string>, nativeUnits: Set<string>) {
  const targets = new Set<string>();
  for (const [street, code] of Object.entries(mappings)) {
    if (!/^(?!00)\d{9}$/.test(street) || !/^\d{8}$/.test(code) || !code.startsWith(street.slice(0, 6)) || code.endsWith("00"))
      return "街道 " + street + " 需填写同区县的 8 位编码，末两位不能为 00。";
    if (targets.has(code)) return "不同街道不能重复使用编码 " + code + "。";
    if (nativeUnits.has(code)) return code + " 已被本地基层接入单位使用。";
    targets.add(code);
  }
  return "";
}
