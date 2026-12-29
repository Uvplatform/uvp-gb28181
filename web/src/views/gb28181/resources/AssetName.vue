<script setup lang="ts">
import { assetName, assetCode, type Asset } from "./directory";
defineProps<{ row: Asset }>();
</script>
<template>
  <div class="asset">
    <span :title="assetName(row)">{{ assetName(row) }}</span>
    <small>{{ assetCode(row) }}</small>
  </div>
</template>
<style scoped lang="scss">
.asset {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  font-size: 13px;
  font-weight: 550;
  line-height: 1.35;
  color: var(--uvp-text-primary);
  text-align: left;
  span,
  small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  small {
    font:
      11px/1.35 ui-monospace,
      SFMono-Regular,
      Consolas,
      monospace;
    color: var(--uvp-text-tertiary);
  }
}
</style>
