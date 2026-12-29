<script setup lang="ts">
import { computed, ref } from "vue";
import { useRouter } from "vue-router";
import { ArrowLeftRight, Building2, Cctv, Check, ChevronDown, FolderTree, MapPin, Network, Settings2, Star } from "@lucide/vue";
import { localViews, managedView, viewLabels, type ViewOption } from "./directoryViews";

const props = defineProps<{
  view: ViewOption;
  management?: boolean;
  favorites?: boolean;
  streams?: boolean;
}>();
const emit = defineEmits<{ select: [view: ViewOption] }>();
const router = useRouter();
const opened = ref(false);
const icons = {
  area: FolderTree,
  civil: MapPin,
  group: Network,
  department: Building2,
  administrative: MapPin,
  business: Network,
  devices: Cctv,
  favorites: Star,
  streams: ArrowLeftRight
};
const sections = computed(() => {
  const groups: Array<{ title: string; options: readonly ViewOption[] }> = [
    { title: "本地目录", options: localViews },
    { title: "组织归属", options: ["department"] }
  ];
  if (!props.management) {
    const options: ViewOption[] = ["devices"];
    if (props.favorites) options.push("favorites");
    if (props.streams) options.push("streams");
    groups.push({ title: "下级上报 · 只读", options: ["administrative", "business"] }, { title: "快速查找", options });
  }
  return groups;
});
const canManage = computed(() => !props.management && router?.hasRoute?.("gb28181-resources"));
function select(value: unknown) {
  if (value === "manage") {
    void router?.push({ path: "/gb28181/resources", state: { directoryView: managedView(props.view) } });
  } else if (sections.value.some(group => group.options.includes(value as ViewOption))) {
    emit("select", value as ViewOption);
  }
}
</script>

<template>
  <a-dropdown v-model:popup-visible="opened" trigger="click" position="bl" :popup-max-height="520" @select="select">
    <button
      class="directory-chooser"
      :class="{ opened }"
      type="button"
      aria-haspopup="menu"
      :aria-expanded="opened"
      :aria-label="'切换目录类型，当前为' + viewLabels[view]"
      data-test="directory-chooser"
    >
      <component :is="icons[view]" :size="15" />
      <span>{{ viewLabels[view] }}</span>
      <ChevronDown :size="13" />
    </button>
    <template #content>
      <a-dgroup v-for="section in sections" :key="section.title" :title="section.title">
        <a-doption
          v-for="option in section.options"
          :key="option"
          :value="option"
          :aria-current="view === option"
          :data-view="option"
          :data-test="'source-view-' + option"
          :class="{ 'directory-picked': view === option }"
        >
          <div class="directory-option">
            <component :is="icons[option]" :size="15" />
            <span>{{ viewLabels[option] }}</span>
            <Check v-if="view === option" :size="15" />
          </div>
        </a-doption>
      </a-dgroup>
      <template v-if="canManage">
        <a-divider :margin="4" />
        <a-doption value="manage">
          <div class="directory-option"><Settings2 :size="15" /><span>管理资源目录</span></div>
        </a-doption>
      </template>
    </template>
  </a-dropdown>
</template>

<style scoped lang="scss">
.directory-chooser,
.directory-option {
  display: flex;
  gap: 7px;
  align-items: center;
  white-space: nowrap;
}
.directory-chooser {
  min-width: 0;
  min-height: 30px;
  padding: 0 5px;
  font: inherit;
  font-size: 14px;
  font-weight: 650;
  color: var(--uvp-text-primary);
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 6px;
  svg:first-child {
    color: var(--uvp-brand);
  }
  &:hover,
  &.opened {
    color: var(--uvp-brand);
    background: var(--uvp-sidebar-active-bg);
  }
  svg:last-child {
    transition: transform 0.15s;
  }
  &.opened svg:last-child {
    transform: rotate(180deg);
  }
}
.directory-option {
  gap: 9px;
  min-width: 178px;
  font-size: 13px;
  span {
    flex: 1;
  }
}
.directory-picked {
  background: var(--uvp-sidebar-active-bg);
  .directory-option {
    font-weight: 600;
    color: var(--uvp-brand);
  }
}
</style>
