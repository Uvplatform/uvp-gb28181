export const localViews = ["area", "civil", "group"] as const;
export const managedViews = [...localViews, "department"] as const;
export const browseViews = [...managedViews, "administrative", "business", "devices"] as const;
export type LocalView = (typeof localViews)[number];
export type ManagedView = (typeof managedViews)[number];
export type BrowseView = (typeof browseViews)[number];
export type SourceView = BrowseView | "favorites";
export type ViewOption = SourceView | "streams";
export const viewLabels: Record<ViewOption, string> = {
  area: "自定义目录",
  civil: "行政区划",
  group: "业务分组",
  department: "部门目录",
  administrative: "上报区划",
  business: "上报分组",
  devices: "设备树",
  favorites: "我的收藏",
  streams: "推拉流"
};
export function isLocalView(view?: string): view is LocalView {
  return localViews.some(kind => kind === view);
}
export function managedView(view: unknown): ManagedView {
  // Carry the type across the management shortcut, never a reported node ID.
  if (view === "administrative") return "civil";
  if (view === "business") return "group";
  return managedViews.find(kind => kind === view) || "area";
}
export function browseView(view: unknown): BrowseView {
  return browseViews.find(kind => kind === view) || "area";
}
export function viewRecord<T>(make: () => T) {
  return Object.fromEntries(browseViews.map(view => [view, make()])) as Record<BrowseView, T>;
}
export function treeIndent(level: number) {
  return `${8 + level * 14}px`;
}
