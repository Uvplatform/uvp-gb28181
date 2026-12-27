<script setup lang="ts">
import { computed, ref, onMounted, onActivated, onDeactivated, onUnmounted, watch } from "vue";
import { useRouter, useRoute } from "vue-router";
import { Database, Cloud, Server, HardDrive, Plus, Layers, RefreshCw, Search } from "@lucide/vue";
import { Message } from "@arco-design/web-vue";
import StorageEditor from "./StorageEditor.vue";
import OverviewCharts from "./OverviewCharts.vue";
import {
  overview,
  emptyOverview,
  listJobs,
  saveStorage,
  formatBytes,
  percent,
  colors,
  types,
  states,
  modes,
  type Pool,
  type Job
} from "./api";

const props = defineProps<{ page: string }>();
const router = useRouter(),
  route = useRoute();
const data = ref(emptyOverview()),
  jobs = ref<Job[]>([]),
  total = ref(0);
const filter = ref(""),
  query = ref(""),
  poolId = ref(0),
  current = ref(1),
  loading = ref(false),
  failed = ref(false);
const editor = ref<InstanceType<typeof StorageEditor>>();
const resource = ref<Pool>(),
  task = ref<Job>();
const nextId = ref(0);
const nextKind = ref("");
const isOverview = computed(() => props.page === "overview");
const isJobs = computed(() => props.page === "jobs");
const isAlerts = computed(() => props.page === "alerts");
const isPolicy = computed(() => props.page === "policies");
const isPool = computed(() => props.page === "pools");
const filterOptions = computed(() =>
  isJobs.value
    ? Object.entries(states)
    : isAlerts.value
      ? [
          ["0", "待处理"],
          ["1", "已知悉"]
        ]
      : Object.entries(isPolicy.value ? modes : types)
);
const pools = computed(() =>
  data.value.pools.filter(
    p =>
      (!query.value || [p.name, p.path, p.bucket].join(" ").toLowerCase().includes(query.value.toLowerCase())) &&
      (!filter.value || String(p.type) === filter.value)
  )
);
const policies = computed(() =>
  data.value.policies.filter(
    p => p.name.toLowerCase().includes(query.value.toLowerCase()) && (!filter.value || String(p.mode) === filter.value)
  )
);
const warnings = computed(() =>
  data.value.pools.filter(
    p => percent(p) >= p.limit && (!filter.value || String(p.acknowledged) === filter.value) && p.name.includes(query.value)
  )
);
const count = computed(() =>
  isJobs.value
    ? total.value
    : isAlerts.value
      ? total.value + warnings.value.length
      : isPolicy.value
        ? policies.value.length
        : pools.value.length
);
const poolName = (id: number) => data.value.pools.find(p => p.id === id)?.name || "原媒体节点";
const policyCount = (id: number) => data.value.plans.filter(p => p.policy === id).length;
const navigate = (key: string, type?: number) =>
  router.push({ path: "/storage-center/" + key, query: type === undefined ? {} : { type: String(type) } });
function related(id: number) {
  resource.value = undefined;
  router.push({ path: "/storage-center/jobs", query: { pool: String(id) } });
}
let token = 0,
  timer: ReturnType<typeof setInterval> | undefined,
  debounce: ReturnType<typeof setTimeout>;
