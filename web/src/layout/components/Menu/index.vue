<template>
  <MenuSearch v-if="compact && !collapsed" v-model="query" :sidebar="sidebar" @select="onMenuItem" />
  <a-menu
    v-if="!query.trim()"
    :class="{ 'compact-menu': compact }"
    :breakpoint="layoutType != 'layoutHead' ? 'xl' : undefined"
    :mode="'vertical'"
    :theme="asideDark ? 'dark' : 'light'"
    :collapsed="collapsed"
    :auto-scroll-into-view="true"
    :auto-open-selected="true"
    :accordion="isAccordion"
    :selected-keys="[selectedMenu]"
    :open-keys="openKeys"
    @menu-item-click="onMenuItem"
    @update:open-keys="openKeys = $event"
  >
    <MenuItem :route-tree="menuTree" @toggle-pin="togglePin" />
  </a-menu>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { storeToRefs } from "pinia";
import { useStorage } from "@vueuse/core";
import { useUserStoreHook } from "@/store/modules/user";
import { useThemeConfig } from "@/store/modules/theme-config";
import { useDevicesSize } from "@/hooks/useDevicesSize";
import { findPathOfParentNode } from "@/utils/tree-tools";
import MenuItem from "./menu-item.vue";
import MenuSearch from "./menu-search.vue";
import { mediaMenuLocation } from "./mediaMenuRoute";
import { buildSidebar, withPinnedItems } from "./sidebar";

const props = defineProps<{ routeTree: Menu.MenuOptions[]; compact?: boolean }>();
const route = useRoute();
const router = useRouter();
const themeStore = useThemeConfig();
const { collapsed, isAccordion, layoutType, asideDark } = storeToRefs(themeStore);
const { isPc } = useDevicesSize();
const query = ref("");
const sidebar = computed(() => buildSidebar(props.routeTree));
const user = useUserStoreHook();
const pins = useStorage<string[]>(() => `uvp:sidebar:pins:${user.account.id}`, [], undefined, { writeDefaults: false });
const pinnedPaths = computed(() => (Array.isArray(pins.value) ? pins.value : []));
const menuTree = computed(() => (props.compact ? withPinnedItems(sidebar.value, pinnedPaths.value) : props.routeTree));
function togglePin(path: string) {
  const current = pinnedPaths.value;
  pins.value = current.includes(path) ? current.filter(key => key !== path) : [...current, path];
}

// 详情路由仍由原路由树匹配，展开路径则以当前角色实际可见的侧栏为准。
const selectedMenu = computed(() => {
  const path = route.matched.at(-1)?.path ?? route.path;
  const ancestors = findPathOfParentNode(props.routeTree, "path", path);
  const selected = ancestors?.findLast(item => item.meta.type === 2 && !item.meta.hide && !item.meta.disable);
  if (selected) return selected.path;
  switch (route.name) {
    case "gb28181-cascade-resources":
      return "/gb28181/cascade";
    case "gb28181-openapi-client-detail":
      return "/gb28181/openapi-client";
    case "system-service-upgrade":
      return "/system/service-upgrade/index";
    default:
      return "";
  }
});
const routeOpenKeys = computed(() => {
  const chain = findPathOfParentNode(menuTree.value, "path", selectedMenu.value) ?? [];
  return chain.filter(item => item.meta.type === 1).map(item => item.path);
});
const openKeys = ref<string[]>([]);
watch(
  routeOpenKeys,
  (keys, previous) => {
    if (previous && keys.length === previous.length && keys.every((key, i) => key === previous[i])) return;
    openKeys.value = keys;
  },
  { immediate: true }
);
watch([collapsed, () => route.path], () => {
  openKeys.value = routeOpenKeys.value;
  query.value = "";
});

const onMenuItem = (path: string) => {
  if (path === selectedMenu.value) openKeys.value = routeOpenKeys.value;
  if (!isPc.value) themeStore.setCollapsed(true);
  const nodeId = typeof route.query.nodeId === "string" && /^\d+$/.test(route.query.nodeId) ? route.query.nodeId : undefined;
  return router.push(mediaMenuLocation(path, nodeId));
};
</script>

<style lang="scss" scoped>
.compact-menu :deep(.arco-menu-inner > .arco-menu-item + .arco-menu-inline) {
  padding-top: 10px;
  margin-top: 10px;
  border-top: 1px solid var(--color-border-2);
}

@media (height <= 800px) {
  .compact-menu:not(.arco-menu-collapsed) :deep(.arco-menu-inner > .arco-menu-item),
  .compact-menu:not(.arco-menu-collapsed) :deep(.arco-menu-inner > .arco-menu-inline > .arco-menu-inline-header) {
    height: 36px;
    min-height: 36px;
    line-height: 36px;
  }
}
</style>
