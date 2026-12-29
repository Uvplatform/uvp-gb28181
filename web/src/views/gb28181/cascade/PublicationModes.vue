<script setup lang="ts">
import { Layers, List, MapPin, Network } from "@lucide/vue";
import { structures, type Structure } from "./publication";

defineProps<{ value: Structure; disabled?: boolean }>();
defineEmits<{ change: [mode: Structure] }>();
const icons = { flat: List, civil: MapPin, group: Network, both: Layers };
</script>
<template>
  <div role="group" aria-label="发布结构" class="structure-tabs">
    <a-tooltip v-for="mode in structures" :key="mode.key" :content="mode.hint">
      <button
        type="button"
        :disabled="disabled"
        :data-mode="mode.key"
        :aria-pressed="value === mode.key"
        @click="$emit('change', mode.key)"
      >
        <component :is="icons[mode.key]" :size="15" />{{ mode.label }}
      </button>
    </a-tooltip>
  </div>
</template>
<style scoped>
.structure-tabs {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 2px;
  padding: 3px;
  background: var(--uvp-dialog-control-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 9px;
}
button {
  display: inline-flex;
  flex: auto;
  gap: 5px;
  align-items: center;
  justify-content: center;
  padding: 7px 11px;
  font-size: 13px;
  font-weight: 500;
  color: var(--uvp-text-secondary);
  white-space: nowrap;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 6px;
}
button:disabled {
  cursor: default;
}
button:enabled:hover,
button[aria-pressed="true"] {
  color: var(--uvp-brand-strong);
  background: var(--uvp-brand-soft);
}
button[aria-pressed="true"] {
  font-weight: 600;
}

@media (width <= 660px) {
  button {
    flex-basis: 45%;
  }
}
</style>
