<script setup lang="ts">
import { ref, computed } from "vue";
import { Message, Modal } from "@arco-design/web-vue";
import { HardDrive, Server, Database, Cloud, PlugZap } from "@lucide/vue";
import { types, modes, saveStorage, bindPlans, type Overview, type Pool, type Policy, type Plan } from "./api";
const props = defineProps<{ data: Overview }>();
const emit = defineEmits<{ saved: [kind: string, id: number] }>();
const visible = ref(false),
  busy = ref(false),
  tested = ref(false);
const kind = ref(""),
  ids = ref<number[]>([]);
const blankPool = () => ({
  id: 0,
  type: 2,
  name: "",
  path: "video/",
  cap: 10,
  limit: 85,
  endpoint: "",
  bucket: "",
  region: "us-east-1",
  address: "Path-style",
  accessKey: "",
  secret: ""
});
const pool = ref(blankPool());
const blankPolicy = (): Policy => ({ id: 0, name: "", mode: 3, local: 0, remote: 0, ld: 3, rd: 30, delay: 1 });
const policy = ref(blankPolicy());
const plan = ref<Plan>({ id: 0, name: "", policy: 0, slice: 0 });
const remote = computed(() => props.data.pools.filter(p => p.type >= 2));
const local = computed(() => props.data.pools.filter(p => p.type < 2));
const affected = computed(() => props.data.plans.filter(p => p.policy === policy.value.id));
const title = computed(
  () =>
    ({
      pool: pool.value.id ? "编辑资源" : "添加资源",
      policy: policy.value.id ? "编辑策略" : "新建策略",
      bind: "关联录像计划",
      plan: "录像存储设置"
    })[kind.value]
);
function show(k: string) {
  kind.value = k;
  visible.value = true;
  tested.value = false;
}
function editPool(p?: Pool) {
  pool.value = { ...blankPool(), ...p };
  show("pool");
}
function changeType(i: number) {
  if (pool.value.id) return;
  const { name, cap, limit } = pool.value;
  pool.value = {
    ...blankPool(),
    type: i,
    name,
    cap,
    limit,
    path: i < 2 ? "" : "video/",
    region: i === 3 ? "cn-hangzhou" : "us-east-1",
    endpoint: i === 3 ? "https://oss-cn-hangzhou.aliyuncs.com" : ""
  };
  tested.value = false;
}
function editPolicy(p?: Policy, target?: Pool) {
  policy.value = p
    ? { ...p }
    : {
        ...blankPolicy(),
        local: target && target.type < 2 ? target.id : 0,
        remote: target && target.type >= 2 ? target.id : remote.value[0]?.id || 0,
        mode: (target && target.type < 2) || !remote.value.length ? 0 : 3
      };
  if (!policy.value.ld) policy.value.ld = 3;
  if (!policy.value.rd) policy.value.rd = 30;
  show("policy");
}
function bind(p: Policy) {
  policy.value = { ...p };
  ids.value = [];
  show("bind");
}
function editPlan(p: Plan) {
  plan.value = { ...p };
  show("plan");
}
defineExpose({ editPool, editPolicy, bind, editPlan });
async function save(test = false) {
  if (busy.value) return;
  busy.value = true;
  try {
    let id = 0;
    if (kind.value === "pool") {
      const saved = await saveStorage<Pool>(test ? "test" : "pools", pool.value);
      if (test) {
        tested.value = true;
        Message.success({ id: "storage-editor", content: "写入、回读和删除测试通过" });
        return;
      }
      if (!pool.value.id) id = saved.id;
    } else if (kind.value === "policy") {
      const saved = await saveStorage<Policy>("policies", policy.value);
      if (!policy.value.id) id = saved.id;
    } else if (kind.value === "bind") {
      await bindPlans(props.data.plans.filter(p => ids.value.includes(p.id)).map(p => ({ ...p, policy: policy.value.id })));
    } else await bindPlans([plan.value]);
    visible.value = false;
    if (!id) Message.success({ id: "storage-editor", content: "已保存" });
    emit("saved", kind.value, id);
  } catch {
    // The HTTP client reports a sanitized message. Avoid logging a request with credentials.
    if (test) tested.value = false;
  } finally {
    busy.value = false;
  }
}
function confirm() {
  if (kind.value === "policy" && policy.value.id) {
    Modal.confirm({
      title: "修改存储策略",
      content: "所有关联计划后续产生的录像将使用新设置，已入库的录像继续执行原策略。",
      onOk: () => save()
    });
  } else void save();
}
</script>
<template>
  <a-drawer
    class="uvp-system-drawer"
    body-class="uvp-system-dialog__body"
    v-model:visible="visible"
    :title="title"
    width="min(520px,100vw)"
    :mask-closable="!busy"
    :closable="!busy"
    :esc-to-close="!busy"
    @close="pool = blankPool()"
  >
    <div class="storage-editor">
      <fieldset :disabled="busy">
        <template v-if="kind === 'pool'">
          <b>存储类型</b>
          <div class="choices">
            <button
              v-for="(name, i) in types"
              :key="i"
              :disabled="!!pool.id && pool.type !== i"
              :class="{ selected: pool.type === i }"
              @click="changeType(i)"
            >
              <component :is="[HardDrive, Server, Database, Cloud][i]" :size="20" />{{ name }}
            </button>
          </div>
          <div @input="tested = false" @change="tested = false">
            <label>资源名称<input v-model.trim="pool.name" maxlength="100" placeholder="例如：园区录像备份" /></label>
            <template v-if="pool.type >= 2">
              <label
                >服务地址 Endpoint<input
                  v-model.trim="pool.endpoint"
                  :disabled="!!pool.id"
                  placeholder="https://minio.example.com"
              /></label>
              <div class="two">
                <label>地域 Region<input v-model.trim="pool.region" :disabled="!!pool.id" /></label
                ><label>存储桶 Bucket<input v-model.trim="pool.bucket" :disabled="!!pool.id" /></label>
              </div>
              <div class="two">
                <label>对象前缀<input v-model.trim="pool.path" :disabled="!!pool.id" /></label
                ><label v-if="pool.type === 2"
                  >寻址方式<select v-model="pool.address" :disabled="!!pool.id">
                    <option>Path-style</option>
                    <option>Virtual-hosted</option>
                  </select></label
                >
              </div>
              <label
                >Access Key ID<input
                  v-model.trim="pool.accessKey"
                  autocomplete="off"
                  :placeholder="pool.id ? '留空沿用原凭据' : '请输入访问密钥 ID'"
              /></label>
              <label
                >Access Key Secret<input
                  type="password"
                  v-model="pool.secret"
                  autocomplete="new-password"
                  :placeholder="pool.id ? '留空沿用原凭据' : '请输入访问密钥'"
              /></label>
            </template>
            <template v-else>
              <label
                >{{ pool.type ? "NAS 挂载目录" : "本地目录"
                }}<input v-model.trim="pool.path" :disabled="!!pool.id" placeholder="/mnt/video"
              /></label>
              <small>填写 UVP 后端可读写的已有绝对路径。ZLM 先在原节点录制，封片后复制到该目录的 uvp-storage 子目录。</small>
            </template>
            <div class="two">
              <label>统计配额（TB）<input type="number" v-model.number="pool.cap" min="0.001" step="0.1" /></label
              ><label>告警阈值（%）<input type="number" v-model.number="pool.limit" min="1" max="100" /></label>
            </div>
          </div>
          <small>配额用于告警。测试会写入、校验并删除一个临时文件。保存时再次验证。</small>
          <a-button :loading="busy" @click="save(true)"
            ><template #icon><PlugZap :size="16" /></template>{{ tested ? "测试通过，重新测试" : "测试连接" }}</a-button
          >
        </template>
        <template v-if="kind === 'policy'">
          <label>策略名称<input v-model.trim="policy.name" placeholder="例如：重点区域长期留存" maxlength="100" /></label>
          <div class="choices modes">
            <button v-for="(name, i) in modes" :key="i" :class="{ selected: policy.mode === i }" @click="policy.mode = i">
              {{ name }}<small>{{ ["仅保留本地录像", "校验后释放临时文件", "立即上传，分别保留", "延迟迁移到远端"][i] }}</small>
            </button>
          </div>
          <div v-if="policy.mode !== 1" class="two">
            <label
              >本地存储<select v-model="policy.local">
                <option :value="0">原媒体节点</option>
                <option v-for="p in local" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select></label
            ><label>本地保留（天）<input type="number" v-model.number="policy.ld" min="1" /></label>
          </div>
          <template v-if="policy.mode !== 0">
            <div class="two">
              <label
                >对象存储<select v-model="policy.remote">
                  <option :value="0" disabled>请选择资源</option>
                  <option v-for="p in remote" :key="p.id" :value="p.id">{{ p.name }}</option>
                </select></label
              ><label>远端保留（天）<input type="number" v-model.number="policy.rd" min="1" /></label>
            </div>
            <a-alert v-if="!remote.length" type="warning">请先添加 S3 或 OSS 存储资源。</a-alert></template
          >
          <label v-if="policy.mode === 3"
            >录像结束多少天后开始迁移<input type="number" min="0" v-model.number="policy.delay"
          /></label>
          <div class="preview">
            <b>录像生命周期</b>
            <template v-for="(days, i) in [policy.ld, policy.rd]" :key="i">
              <div v-if="policy.mode !== 1 - i" class="life">
                {{ i ? "远端" : "本地"
                }}<span
                  ><i
                    :style="{
                      background: i ? '#11b2a7' : '#367cf7',
                      marginLeft: i && policy.mode === 3 ? (100 * policy.delay) / policy.rd + '%' : '0',
                      width:
                        (policy.mode < 2
                          ? 100
                          : (100 * (days - (i && policy.mode === 3 ? policy.delay : 0))) / Math.max(policy.ld, policy.rd)) + '%'
                    }" /></span
                >{{ days }} 天
              </div></template
            >
            <small>保留期从录像结束起算。迁移校验失败时保留源文件并重试。到期后自动清理。</small>
          </div>
        </template>
        <template v-if="kind === 'bind'"
          ><b>{{ policy.name }}</b
          ><small>勾选要应用策略的计划，覆盖原策略并保留切片设置。只影响后续录像。</small>
          <a-empty v-if="!data.plans.length" description="当前部门还没有录像计划" />
          <label v-for="p in data.plans" :key="p.id" class="pick"
            ><input type="checkbox" v-model="ids" :value="p.id" :disabled="p.policy === policy.id" />{{ p.name
            }}<small>{{ data.policies.find(o => o.id === p.policy)?.name || "原保留规则" }}</small></label
          >
          <small v-if="affected.length">已关联 {{ affected.length }} 个计划，可在录像计划中解除关联。</small>
        </template>
        <template v-if="kind === 'plan'"
          ><b>{{ plan.name }}</b
          ><label
            >存储策略<select v-model="plan.policy">
              <option :value="0">不绑定，使用原保留规则</option>
              <option v-for="p in data.policies" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select></label
          >
          <label
            >录像切片时长<select v-model="plan.slice">
              <option :value="0">跟随媒体节点</option>
              <option v-for="n in [1, 5, 10, 15, 30, 60]" :key="n" :value="n">{{ n }} 分钟</option>
            </select></label
          >
          <small>策略对后续新录像生效，优先于计划保存天数。切片时长从下次启动录制生效。</small></template
        >
      </fieldset>
    </div>
    <template #footer
      ><a-space
        ><a-button :disabled="busy" @click="visible = false">取消</a-button
        ><a-button
          type="primary"
          :loading="busy"
          :disabled="(kind === 'bind' && !ids.length) || (kind === 'pool' && !tested)"
          @click="confirm"
          >{{ kind === "bind" ? "确认关联" : "保存" }}</a-button
        ></a-space
      ></template
    >
  </a-drawer>
