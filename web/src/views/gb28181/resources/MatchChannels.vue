<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref, shallowRef } from "vue";
import { useVirtualList } from "@vueuse/core";
import { listChannels, type ChannelVO } from "../device-mgmt/api";
import { readTree, saveTree, type Folder, type Directory } from "./directory";
const props = defineProps<{ folders: Folder[] }>();
const emit = defineEmits<{ done: [changed: number] }>();
type Candidate = Pick<ChannelVO, "id" | "deviceId" | "sharedOnly"> & { label: string };
const candidates = shallowRef<{ node: Folder; items: Candidate[] }[]>([]);
const count = computed(() => candidates.value.reduce((n, g) => n + g.items.length, 0));
const preview = computed(() =>
  candidates.value.flatMap(({ node, items }) => [
    { heading: true, label: node.name + " · " + node.code + "（" + items.length + "）" },
    ...items.map(item => ({ heading: false, label: item.label }))
  ])
);
const { list, containerProps, wrapperProps } = useVirtualList(preview, { itemHeight: 36, overscan: 8 });
const pending = ref(false),
  saving = ref(false),
  scanned = ref(0),
  total = ref(0),
  error = ref(""),
  changed = ref(0);
let closed = false;
onScopeDispose(() => {
  closed = true;
});
function occupied(data: Directory) {
  const civil = new Set(data.nodes.filter(n => n.kind === "civil" && !n.readOnly).map(n => n.id));
  const taken = new Set(
    data.links.filter(l => civil.has(l.nodeId)).map(l => (l.targetKind === "channel" ? "c" + l.targetId : "d" + l.targetId))
  );
  return (c: Pick<Candidate, "id" | "deviceId" | "sharedOnly">) =>
    taken.has("c" + c.id) || c.sharedOnly || taken.has("d" + data.deviceKeys?.[c.deviceId]);
}
async function scan() {
  pending.value = true;
  error.value = "";
  candidates.value = [];
  scanned.value = total.value = 0;
  try {
    const taken = occupied(await readTree());
    const byCode = new Map(props.folders.filter(n => n.code.length === 6).map(n => [n.code, n]));
    const groups = new Map<string, Candidate[]>();
    const seen = new Set<number>();
    for (let page = 1; !closed; page++) {
      const res = await listChannels({ page, pageSize: 100 });
      if (closed) return;
      if (res.code !== 0) throw Error();
      total.value = res.data.total;
      scanned.value += res.data.list.length;
      for (const c of res.data.list) {
        const id = /^\d{20}$/.test(c.channelId) ? c.channelId : undefined;
        const code = id?.slice(0, 6);
        if (!code || !byCode.has(code) || taken(c) || seen.has(c.id)) continue;
        seen.add(c.id);
        if (!groups.has(code)) groups.set(code, []);
        groups.get(code)!.push({
          id: c.id,
          deviceId: c.deviceId,
          label: (c.deviceAlias || c.deviceName || c.deviceId) + " / " + (c.alias || c.name || c.channelId)
        });
      }
      if (!res.data.list.length || page * 100 >= res.data.total) break;
    }
    candidates.value = [...groups].map(([code, items]) => ({ node: byCode.get(code)!, items }));
  } catch {
    error.value = "无法读取待关联通道，请重试。";
  } finally {
    pending.value = false;
  }
}
async function apply() {
  if (saving.value || pending.value || !count.value) return;
  saving.value = true;
  error.value = "";
  try {
    const taken = occupied(await readTree());
    for (const group of candidates.value) {
      const targets = group.items.filter(c => !taken(c)).map(c => c.id);
      for (let i = 0; i < targets.length; i += 500) {
        if (closed) return;
        const batch = targets.slice(i, i + 500);
        const result = await saveTree({
          action: "match",
          kind: "civil",
          id: group.node.id,
          targetKind: "channel",
          targets: batch
        });
        changed.value += result.assigned || 0;
      }
    }
    emit("done", changed.value);
  } catch {
    if (!closed) {
      await scan();
      if (!error.value) error.value = "已关联 " + changed.value + " 路，剩余通道请核对管理权限后重试。";
    }
  } finally {
    saving.value = false;
  }
}
onMounted(scan);
</script>
<template>
  <a-modal
    visible
    title="自动关联区划"
    modal-class="uvp-system-dialog"
    :ok-loading="saving"
    :ok-button-props="{ disabled: !count || pending }"
    ok-text="确认关联"
    :mask-closable="false"
    :esc-to-close="!saving"
    :closable="!saving"
    :cancel-button-props="{ disabled: saving }"
    @cancel="emit('done', changed)"
    @before-ok="
      async () => {
        await apply();
        return false;
      }
    "
  >
    <p>按国标编号前六位精确匹配已维护的区县。跳过已分配的设备和通道，确认后按区县分批保存。</p>
    <a-alert v-if="error" type="warning">{{ error }} <a-link v-if="!count" @click="scan">重新匹配</a-link></a-alert>
    <div v-if="pending" role="status" class="progress">
      <a-spin :size="16" /> 正在匹配通道{{ total ? " " + scanned + " / " + total : "…" }}
    </div>
    <template v-else>
      <strong v-if="!error || count">匹配到 {{ count }} 路通道</strong>
      <section v-if="count" v-bind="containerProps" aria-label="待关联通道">
        <div v-bind="wrapperProps">
          <div
            v-for="{ data, index } in list"
            :key="index"
            class="match-row"
            :class="{ heading: data.heading }"
            :title="data.label"
          >
            {{ data.label }}
          </div>
        </div>
      </section>
    </template>
  </a-modal>
</template>
<style scoped>
section {
  max-height: 43vh;
  margin-top: 10px;
  overflow: auto;
}
.progress {
  display: flex;
  gap: 8px;
  align-items: center;
}
.match-row {
  height: 36px;
  padding-inline: 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  line-height: 36px;
  color: var(--uvp-text-secondary);
  white-space: nowrap;
}
.heading {
  font-size: 14px;
  font-weight: 600;
  color: var(--uvp-text-primary);
  background: var(--uvp-list-toolbar-bg);
}
p {
  margin: 8px 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--uvp-text-secondary);
}
</style>