async function load(quiet = false) {
  const seq = ++token;
  if (!quiet) loading.value = true;
  try {
    const [result, list] = await Promise.all([
      overview(),
      isJobs.value || isAlerts.value
        ? listJobs({
            page: current.value,
            keyword: query.value,
            pool: poolId.value,
            state: isAlerts.value ? "failed" : filter.value,
            ack: isAlerts.value ? filter.value : ""
          })
        : null
    ]);
    if (seq !== token) return;
    data.value = result;
    if (list) {
      jobs.value = list.rows;
      total.value = list.total;
      if (task.value) task.value = list.rows.find(j => j.id === task.value?.id) ?? task.value;
    }
    failed.value = false;
  } catch {
    if (seq === token) failed.value = true;
  } finally {
    if (seq === token) loading.value = false;
  }
}
function start() {
  if (timer) return;
  if (isPool.value) filter.value = String(route.query.type ?? "");
  if (isJobs.value) poolId.value = Number(route.query.pool || 0);
  void load();
  timer = setInterval(
    () => {
      if (!document.hidden && !loading.value && !failed.value && (isOverview.value || isJobs.value || isAlerts.value))
        void load(true);
    },
    isOverview.value ? 15000 : 6000
  );
}
function stop() {
  clearInterval(timer);
  clearTimeout(debounce);
  timer = undefined;
  token++;
}
onMounted(start);
onActivated(start);
onDeactivated(stop);
onUnmounted(stop);
watch([query, filter, poolId], () => {
  current.value = 1;
  if (isJobs.value || isAlerts.value) {
    clearTimeout(debounce);
    debounce = setTimeout(() => load(), 250);
  }
});
watch(
  () => route.fullPath,
  () => {
    if (route.path === "/storage-center/" + props.page) {
      filter.value = String(route.query.type ?? "");
      poolId.value = Number(route.query.pool || 0);
    }
  }
);
async function saved(kind: string, id: number) {
  await load();
  if ((id && kind === "pool") || (id && kind === "policy")) {
    nextKind.value = kind;
    nextId.value = id;
    filter.value = "";
    query.value = "";
  }
}
function continueFlow() {
  if (nextKind.value === "policy") {
    const p = data.value.policies.find(p => p.id === nextId.value);
    if (p) editor.value?.bind(p);
  } else
    editor.value?.editPolicy(
      undefined,
      data.value.pools.find(p => p.id === nextId.value)
    );
  nextId.value = 0;
}
async function action(id: number | string, op: string) {
  await saveStorage("actions", { id: String(id), action: op });
  Message.success("操作已生效");
  task.value = undefined;
  await load();
}
</script>
<template>
  <div class="storage-center">
    <a-alert v-if="failed" type="error">存储数据加载失败，请检查服务和权限。<a-link @click="load()">重试</a-link></a-alert>
    <a-alert v-if="nextId" type="success" closable @close="nextId = 0"
      >{{ nextKind === "policy" ? "策略已创建" : "资源已保存" }}　<a-link @click="continueFlow"
        >{{ nextKind === "policy" ? "关联录像计划" : "使用此资源创建策略" }} →</a-link
      ></a-alert
    >
    <OverviewCharts v-if="isOverview" :data="data" @navigate="navigate" />
    <section>
      <div class="tools">
        <template v-if="isOverview"
          ><a-link @click="navigate('pools')">存储资源　{{ pools.length }} ›</a-link><span class="grow" /><a-button
            @click="navigate('policies')"
            ><template #icon><Layers :size="15" /></template>管理策略</a-button
          ></template
        >
        <template v-else>
          <a-input
            class="search"
            allow-clear
            v-model="query"
            :placeholder="
              isPolicy ? '搜索策略名称' : isPool ? '搜索资源、路径或 Bucket' : isAlerts ? '搜索资源或通道' : '搜索通道'
            "
            ><template #prefix><Search :size="15" /></template
          ></a-input>
          <div class="filter">
            <a-select v-model="filter"
              ><a-option value="">{{ isPolicy ? "全部模式" : isPool ? "全部类型" : "全部状态" }}</a-option
              ><a-option v-for="[key, label] in filterOptions" :key="key" :value="key">{{ label }}</a-option></a-select
            >
          </div>
          <a-tag v-if="poolId" closable @close="poolId = 0">{{ poolName(poolId) }}</a-tag>
          <small>共 {{ count }} 条</small><span class="grow" />
          <a-button aria-label="刷新" :loading="loading" @click="load()"
            ><template #icon><RefreshCw :size="15" /></template
          ></a-button>
        </template>
        <a-button
          v-if="isOverview || isPool || isPolicy"
          type="primary"
          @click="isPolicy ? editor?.editPolicy() : editor?.editPool()"
          ><template #icon><Plus :size="16" /></template>{{ isPolicy ? "新建策略" : "添加资源" }}</a-button
        >
      </div>
      <div class="scroll">
        <table v-if="isOverview || isPool">
          <thead>
            <tr>
              <th>资源名称</th>
              <th>存储类型</th>
              <th>状态</th>
              <th>已用 / 配额</th>
              <th>使用率</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="p in pools" :key="p.id">
              <td>
                <button class="name" @click="resource = p">
                  <component :is="[HardDrive, Server, Database, Cloud][p.type]" :color="colors[p.type]" :size="19" /><span
                    >{{ p.name }}<small>{{ p.type < 2 ? p.path : p.bucket }}</small></span
                  >
                </button>
              </td>
              <td data-label="存储类型">{{ types[p.type] }}</td>
              <td data-label="状态">
                <a-badge
                  :status="percent(p) >= p.limit ? 'warning' : 'success'"
                  :text="percent(p) >= p.limit ? '容量预警' : '已配置'"
                />
              </td>
              <td data-label="已用 / 配额">{{ formatBytes(p.used) }} / {{ p.cap }} TB</td>
              <td data-label="使用率">
                <progress :value="percent(p)" max="100" :class="{ warn: percent(p) >= p.limit }" />{{
                  Number(percent(p).toFixed(1))
                }}%
              </td>
              <td>
                <a-link @click="resource = p">详情</a-link><a-link @click="editor?.editPool(p)">编辑</a-link
                ><a-link v-if="isPool" @click="editor?.editPolicy(undefined, p)">新建策略</a-link>
              </td>
            </tr>
          </tbody>
        </table>
        <table v-if="isPolicy">
          <thead>
            <tr>
              <th>策略名称</th>
              <th>存储模式</th>
              <th>本地保留</th>
              <th>远端保留</th>
              <th>本部门计划</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="p in policies" :key="p.id">
              <td>
                <b>{{ p.name }}</b>
              </td>
              <td data-label="存储模式">
                <a-tag color="arcoblue">{{ modes[p.mode] }}</a-tag>
              </td>
              <td data-label="本地保留">{{ p.mode === 1 ? "临时缓存" : poolName(p.local) + " · " + p.ld + " 天" }}</td>
              <td data-label="远端保留">
                {{ p.mode === 0 ? "—" : poolName(p.remote) + " · " + p.rd + " 天"
                }}<small v-if="p.delay">{{ p.delay }} 天后迁移</small>
              </td>
              <td data-label="本部门计划">{{ policyCount(p.id) }} 个</td>
              <td><a-link @click="editor?.editPolicy(p)">编辑</a-link><a-link @click="editor?.bind(p)">关联计划</a-link></td>
            </tr>
          </tbody>
        </table>
        <table v-if="isJobs">
          <thead>
            <tr>
              <th>录像通道 / 结束时间</th>
              <th>策略 / 存储位置</th>
              <th>文件大小</th>
              <th>任务状态</th>
              <th>进度</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="j in jobs" :key="j.id">
              <td>
                {{ j.channel || j.id }}<small>{{ new Date(j.endAt).toLocaleString() }}</small>
              </td>
              <td data-label="存储位置">
                {{ j.policyName }}<small>{{ poolName(j.local) }} {{ j.remote ? "→ " + poolName(j.remote) : "" }}</small>
              </td>
              <td data-label="文件大小">{{ formatBytes(j.size) }}</td>
              <td data-label="任务状态">
                <a-tag :color="j.state === 'failed' ? 'red' : j.state === 'complete' ? 'green' : 'blue'">{{
                  states[j.state]
                }}</a-tag>
              </td>
              <td data-label="进度"><progress max="100" :value="j.progress" />{{ j.progress }}%</td>
              <td>
                <a-link @click="task = j">详情</a-link
                ><a-link
                  v-if="j.state !== 'complete'"
                  @click="action(j.id, ['failed', 'paused'].includes(j.state) ? 'retry' : 'pause')"
                  >{{ j.state === "failed" ? "重试" : j.state === "paused" ? "继续" : "暂停" }}</a-link
                >
              </td>
            </tr>
          </tbody>
        </table>
        <table v-if="isAlerts">
          <thead>
            <tr>
              <th>告警内容</th>
              <th>状态</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="p in current === 1 ? warnings : []" :key="'p' + p.id">
              <td>
                {{ p.name }} · 容量预警<small>已用 {{ percent(p).toFixed(1) }}%，阈值 {{ p.limit }}%</small>
              </td>
              <td data-label="状态">{{ p.acknowledged ? "已知悉" : "待处理" }}</td>
              <td>
                <a-link @click="resource = p">查看资源</a-link
                ><a-link v-if="!p.acknowledged" @click="action(p.id, 'ackPool')">标记知悉</a-link>
              </td>
            </tr>
            <tr v-for="j in jobs" :key="j.id">
              <td>
                {{ j.channel || j.id }} · 迁移异常<small>{{ j.reason }}</small>
              </td>
              <td data-label="状态">{{ j.acknowledged ? "已知悉" : "待处理" }}</td>
              <td>
                <a-link @click="task = j">查看任务</a-link
                ><a-link v-if="!j.acknowledged" @click="action(j.id, 'ack')">标记知悉</a-link>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <a-empty
        v-if="!count && !loading"
        :description="
          isAlerts
            ? '暂无告警'
            : isJobs
              ? '暂无迁移任务'
              : query || filter
                ? '暂无匹配记录'
                : isPolicy
                  ? '暂无策略，点击新建策略开始配置'
                  : '暂无存储资源，点击添加资源开始配置'
        "
      />
      <a-pagination
        class="storage-pagination uvp-pagination-bar"
        v-if="(isJobs || isAlerts) && total > 20"
        :current="current"
        :total="total"
        :page-size="20"
        @change="
          (v: number) => {
            current = v;
            load();
          }
        "
      />
    </section>
    <StorageEditor ref="editor" :data="data" @saved="saved" />
    <a-drawer
      class="uvp-system-drawer"
      body-class="uvp-system-dialog__body"
      :visible="!!resource || !!task"
      width="min(460px,100vw)"
      :title="resource ? '资源详情' : '任务详情'"
      :footer="false"
      @cancel="
        resource = undefined;
        task = undefined;
      "
    >
      <div class="details" v-if="resource">
        <b>{{ resource.name }}</b>
        <p>{{ types[resource.type] }} · {{ formatBytes(resource.used) }} / {{ resource.cap }} TB</p>
        <p>告警阈值　{{ resource.limit }}%</p>
        <p v-if="resource.endpoint">{{ resource.endpoint }} · {{ resource.region }}</p>
        <p>目录　{{ [resource.bucket, resource.path, "uvp-storage"].filter(Boolean).join("/") }}</p>
        <p>仅统计平台登记的已校验副本，配额不代表物理可用空间。</p>
        <a-link @click="related(resource.id)">查看相关迁移任务 →</a-link>
      </div>
      <div class="details" v-if="task">
        <b>{{ task.channel || task.id }} · {{ states[task.state] }}</b>
        <p>{{ task.policyName }} · {{ formatBytes(task.size) }}</p>
        <p>原媒体节点　{{ task.released ? "已释放" : "未释放" }}</p>
        <p v-if="task.local">{{ poolName(task.local) }}　{{ task.localReady ? "已校验" : "未保留" }}</p>
        <p v-if="task.remote">{{ poolName(task.remote) }}　{{ task.remoteReady ? "已校验" : "未保留" }}</p>
        <p v-if="task.state !== 'paused' && task.state !== 'running'">下次处理　{{ new Date(task.nextAt).toLocaleString() }}</p>
        <a-alert v-if="task.reason" type="error">{{ task.reason }}（失败 {{ task.attempts }} 次）</a-alert
        ><a-button v-if="task.state === 'failed'" @click="action(task.id, 'retry')">重试</a-button>
      </div>
    </a-drawer>
  </div>