</template>
<style scoped>
fieldset {
  min-width: 0;
  padding: 0;
  color: var(--color-text-1);
  border: none;
}
.choices,
.two {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin: 12px 0 18px;
}
.two,
.modes {
  grid-template-columns: repeat(2, minmax(0, 1fr));
  margin-bottom: 0;
}
.choices button {
  display: grid;
  gap: 8px;
  justify-items: center;
  padding: 12px 2px;
  font: inherit;
  font-size: 13px;
  color: inherit;
  cursor: pointer;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}
button.selected {
  color: rgb(var(--primary-6));
  background: var(--color-primary-light-1);
  border-color: rgb(var(--primary-6));
}
button:disabled,
input:disabled,
select:disabled {
  cursor: not-allowed;
  opacity: 0.65;
}
label {
  display: grid;
  gap: 7px;
  margin: 0 0 14px;
  font-size: 13px;
}
input,
select {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  height: 36px;
  padding: 0 9px;
  font: inherit;
  color: var(--color-text-1);
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 7px;
}
small {
  display: block;
  margin: 10px 0 16px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--color-text-3);
}
.choices small,
.preview small,
.pick small {
  margin: 0;
}
.pick,
.life {
  display: flex;
  gap: 10px;
  align-items: center;
  margin: 13px 0;
}
.pick input {
  width: 16px;
  height: 16px;
}
.pick small {
  margin-left: auto;
}
.preview,
.pick {
  padding: 14px;
  background: var(--color-fill-1);
  border-radius: 9px;
}
.life span {
  flex: 1;
  overflow: hidden;
  background: var(--color-fill-3);
  border-radius: 6px;
}
.life i {
  display: block;
  height: 8px;
}
.modes button {
  justify-items: start;
  padding: 12px;
}
</style>
