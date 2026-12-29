<script setup lang="ts">
import { Camera, Cctv } from "@lucide/vue";
import type { AssetKind } from "../device-mgmt/api";

defineProps<{
  modelValue: AssetKind;
  counts?: Record<AssetKind, number>;
  disabled?: boolean;
}>();
const emit = defineEmits<{ "update:modelValue": [kind: AssetKind] }>();
</script>

<template>
  <div class="segmented asset-kind-switch" role="group" aria-label="资产类型">
    <button
      type="button"
      data-asset-kind="device"
      :disabled="disabled"
      :aria-pressed="modelValue === 'device'"
      :class="{ active: modelValue === 'device' }"
      @click="emit('update:modelValue', 'device')"
    >
      <Cctv :size="14" aria-hidden="true" />
      <span>设备</span><span v-if="counts">{{ counts.device }}</span>
    </button>
    <button
      type="button"
      data-asset-kind="channel"
      :disabled="disabled"
      :aria-pressed="modelValue === 'channel'"
      :class="{ active: modelValue === 'channel' }"
      @click="emit('update:modelValue', 'channel')"
    >
      <Camera :size="14" aria-hidden="true" />
      <span>通道</span><span v-if="counts">{{ counts.channel }}</span>
    </button>
  </div>
</template>

<style scoped lang="scss">
.segmented {
  display: inline-flex;
  flex: 0 0 auto;
  gap: 2px;
  padding: 3px;
  background: var(--uvp-list-toolbar-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 10px;
  box-shadow: var(--uvp-search-secondary-btn-shadow);
}
.segmented button {
  min-width: 52px;
  height: 30px;
  padding: 0 12px;
  font-size: 12px;
  line-height: 30px;
  color: var(--uvp-text-secondary);
  white-space: nowrap;
  background: transparent;
  border: 0;
  border-radius: 8px;
}
.segmented button.active {
  font-weight: 620;
  color: var(--uvp-brand);
  background: var(--uvp-brand-soft);
}
.asset-kind-switch button {
  display: inline-flex;
  gap: 5px;
  align-items: center;
  justify-content: center;
  line-height: normal;
}
.asset-kind-switch button:not(:disabled) {
  cursor: pointer;
}
.asset-kind-switch button:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}

@media (width <= 640px) {
  .asset-kind-switch button {
    gap: 4px;
    padding-inline: 7px;
  }
  .asset-kind-switch svg {
    display: none;
  }
}
</style>
