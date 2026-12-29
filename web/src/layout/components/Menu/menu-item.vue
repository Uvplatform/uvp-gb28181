<template>
  <template v-for="item in props.routeTree" :key="item.path">
    <a-sub-menu v-if="menuShow(item)" :key="item.path">
      <template #icon v-if="item.meta.svgIcon || item.meta.icon">
        <MenuItemIcon :svg-icon="item.meta.svgIcon" :icon="item.meta.icon" />
      </template>
      <template #title>{{ $t(`menu.${item.meta.title}`) }}</template>
      <MenuItem :route-tree="item.children || []" @toggle-pin="emit('togglePin', $event)" />
    </a-sub-menu>
    <a-menu-item v-else-if="aMenuShow(item)" :key="item.path">
      <template #icon v-if="item.meta.svgIcon || item.meta.icon">
        <MenuItemIcon :svg-icon="item.meta.svgIcon" :icon="item.meta.icon" />
      </template>
      <span :class="{ 'pinnable-title': item.pinned !== undefined }">{{ $t(`menu.${item.meta.title}`) }}</span>
      <button
        v-if="item.pinned !== undefined"
        type="button"
        class="sidebar-pin"
        :class="{ pinned: item.pinned }"
        :aria-pressed="item.pinned"
        :title="$t(item.pinned ? 'menu.unpin' : 'menu.pin')"
        :aria-label="$t(item.pinned ? 'menu.unpin' : 'menu.pin') + ' ' + $t(`menu.${item.meta.title}`)"
        @click.stop="emit('togglePin', item.path)"
      >
        <Pin :size="14" :fill="item.pinned ? 'currentColor' : 'none'" />
      </button>
    </a-menu-item>
  </template>
</template>

<script setup lang="ts">
import { Pin } from "@lucide/vue";
import type { SidebarItem } from "./sidebar";
import MenuItem from "@/layout/components/Menu/menu-item.vue";
import MenuItemIcon from "@/layout/components/Menu/menu-item-icon.vue";
import { useMenuMethod } from "@/hooks/useMenuMethod";

defineOptions({ name: "MenuItem", inheritAttrs: false });

interface Props {
  routeTree: SidebarItem[];
}

const props = withDefaults(defineProps<Props>(), {
  routeTree: () => []
});

const emit = defineEmits<{ togglePin: [path: string] }>();
const { menuShow, aMenuShow } = useMenuMethod();
</script>

<style scoped lang="scss">
.pinnable-title {
  display: block;
  padding-right: 22px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sidebar-pin {
  position: absolute;
  top: 50%;
  right: 6px;
  display: grid;
  place-items: center;
  width: 24px;
  height: 24px;
  padding: 0;
  color: inherit;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 6px;
  opacity: 0;
  transform: translateY(-50%);

  &.pinned,
  &:focus-visible,
  .arco-menu-item:hover & {
    opacity: 0.8;
  }

  &:hover {
    color: rgb(var(--primary-6));
    background: var(--color-primary-light-1);
  }
}

@media (hover: none) {
  .sidebar-pin {
    opacity: 0.7;
  }
}
:global(.arco-menu-collapsed .sidebar-pin),
:global(.arco-tooltip .sidebar-pin),
:global(.arco-menu-pop .sidebar-pin) {
  display: none;
}
</style>
