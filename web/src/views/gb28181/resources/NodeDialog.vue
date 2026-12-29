<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Message } from "@arco-design/web-vue";
import { RefreshCw } from "@lucide/vue";
import { createBusinessNodeCode } from "../cascade/businessGroupState";
import { folderOptions, saveTree, type Folder, type Kind } from "./directory";

const props = defineProps<{ kind: Kind; editing?: Folder; parentId: number; nodes: Folder[]; serverId?: string }>();
const emit = defineEmits<{ close: []; saved: [id: number] }>();
const name = ref(props.editing?.name || ""),
  code = ref(props.editing?.code || ""),
  parentId = ref(props.parentId);
const busy = ref(false),
  error = ref("");
const options = computed(() => folderOptions(props.nodes, props.editing?.id));
const parent = computed(() => props.nodes.find(n => n.id === parentId.value));
const business = computed(() => props.kind === "group");
const title = computed(() =>
  props.kind === "area" ? "自定义目录" : props.kind === "civil" ? "行政区划" : parent.value ? "虚拟组织" : "业务分组"
);
const typeCode = computed(() => (parent.value ? "216" : "215"));
function suggest() {
  const source = parent.value?.code || props.serverId || "";
  code.value = createBusinessNodeCode(
    source,
    parent.value ? "organization" : "group",
    [],
    props.nodes.map(n => n.code)
  );
}
watch(
  parentId,
  () => {
    if (!props.editing && business.value) suggest();
  },
  { immediate: true }
);
const warning = computed(() => {
  if (props.nodes.some(n => n.id !== props.editing?.id && n.parentId === parentId.value && n.name === name.value.trim()))
    return "同级目录名称已存在";
  if (props.kind === "area") return "";
  if (!code.value) return "请输入目录编码";
  if (business.value && (!/^\d{20}$/.test(code.value) || code.value.slice(10, 13) !== typeCode.value))
    return "请填写 20 位数字，第 11 至 13 位应为 " + typeCode.value;
  if (props.kind === "civil" && !/^(\d{2}|\d{4}|\d{6}|\d{8}|\d{9})$/.test(code.value))
    return "区划编码应为 2、4、6、8 或 9 位数字";
  if (props.nodes.some(n => n.id !== props.editing?.id && n.code === code.value)) return "编码已经被占用";
  return "";
});
async function submit() {
  if (!name.value.trim() || warning.value || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    const r = await saveTree({
      kind: props.kind,
      action: props.editing ? "edit" : "create",
      id: props.editing?.id,
      parentId: parentId.value || 0,
      name: name.value.trim(),
      code: code.value.trim()
    });
    Message.success(title.value + (props.editing ? "已更新" : "已创建"));
    emit("saved", r.id!);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "保存失败";
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <a-modal
    visible
    width="min(480px, 94vw)"
    :mask-closable="false"
    :closable="!busy"
    :esc-to-close="!busy"
    modal-class="uvp-system-dialog"
    :title="(editing ? '编辑' : '新建') + title"
    :ok-text="editing ? '保存' : '确认创建'"
    :ok-loading="busy"
    :ok-button-props="{ disabled: !name.trim() || !!warning }"
    @cancel="emit('close')"
    @before-ok="
      async () => {
        await submit();
        return false;
      }
    "
  >
    <a-form layout="vertical" :model="{ name, code, parentId }" @submit.prevent="submit">
      <a-form-item v-if="kind !== 'group' || parentId" :label="kind === 'group' ? '上级组织' : '上级目录'">
        <a-tree-select
          v-if="kind === 'area' || (!editing && kind === 'civil')"
          v-model="parentId"
          allow-search
          :data="[{ key: 0, title: '顶级目录', children: options }]"
          :virtual-list-props="{ height: 236 }"
          :default-expanded-keys="[0]"
          placeholder="顶级目录"
        />
        <a-input v-else :model-value="parent?.name || '顶级目录'" readonly />
      </a-form-item>
      <a-form-item :label="title + '名称'" required>
        <a-input
          v-model="name"
          allow-clear
          :max-length="80"
          show-word-limit
          :placeholder="'请输入' + title + '名称'"
          @press-enter="submit"
        />
      </a-form-item>
      <a-form-item v-if="kind !== 'area'" :label="business ? '国标编码' : '区划编码'" required>
        <a-input
          v-model="code"
          :disabled="!!editing"
          :max-length="business ? 20 : 9"
          :placeholder="business ? '请输入 20 位国标编码' : '请输入区划编码'"
        >
          <template v-if="business && !editing" #suffix
            ><a-tooltip content="重新生成编码"
              ><a-button type="text" size="small" aria-label="重新生成编码" @click="suggest"
                ><template #icon><RefreshCw :size="14" /></template></a-button></a-tooltip
          ></template>
        </a-input>
        <template #extra>{{
          editing
            ? "编码创建后不可修改"
            : business
              ? "第 11 至 13 位为 " + typeCode + "，末尾序号可调整。"
              : "省、市、区县、基层接入单位和街道分别使用 2、4、6、8、9 位编码。"
        }}</template>
      </a-form-item>
      <a-alert v-if="error || (warning && (name || code))" type="error">{{ error || warning }}</a-alert>
    </a-form>
  </a-modal>
</template>