</template>
<style scoped>
.storage-center {
  box-sizing: border-box;
  width: 100%;
  height: 100%;
  padding: 14px;
  overflow: auto;
  color: var(--color-text-1);
  background: var(--color-fill-1);
}
section {
  overflow: hidden;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
}
.tools,
.name {
  display: flex;
  gap: 10px;
  align-items: center;
}
.tools {
  flex-wrap: wrap;
  padding: 14px 18px;
}
.search {
  width: 260px;
}
.filter {
  width: 145px;
}
.grow {
  flex: 1;
}
.scroll {
  overflow: auto;
}
table {
  width: 100%;
  font-size: 13px;
  text-align: left;
  white-space: nowrap;
  border-collapse: collapse;
}
td,
th {
  padding: 12px 17px;
  border-top: 1px solid var(--color-border-1);
}
th {
  font-size: 12px;
  font-weight: 500;
  color: var(--color-text-2);
  background: var(--color-fill-1);
}
td:last-child,
th:last-child {
  position: sticky;
  right: 0;
  background: var(--color-bg-2);
}
th:last-child {
  background: var(--color-fill-1);
}
td small {
  display: block;
  margin-top: 4px;
}
.name {
  padding: 0;
  font: inherit;
  color: inherit;
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
}
.name span,
.name small {
  max-width: 210px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.name:hover {
  color: rgb(var(--primary-6));
}
small {
  font-size: 12px;
  color: var(--color-text-3);
}
progress {
  width: 94px;
  height: 6px;
  margin-right: 10px;
  vertical-align: middle;
  accent-color: #4585f6;
}
.warn {
  accent-color: #f5a139;
}
.arco-alert {
  margin-bottom: 12px;
}
.arco-empty {
  padding: 44px 0;
}
.storage-pagination {
  justify-content: flex-end;
  padding: 12px;
}
.details {
  line-height: 1.7;
  overflow-wrap: anywhere;
}

@media (width <= 740px) {
  .storage-center {
    padding: 8px;
  }
  .tools {
    gap: 6px;
    padding: 10px;
  }
  .search {
    width: 100%;
  }
  .filter {
    width: 102px;
  }
  .tools .arco-btn {
    padding: 0 8px;
  }
  table,
  tbody {
    display: block;
  }
  thead {
    display: none;
  }
  tr {
    display: grid;
    gap: 10px;
    padding: 14px;
    border-top: 1px solid var(--color-border-2);
  }
  td {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    padding: 0;
    overflow-wrap: anywhere;
    white-space: normal;
    border: 0;
  }
  td[data-label]::before {
    min-width: 76px;
    color: var(--color-text-3);
    content: attr(data-label);
  }
  td:last-child {
    position: static;
    justify-content: flex-end;
  }
}
</style>
