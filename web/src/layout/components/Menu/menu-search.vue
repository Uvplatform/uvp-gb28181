<template>
  <div class="menu-search">
    <div class="field">
      <Search :size="16" />
      <input
        ref="input"
        v-model="query"
        :aria-label="t('menu.search-menu')"
        :placeholder="t('menu.search-menu')"
        autocomplete="off"
        @keydown="onKey"
      />
      <button v-if="query" type="button" :aria-label="t('menu.clear-search')" @click="clear"><X :size="16" /></button>
      <kbd v-else>/</kbd>
    </div>
  </div>
  <div v-if="query.trim()" ref="results" class="menu-matches">
    <button
      v-for="(item, index) in matches"
      :key="item.path"
      type="button"
      :class="{ focused: index === focusIndex }"
      @pointermove="focusIndex = index"
      @focus="focusIndex = index"
      @click="choose(item.path)"
    >
      {{ item.title }}
      <small>{{ item.group || t("menu.shortcuts") }}</small>
    </button>
    <div v-if="!matches.length" role="status">{{ t("menu.no-matching-menu") }}</div>
  </div>
</template>

<script setup lang="ts">
import { Search, X } from "@lucide/vue";
import { useEventListener } from "@vueuse/core";
import { useI18n } from "vue-i18n";
import { computed, ref, watch } from "vue";
import { type buildSidebar, searchSidebar } from "./sidebar";

const props = defineProps<{ sidebar: ReturnType<typeof buildSidebar> }>();
const emit = defineEmits<{ select: [path: string] }>();
const query = defineModel<string>({ required: true });
const { t } = useI18n();
const input = ref<HTMLInputElement>();
const results = ref<HTMLElement>();
const focusIndex = ref(0);
const matches = computed(() => searchSidebar(props.sidebar, query.value, key => t(`menu.${key}`)));

watch(
  matches,
  () => {
    focusIndex.value = 0;
    results.value?.firstElementChild?.scrollIntoView({ block: "nearest" });
  },
  { flush: "post" }
);

function clear() {
  query.value = "";
  input.value?.blur();
}

function choose(path: string) {
  clear();
  emit("select", path);
}

function onKey(event: KeyboardEvent) {
  if (event.isComposing) return;
  if (event.key === "Escape") return clear();
  const count = matches.value.length;
  if (!count) return;
  if (event.key === "Enter") return choose(matches.value[focusIndex.value].path);
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  event.preventDefault();
  focusIndex.value = (focusIndex.value + (event.key === "ArrowDown" ? 1 : -1) + count) % count;
  results.value?.children[focusIndex.value]?.scrollIntoView({ block: "nearest" });
}

useEventListener(window, "keydown", event => {
  if (event.key !== "/" || event.isComposing || event.defaultPrevented || event.ctrlKey || event.altKey || event.metaKey) return;
  if (
    event.target instanceof HTMLElement &&
    (event.target.isContentEditable || event.target.closest("input,textarea,select,[role=textbox]"))
  )
    return;
  if (
    document.fullscreenElement ||
    Array.from(document.querySelectorAll<HTMLElement>(".arco-modal-wrapper, .arco-drawer-wrapper")).some(
      el => el.offsetWidth && !el.contains(input.value ?? null)
    )
  )
    return;
  event.preventDefault();
  input.value?.focus();
  input.value?.select();
});
</script>

<style lang="scss" scoped>
.menu-search {
  position: sticky;
  top: 0;
  z-index: 2;
  padding: 4px 18px 10px 14px;
  background: var(--uvp-navigation-bg);
}
.field {
  display: flex;
  gap: 8px;
  align-items: center;
  height: 34px;
  padding: 0 10px;
  font-size: 13px;
  color: var(--color-text-3);
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;

  &:focus-within {
    border-color: rgb(var(--primary-5));
  }

  input {
    flex: 1;
    min-width: 0;
    padding: 0;
    font: inherit;
    color: var(--color-text-1);
    outline: none;
    background: transparent;
    border: none;
    &::placeholder {
      color: var(--color-text-3);
    }
  }

  kbd {
    padding: 0 5px;
    font-size: 12px;
    line-height: 18px;
    background: var(--color-fill-1);
    border: 1px solid var(--color-border-2);
    border-radius: 4px;
  }
}

button {
  display: flex;
  padding: 0;
  color: inherit;
  cursor: pointer;
  background: transparent;
  border: none;
}
.menu-matches {
  padding: 0 18px 12px 14px;
  color: var(--color-text-2);

  > div {
    padding: 22px 0;
    text-align: center;
  }

  button {
    flex-direction: column;
    gap: 3px;
    width: 100%;
    padding: 9px 12px;
    font-size: 14px;
    text-align: left;
    overflow-wrap: anywhere;
    scroll-margin-top: 50px;
    border-radius: 8px;

    small {
      color: var(--color-text-3);
    }

    &.focused {
      color: var(--uvp-brand-strong);
      background: var(--color-primary-light-1);
    }
  }
}
</style>
