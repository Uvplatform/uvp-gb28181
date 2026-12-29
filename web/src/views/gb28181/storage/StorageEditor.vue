<script setup lang="ts">
import { ref, computed, watch } from "vue";
import SNumberField from "@/components/s-number-field/index.vue";
import { Message, Modal } from "@arco-design/web-vue";
import { HardDrive, Server, Database, Cloud, Network, PlugZap } from "@lucide/vue";
import {
  NFS,
  isObjectStore,
  isFileStore,
  types,
  modes,
  saveStorage,
  bindPlans,
  type Overview,
  type Pool,
  type Policy,
  type Plan
} from "./api";
const props = defineProps<{ data: Overview }>();
const emit = defineEmits<{ saved: [kind: string, id: number] }>();
const visible = ref(false),
  busy = ref(false),
  tested = ref(false);
const testing = ref(false);
const kind = ref(""),
  ids = ref<number[]>([]);
const blankPool = () => ({
  nfs: { version: 4, mountPort: null as number | null, reservedPort: false },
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
watch(pool, () => (tested.value = false), { deep: true, flush: "sync" });
const mountPortField = ref<InstanceType<typeof SNumberField>>();
const capacityField = ref<InstanceType<typeof SNumberField>>();
const thresholdField = ref<InstanceType<typeof SNumberField>>();
const localField = ref<InstanceType<typeof SNumberField>>();
const remoteField = ref<InstanceType<typeof SNumberField>>();
const delayField = ref<InstanceType<typeof SNumberField>>();
const numberError = computed(() =>
  [mountPortField, capacityField, thresholdField, localField, remoteField, delayField].some(field => field.value?.error)
);
const blankPolicy = (): Policy => ({ id: 0, name: "", mode: 3, local: 0, remote: 0, ld: 3, rd: 30, delay: 1 });
const policy = ref(blankPolicy());
const plan = ref<Plan>({ id: 0, name: "", policy: 0, slice: 0 });
const remote = computed(() => props.data.pools.filter(p => isObjectStore(p.type)));
const local = computed(() => props.data.pools.filter(p => isFileStore(p.type)));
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
  pool.value = { ...blankPool(), ...p, nfs: p?.nfs ? { ...p.nfs, mountPort: p.nfs.mountPort || null } : blankPool().nfs };
  show("pool");
}
function changeType(value: string | number | boolean) {
  if (pool.value.id) return;
  const i = Number(value);
  const { name, cap, limit } = pool.value;
  pool.value = {
    ...blankPool(),
    type: i,
    name,
    cap,
    limit,
    path: isFileStore(i) ? "" : "video/",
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
        local: target && isFileStore(target.type) ? target.id : 0,
        remote: target && isObjectStore(target.type) ? target.id : remote.value[0]?.id || 0,
        mode: (target && isFileStore(target.type)) || !remote.value.length ? 0 : 3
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
  if (busy.value || numberError.value) return;
  busy.value = true;
  testing.value = test;
  try {
    let id = 0;
    if (kind.value === "pool") {
      const p = pool.value;
      const saved = await saveStorage<Pool>(test ? "test" : "pools", {
        ...p,
        nfs: p.type === NFS ? { ...p.nfs, mountPort: p.nfs.version === 3 ? p.nfs.mountPort || 0 : 0 } : undefined,
        nfsHealth: undefined,
        name: p.name.trim(),
        endpoint: p.endpoint.trim(),
        region: isObjectStore(p.type) ? p.region.trim() : "",
        address: isObjectStore(p.type) ? p.address : "",
        bucket: p.bucket.trim(),
        path: p.path.trim(),
        accessKey: p.accessKey.trim()
      });
      if (test) {
        tested.value = true;
        Message.success({ id: "storage-editor", content: "写入、回读和删除测试通过" });
        return;
      }
      if (!pool.value.id) id = saved.id;
    } else if (kind.value === "policy") {
      const saved = await saveStorage<Policy>("policies", { ...policy.value, name: policy.value.name.trim() });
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
    busy.value = testing.value = false;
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
    unmount-on-close
    :mask-closable="!busy"
    :closable="!busy"
    :esc-to-close="!busy"
    @close="pool = blankPool()"
  >
    <a-form
      class="uvp-system-form storage-editor"
      layout="vertical"
      :model="kind === 'pool' ? pool : kind === 'plan' ? plan : policy"
      :disabled="busy"
    >
      <template v-if="kind === 'pool'">
        <a-form-item label="存储类型">
          <a-radio-group
            class="choices pool-types"
            type="button"
            :model-value="pool.type"
            :disabled="!!pool.id"
            @change="changeType"
          >
            <a-radio v-for="i in [0, 1, NFS, 2, 3]" :key="i" :value="i">
              <span class="choice"
                ><component :is="[HardDrive, Server, Database, Cloud, Network][i]" :size="15" />{{ types[i] }}</span
              >
            </a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item label="资源名称" required
          ><a-input v-model="pool.name" :max-length="100" allow-clear placeholder="例如：园区录像备份"
        /></a-form-item>
        <template v-if="pool.type === NFS">
          <a-form-item label="NFS 服务器" required>
            <a-input v-model="pool.endpoint" :disabled="!!pool.id" allow-clear placeholder="IP 或域名，默认端口 2049" />
          </a-form-item>
          <a-form-item label="共享路径" required>
            <a-input v-model="pool.path" :disabled="!!pool.id" allow-clear placeholder="例如 /video" />
            <template #extra>填写服务器导出的路径，UVP 直接连接并写入 uvp-storage 子目录，无需预先挂载。</template>
          </a-form-item>
          <div class="two">
            <a-form-item label="协议版本" required>
              <a-select v-model="pool.nfs.version" :disabled="!!pool.id">
                <a-option :value="4">NFSv4（自动协商）</a-option>
                <a-option :value="3">NFSv3</a-option>
              </a-select>
            </a-form-item>
            <a-form-item v-if="pool.nfs.version === 3" label="mountd 端口">
              <s-number-field
                ref="mountPortField"
                v-model="pool.nfs.mountPort"
                :min="1"
                :max="65535"
                :disabled="busy || !!pool.id"
                placeholder="由 rpcbind 查询"
              />
            </a-form-item>
          </div>
          <a-form-item>
            <a-checkbox v-model="pool.nfs.reservedPort" :disabled="!!pool.id">使用保留源端口（小于 1024）</a-checkbox>
            <template #extra>请在服务端允许 UVP 主机通过 AUTH_SYS 读写。仅在服务端要求时勾选，需有低端口绑定权限。</template>
          </a-form-item>
        </template>
        <template v-else-if="isObjectStore(pool.type)">
          <a-form-item label="服务地址 Endpoint" required
            ><a-input v-model="pool.endpoint" :disabled="!!pool.id" allow-clear placeholder="https://minio.example.com"
          /></a-form-item>
          <div class="two">
            <a-form-item label="地域 Region" required
              ><a-input v-model="pool.region" :disabled="!!pool.id" allow-clear placeholder="请输入地域"
            /></a-form-item>
            <a-form-item label="存储桶 Bucket" required
              ><a-input v-model="pool.bucket" :disabled="!!pool.id" allow-clear placeholder="请输入存储桶名称"
            /></a-form-item>
          </div>
          <div :class="{ two: pool.type === 2 }">
            <a-form-item label="对象前缀"
              ><a-input v-model="pool.path" :disabled="!!pool.id" allow-clear placeholder="例如：video/"
            /></a-form-item>
            <a-form-item v-if="pool.type === 2" label="寻址方式">
              <a-select v-model="pool.address" :disabled="!!pool.id">
                <a-option value="Path-style">Path-style</a-option>
                <a-option value="Virtual-hosted">Virtual-hosted</a-option>
              </a-select>
            </a-form-item>
          </div>
          <a-form-item label="Access Key ID" :required="!pool.id">
            <a-input
              v-model="pool.accessKey"
              allow-clear
              autocomplete="off"
              :placeholder="pool.id ? '留空沿用原凭据' : '请输入访问密钥 ID'"
            />
          </a-form-item>
          <a-form-item label="Access Key Secret" :required="!pool.id">
            <a-input-password
              v-model="pool.secret"
              allow-clear
              autocomplete="new-password"
              :placeholder="pool.id ? '留空沿用原凭据' : '请输入访问密钥'"
            />
          </a-form-item>
        </template>
        <template v-else>
          <a-form-item :label="pool.type ? 'NAS 挂载目录' : '本地目录'" required>
            <a-input v-model="pool.path" :disabled="!!pool.id" allow-clear placeholder="/mnt/video" />
            <template #extra
              >填写 UVP 后端可读写的已有绝对路径。ZLM 先在原节点录制，封片后复制到该目录的 uvp-storage 子目录。</template
            >
          </a-form-item>
        </template>
        <div class="two" @input="tested = false">
          <a-form-item label="统计配额（TB）" required
            ><s-number-field
              ref="capacityField"
              v-model="pool.cap"
              :integer="false"
              :min="0.001"
              :max="1000000"
              :disabled="busy"
              required
          /></a-form-item>
          <a-form-item label="告警阈值（%）" required
            ><s-number-field ref="thresholdField" v-model="pool.limit" :max="100" :disabled="busy" required
          /></a-form-item>
        </div>
        <small>配额用于告警。保存前请先测试连接，系统会写入、校验并删除一个临时文件。保存时再次验证。</small>
      </template>
      <template v-else-if="kind === 'policy'">
        <a-form-item label="策略名称" required
          ><a-input v-model="policy.name" allow-clear placeholder="例如：重点区域长期留存" :max-length="100"
        /></a-form-item>
        <a-form-item label="存储模式" required>
          <a-radio-group class="choices" type="button" v-model="policy.mode">
            <a-radio v-for="(name, i) in modes" :key="i" :value="i">{{ name }}</a-radio>
          </a-radio-group>
          <template #extra>{{
            [
              "保留在原媒体节点、磁盘、NAS 或 NFS",
              "上传并校验后释放临时文件",
              "立即上传，本地和远端分别保留",
              "先保留本地录像，延迟迁移到远端"
            ][policy.mode]
          }}</template>
        </a-form-item>
        <div v-if="policy.mode !== 1" class="two">
          <a-form-item label="本地存储"
            ><a-select v-model="policy.local" allow-search>
              <a-option :value="0">原媒体节点</a-option
              ><a-option v-for="p in local" :key="p.id" :value="p.id">{{ p.name }}{{ p.type === NFS ? "（NFS）" : "" }}</a-option>
            </a-select></a-form-item
          >
          <a-form-item label="本地保留（天）" required
            ><s-number-field ref="localField" v-model="policy.ld" :max="36500" :disabled="busy" required
          /></a-form-item>
        </div>
        <template v-if="policy.mode !== 0">
          <div class="two">
            <a-form-item label="对象存储" required>
              <a-select v-model="policy.remote" allow-search placeholder="请选择资源">
                <a-option :value="0" disabled>请选择资源</a-option>
                <a-option v-for="p in remote" :key="p.id" :value="p.id">{{ p.name }}</a-option>
              </a-select>
            </a-form-item>
            <a-form-item label="远端保留（天）" required
              ><s-number-field ref="remoteField" v-model="policy.rd" :max="36500" :disabled="busy" required
            /></a-form-item>
          </div>
          <a-alert v-if="!remote.length" type="warning">请先添加 S3 或 OSS 存储资源。</a-alert>
        </template>
        <a-form-item v-if="policy.mode === 3" label="录像结束多少天后开始迁移" required
          ><s-number-field ref="delayField" v-model="policy.delay" :min="0" :max="36499" :disabled="busy" required
        /></a-form-item>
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
      <template v-else-if="kind === 'bind'">
        <b>{{ policy.name }}</b>
        <small>勾选要应用策略的计划，覆盖原策略并保留切片设置。只影响后续录像。</small>
        <a-empty v-if="!data.plans.length" description="当前部门还没有录像计划" />
        <a-checkbox-group v-else v-model="ids" direction="vertical">
          <a-checkbox v-for="p in data.plans" :key="p.id" :value="p.id" :disabled="p.policy === policy.id">
            {{ p.name }} <a-tag>{{ data.policies.find(o => o.id === p.policy)?.name || "原保留规则" }}</a-tag>
          </a-checkbox>
        </a-checkbox-group>
        <small v-if="affected.length">已关联 {{ affected.length }} 个计划，可在录像计划中解除关联。</small>
      </template>
      <template v-else-if="kind === 'plan'">
        <a-form-item label="录像计划">{{ plan.name }}</a-form-item>
        <a-form-item label="存储策略">
          <a-select v-model="plan.policy" allow-search
            ><a-option :value="0">不绑定，使用原保留规则</a-option
            ><a-option v-for="p in data.policies" :key="p.id" :value="p.id">{{ p.name }}</a-option></a-select
          >
        </a-form-item>
        <a-form-item label="录像切片时长">
          <a-select v-model="plan.slice"
            ><a-option :value="0">跟随媒体节点</a-option
            ><a-option v-for="n in [1, 5, 10, 15, 30, 60]" :key="n" :value="n">{{ n }} 分钟</a-option></a-select
          >
        </a-form-item>
        <small>策略对后续新录像生效，优先于计划保存天数。切片时长从下次启动录制生效。</small>
      </template>
    </a-form>
    <template #footer
      ><a-space
        ><a-button v-if="kind === 'pool'" :loading="testing" :disabled="busy || numberError" @click="save(true)">
          <template #icon><PlugZap :size="15" /></template>{{ tested ? "重新测试" : "测试连接" }} </a-button
        ><a-button :disabled="busy" @click="visible = false">取消</a-button
        ><a-button
          type="primary"
          :loading="busy && !testing"
          :disabled="numberError || (kind === 'bind' && !ids.length) || (kind === 'pool' && !tested)"
          @click="confirm"
          >{{ kind === "bind" ? "确认关联" : "保存" }}</a-button
        ></a-space
      ></template
    >
  </a-drawer>
</template>
<style scoped>
.two {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}
.choices {
  display: flex;
  flex-wrap: wrap;
  width: 100%;
  height: auto;
}
.choices :deep(.arco-radio-button) {
  flex: 1;
  padding: 0 6px;
  text-align: center;
  white-space: nowrap;
}
.pool-types {
  display: grid;
  grid-template-columns: 1.15fr 0.8fr 0.8fr 1fr 1.25fr;
}
.pool-types :deep(.arco-radio-button) {
  min-width: 0;
  padding-inline: 0;
}
.choice {
  display: inline-flex;
  gap: 5px;
  align-items: center;
  vertical-align: middle;
}
small {
  display: block;
  margin: 10px 0 16px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--uvp-text-tertiary);
}
.preview {
  padding: 14px;
  background: var(--color-fill-1);
  border-radius: 9px;
}
.preview small {
  margin: 0;
}
.life {
  display: flex;
  gap: 10px;
  align-items: center;
  margin: 13px 0;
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

@media (width <= 480px) {
  .choices {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .pool-types {
    grid-template-columns: repeat(6, minmax(0, 1fr));
  }
  .pool-types :deep(.arco-radio-button) {
    grid-column: span 2;
  }
  .pool-types :deep(.arco-radio-button:nth-last-child(-n + 2)) {
    grid-column: span 3;
  }
  .two {
    grid-template-columns: minmax(0, 1fr);
    gap: 0;
  }
}
</style>
