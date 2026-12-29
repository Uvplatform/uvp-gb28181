<script setup lang="ts">
import { useDeviceStatusLabel } from "../useDeviceStatusDict";
defineProps<{ status: number }>();
const statusLabel = useDeviceStatusLabel();
</script>
<template>
  <span class="resource-status" :class="{ online: status === 1 }">{{ statusLabel(status === 1) }}</span>
</template>
<style scoped lang="scss">
.resource-status {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  color: var(--uvp-text-secondary);
  white-space: nowrap;
  &::before {
    width: 8px;
    height: 8px;
    content: "";
    background: var(--uvp-danger);
    border-radius: 50%;
  }
  &.online {
    color: var(--uvp-text-primary);
    &::before {
      background: var(--uvp-success);
    }
  }
}
</style>
