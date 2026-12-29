<script setup lang="ts">
import { nextTick, ref, shallowRef } from "vue";
import { useRouter } from "vue-router";
import { Message } from "@arco-design/web-vue";
import AssignmentDrawer, {
  type AssignmentDepartment,
  type AssignmentDeviceBrief
} from "../device-assignment/components/AssignmentDrawer.vue";
import ShareDrawer from "../device-assignment/components/ShareDrawer.vue";
import OperationResultDrawer from "../device-assignment/components/OperationResultDrawer.vue";
import {
  applyPermissionWorkbenchAssignments,
  applyPermissionWorkbenchGrants,
  queryPermissionWorkbenchGrants,
  resolvePermissionWorkbenchDevices,
  type AssignmentResult,
  type GrantApplyResult,
  type GrantTarget
} from "../device-assignment/api";
import { assetName, type Asset, type Folder } from "./directory";

defineProps<{ departments: AssignmentDepartment[] }>();
const emit = defineEmits<{ done: [result: AssignmentResult | GrantApplyResult] }>();
const router = useRouter();
const assign = ref(false),
  legacy = ref(false),
  resultVisible = ref(false);
const kind = ref<"grant" | "assignment">("assignment");
const devices = ref<AssignmentDeviceBrief[]>([]);
const source = ref<Folder>();
const result = shallowRef<AssignmentResult | GrantApplyResult | null>(null);
const targetDept = ref(0),
  grantContext = ref<{ mode: "add" | "remove"; targets: GrantTarget[] }>();
async function open(mode: "transfer" | "legacy", items: Asset[], node?: Folder) {
  source.value = node;
  devices.value = items.map(r => ({ id: r.id, deviceId: r.deviceId, ownerDeptId: r.ownerDeptId || 0, name: assetName(r) }));
  await nextTick();
  if (mode === "legacy") legacy.value = true;
  else assign.value = true;
}
function finish(data: AssignmentResult | GrantApplyResult) {
  result.value = data;
  resultVisible.value = true;
  emit("done", data);
}
function assigned(data: AssignmentResult, id: number) {
  kind.value = "assignment";
  targetDept.value = id;
  finish(data);
}
function shared(data: GrantApplyResult, ctx: { mode: "add" | "remove"; targets: GrantTarget[] }) {
  kind.value = "grant";
  grantContext.value = ctx;
  finish(data);
}
async function retry() {
  const ids = result.value?.results.filter(r => r.status === "failed").map(r => r.deviceId) || [];
  if (!ids.length) return;
  try {
    if (kind.value === "grant" && grantContext.value) {
      const latest = await queryPermissionWorkbenchGrants(ids);
      const items = latest.data.devices.map(d => ({ deviceId: d.deviceId, expectedRevision: d.revision }));
      if (items.length !== ids.length) throw Error("部分设备已不可用，请刷新后重新选择");
      const r = await applyPermissionWorkbenchGrants({ items, ...grantContext.value });
      finish(r.data);
    } else {
      const latest = await resolvePermissionWorkbenchDevices(ids);
      const items = latest.data.devices.map(d => ({ deviceId: d.id, expectedOwnerDeptId: d.ownerDeptId }));
      if (items.length !== ids.length) throw Error("部分设备已不可用，请刷新后重新选择");
      const r = await applyPermissionWorkbenchAssignments({ items, targetDeptId: targetDept.value });
      finish(r.data);
    }
  } catch (e) {
    Message.error(e instanceof Error ? e.message : "重试失败");
  }
}
function logs() {
  void router.push({ path: "/system/log", query: { module: "GB28181设备管理", path: "permission-workbench" } });
}
defineExpose({ open });
</script>
<template>
  <AssignmentDrawer
    v-model:visible="assign"
    :mode="source ? 'department' : 'devices'"
    :devices="devices"
    :departments="departments"
    :source-dept-id="source?.id"
    :source-dept-name="source?.name"
    :source-direct-count="source?.directCount"
    :source-subtree-count="source?.devices"
    @submitted="assigned"
  />
  <ShareDrawer v-model:visible="legacy" :devices="devices" @submitted="shared" />
  <OperationResultDrawer v-model:visible="resultVisible" :kind="kind" :result="result" @retry="retry" @view-log="logs" />
</template>
