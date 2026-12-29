<script setup lang="ts">
import { computed, ref, onMounted, onActivated, onDeactivated, onUnmounted, watch } from "vue";
import dayjs from "dayjs";
import { useRouter, useRoute } from "vue-router";
import {
  Database,
  Cloud,
  Server,
  HardDrive,
  Network,
  Plus,
  Layers,
  RefreshCw,
  Search,
  RotateCcw,
  Eye,
  Pencil,
  Link2,
  Check,
  Pause,
  Play,
  RotateCw
} from "@lucide/vue";
import { useMediaQuery } from "@vueuse/core";
import SLayoutSearch from "@/components/s-layout-search/index.vue";
import SLayoutTools from "@/components/s-layout-tools/index.vue";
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
  NFS,
  poolLocation,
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
const keyword = ref("");
const selected = ref<string>();
const selectedPool = ref<number>();
const pageSize = ref(10);
const compact = useMediaQuery("(max-width: 768px)");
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
      (!query.value || [p.name, p.path, p.bucket, p.endpoint].join(" ").toLowerCase().includes(query.value.toLowerCase())) &&
      (!filter.value || String(p.type) === filter.value)
  )
);
const policies = computed(() =>
  data.value.policies.filter(
    p => p.name.toLowerCase().includes(query.value.toLowerCase()) && (!filter.value || String(p.mode) === filter.value)
  )
);
function capacityAlerts(items: Pool[]) {
  return items.filter(
    p =>
      percent(p) >= p.limit &&
      (!filter.value || String(p.acknowledged) === filter.value) &&
      p.name.toLowerCase().includes(query.value.toLowerCase())
  );
}
const warnings = computed(() => capacityAlerts(data.value.pools));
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
const startIndex = computed(() => (current.value - 1) * pageSize.value);
const rows = computed(() => {
  const start = startIndex.value;
  const end = start + pageSize.value;
  if (isJobs.value) return jobs.value;
  if (isAlerts.value) {
    const alerts = warnings.value.slice(start, end).map(p => ({ ...p, key: "pool-" + p.id }));
    return [...alerts, ...jobs.value.slice(0, pageSize.value - alerts.length).map(j => ({ ...j, key: "job-" + j.id }))];
  }
  return (isPolicy.value ? policies.value : pools.value).slice(start, end);
});
const filterLabel = computed(() =>
  isPolicy.value ? "存储模式" : isPool.value ? "存储类型" : isAlerts.value ? "告警状态" : "任务状态"
);
const emptyText = computed(() => {
  if (query.value || filter.value || poolId.value) return "暂无匹配记录";
  if (isAlerts.value) return "暂无告警";
  if (isJobs.value) return "暂无迁移任务";
  return isPolicy.value ? "暂无策略，点击新建策略开始配置" : "暂无存储资源，点击添加资源开始配置";
});
const columns = computed(() => {
  const col = (title: string, slotName: string, width: number) => ({ title, slotName, width });
  const actions = (width: number) => ({
    ...col("操作", "actions", width),
    fixed: compact.value ? undefined : ("right" as const)
  });
  if (isPolicy.value)
    return [
      col("策略名称", "policy", 188),
      col("存储模式", "mode", 132),
      col("本地保留", "local", 204),
      col("远端保留", "remote", 204),
      col("本部门计划", "plans", 116),
      actions(188)
    ];
  if (isJobs.value)
    return [
      col("录像通道 / 结束时间", "channel", 212),
      col("策略 / 存储位置", "destination", 240),
      col("文件大小", "size", 116),
      col("任务状态", "state", 106),
      col("进度", "progress", 164),
      actions(164)
    ];
  if (isAlerts.value)
    return [
      col("告警对象", "subject", 194),
      col("告警类型", "alertType", 118),
      col("告警内容", "reason", 302),
      col("状态", "ack", 104),
      actions(216)
    ];
  return [
    col("资源名称", "pool", 226),
    col("存储类型", "type", 112),
    col("状态", "status", 116),
    col("已用 / 配额", "capacity", 172),
    col("使用率", "progress", 172),
    actions(isPool.value ? 246 : 158)
  ];
});
const scroll = computed(() => ({
  x: "100%",
  minWidth: columns.value.reduce((sum, column) => sum + (column.width ?? 0), 0),
  ...(rows.value.length && !isOverview.value ? { y: "100%" } : {})
}));
let token = 0;
let timer: ReturnType<typeof setInterval> | undefined;
async function load(quiet = false) {
  const seq = ++token;
  if (!quiet) loading.value = true;
  try {
    const result = await overview();
    if (seq !== token) return;
    if (isJobs.value || isAlerts.value) {
      // Capacity alerts and failed jobs share one pager. Skip the capacity rows already shown.
      const preceding = isAlerts.value ? capacityAlerts(result.pools).length : 0;
      const list = await listJobs({
        ...(isAlerts.value ? { offset: Math.max(0, startIndex.value - preceding) } : { page: current.value }),
        pageSize: pageSize.value,
        keyword: query.value,
        pool: poolId.value,
        state: isAlerts.value ? "failed" : filter.value,
        ack: isAlerts.value ? filter.value : ""
      });
      if (seq !== token) return;
      jobs.value = list.rows;
      total.value = list.total;
      if (task.value) task.value = list.rows.find(j => j.id === task.value?.id) ?? task.value;
    }
    data.value = result;
    if (resource.value) resource.value = result.pools.find(p => p.id === resource.value?.id);
    failed.value = false;
    if (current.value > 1 && startIndex.value >= count.value) {
      current.value = Math.max(1, Math.ceil(count.value / pageSize.value));
      if (isJobs.value || isAlerts.value) await load(quiet);
    }
  } catch {
    if (seq === token) failed.value = true;
  } finally {
    if (seq === token) loading.value = false;
  }
}
function search() {
  current.value = 1;
  query.value = keyword.value.trim();
  filter.value = selected.value ?? "";
  poolId.value = selectedPool.value ?? 0;
  void load();
}
function reset() {
  keyword.value = "";
  selected.value = undefined;
  selectedPool.value = undefined;
  search();
}
function changePage(page: number) {
  current.value = page;
  if (isJobs.value || isAlerts.value) void load();
}
function resizePage(size: number) {
  pageSize.value = size;
  changePage(1);
}
function applyRoute() {
  keyword.value = "";
  selected.value = isPool.value && route.query.type != null ? String(route.query.type) : undefined;
  selectedPool.value = isJobs.value ? Number(route.query.pool) || undefined : undefined;
  search();
}
function start() {
  if (timer) return;
  applyRoute();
  timer = setInterval(
    () => {
      if (
        !document.hidden &&
        !loading.value &&
        !failed.value &&
        (isOverview.value || isJobs.value || isAlerts.value || (isPool.value && data.value.pools.some(p => p.type === NFS)))
      )
        void load(true);
    },
    isOverview.value || isPool.value ? 15000 : 6000
  );
}
function stop() {
  clearInterval(timer);
  timer = undefined;
  token++;
}
onMounted(start);
onActivated(start);
onDeactivated(stop);
onUnmounted(stop);
watch(
  () => route.fullPath,
  () => {
    if (timer && route.path === "/storage-center/" + props.page) applyRoute();
  }
);
async function saved(kind: string, id: number) {
  await load();
  if ((id && kind === "pool") || (id && kind === "policy")) {
    nextKind.value = kind;
    nextId.value = id;
    if (isPool.value || isPolicy.value || isOverview.value) {
      selected.value = undefined;
      filter.value = keyword.value = query.value = "";
      current.value = 1;
    }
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
  <div class="storage-center" :class="{ overview: isOverview }">
    <a-alert v-if="failed" type="error">存储数据加载失败，请检查服务和权限。<a-link @click="load()">重试</a-link></a-alert>
    <a-alert v-if="nextId" type="success" closable @close="nextId = 0"
      >{{ nextKind === "policy" ? "策略已创建" : "资源已保存" }}　<a-link @click="continueFlow"
        >{{ nextKind === "policy" ? "关联录像计划" : "使用此资源创建策略" }} →</a-link
      ></a-alert
    >
    <OverviewCharts v-if="isOverview" :data="data" @navigate="navigate" />
    <s-layout-tools v-if="isOverview" class="overview-tools">
      <template #left
        ><a-link @click="navigate('pools')">存储资源（{{ pools.length }}）</a-link></template
      >
      <template #right>
        <a-button class="uvp-page-action-btn uvp-btn-neutral" @click="navigate('policies')"
          ><template #icon><Layers :size="15" /></template>管理策略</a-button
        >
        <a-button type="primary" class="uvp-page-action-btn uvp-create-btn" @click="editor?.editPool()"
          ><template #icon><Plus :size="15" /></template>添加资源</a-button
        >
      </template>
    </s-layout-tools>
    <s-layout-search v-else>
      <template #fields>
        <a-input
          v-model="keyword"
          class="keyword"
          allow-clear
          :placeholder="
            isPolicy
              ? '策略名称'
              : isPool
                ? compact
                  ? '资源 / 路径 / 桶'
                  : '资源名称 / 地址 / 路径 / 桶'
                : isAlerts
                  ? '资源名称 / 通道名称'
                  : '通道名称'
          "
          @press-enter="search"
          @clear="search"
        >
          <template #prefix><Search :size="15" /></template>
        </a-input>
        <a-select v-model="selected" :placeholder="filterLabel" allow-clear style="width: 150px" @change="search">
          <a-option v-for="[key, label] in filterOptions" :key="key" :value="key">{{ label }}</a-option>
        </a-select>
        <a-select
          v-if="isJobs"
          v-model="selectedPool"
          placeholder="存储资源"
          allow-clear
          allow-search
          style="width: 188px"
          @change="search"
        >
          <a-option v-for="p in data.pools" :key="p.id" :value="p.id">{{ p.name }}</a-option>
        </a-select>
      </template>
      <template #actions>
        <a-button type="primary" @click="search"
          ><template #icon><Search :size="15" /></template>查询</a-button
        >
        <a-button class="uvp-btn-neutral" @click="reset"
          ><template #icon><RotateCcw :size="15" /></template>重置</a-button
        >
      </template>
      <template #extra>
        <a-button class="uvp-refresh-btn" :loading="loading" @click="load()"
          ><template #icon><RefreshCw :size="15" /></template>刷新</a-button
        >
        <a-button
          v-if="isPool || isPolicy"
          type="primary"
          class="uvp-create-btn"
          @click="isPolicy ? editor?.editPolicy() : editor?.editPool()"
          ><template #icon><Plus :size="15" /></template>{{ isPolicy ? "新建策略" : "添加资源" }}</a-button
        >
      </template>
    </s-layout-search>

    <a-table
      class="uvp-data-table"
      :row-key="isAlerts ? 'key' : 'id'"
      :data="rows"
      :columns="columns"
      :loading="loading"
      :pagination="false"
      :bordered="false"
      :scroll="scroll"
    >
      <template #empty><a-empty :description="emptyText" /></template>
      <template #pool="{ record }">
        <div class="pool-cell">
          <component :is="[HardDrive, Server, Database, Cloud, Network][record.type]" :color="colors[record.type]" :size="18" />
          <div class="pool-text">
            <a-link @click="resource = record"
              ><span class="truncate" :title="record.name">{{ record.name }}</span></a-link
            >
            <small class="truncate" :title="poolLocation(record)">{{ poolLocation(record) }}</small>
          </div>
        </div>
      </template>
      <template #type="{ record }">{{ types[record.type] }}</template>
      <template #status="{ record }">
        <a-badge
          v-if="record.type === NFS && !record.nfsHealth?.online"
          :status="record.nfsHealth ? 'danger' : 'normal'"
          :text="record.nfsHealth ? '连接异常' : '待检测'"
        />
        <a-badge
          v-else
          :status="percent(record) >= record.limit ? 'warning' : 'success'"
          :text="percent(record) >= record.limit ? '容量预警' : record.type === NFS ? '在线' : '已配置'"
        />
      </template>
      <template #capacity="{ record }">{{ formatBytes(record.used) }} / {{ record.cap }} TB</template>
      <template #progress="{ record }">
        <a-progress
          :percent="Math.min(1, (isJobs ? record.progress : percent(record)) / 100)"
          :status="
            isJobs
              ? record.state === 'failed'
                ? 'danger'
                : record.state === 'complete'
                  ? 'success'
                  : 'normal'
              : percent(record) >= record.limit
                ? 'warning'
                : 'normal'
          "
        >
          <template #text>{{ isJobs ? record.progress : Number(percent(record).toFixed(1)) }}%</template>
        </a-progress>
      </template>
      <template #policy="{ record }"
        ><span class="truncate" :title="record.name">{{ record.name }}</span></template
      >
      <template #mode="{ record }"
        ><a-tag color="arcoblue">{{ modes[record.mode] }}</a-tag></template
      >
      <template #local="{ record }">{{
        record.mode === 1 ? "临时缓存" : poolName(record.local) + " · " + record.ld + " 天"
      }}</template>
      <template #remote="{ record }">
        {{ record.mode === 0 ? "—" : poolName(record.remote) + " · " + record.rd + " 天" }}
        <small v-if="record.delay">{{ record.delay }} 天后迁移</small>
      </template>
      <template #plans="{ record }">{{ policyCount(record.id) }} 个</template>
      <template #channel="{ record }"
        >{{ record.channel || record.id }}<small>{{ dayjs(record.endAt).format("YYYY-MM-DD HH:mm:ss") }}</small></template
      >
      <template #destination="{ record }"
        >{{ record.policyName
        }}<small>{{ poolName(record.local) }} {{ record.remote ? "→ " + poolName(record.remote) : "" }}</small></template
      >
      <template #size="{ record }">{{ formatBytes(record.size) }}</template>
      <template #state="{ record }"
        ><a-tag
          :color="
            record.state === 'failed'
              ? 'red'
              : record.state === 'complete'
                ? 'green'
                : record.state === 'paused'
                  ? 'orange'
                  : 'blue'
          "
          >{{ states[record.state] }}</a-tag
        ></template
      >
      <template #subject="{ record }">{{ record.name || record.channel || record.id }}</template>
      <template #alertType="{ record }"
        ><a-tag :color="record.state ? 'red' : 'orange'">{{ record.state ? "迁移异常" : "容量预警" }}</a-tag></template
      >
      <template #reason="{ record }">
        <span v-if="record.state" class="truncate" :title="record.reason">{{ record.reason || "—" }}</span>
        <span v-else>已用 {{ percent(record).toFixed(1) }}%，阈值 {{ record.limit }}%</span>
      </template>
      <template #ack="{ record }"
        ><a-badge :status="record.acknowledged ? 'success' : 'warning'" :text="record.acknowledged ? '已知悉' : '待处理'"
      /></template>
      <template #actions="{ record }">
        <div class="uvp-table-actions">
          <template v-if="isPolicy">
            <a-link class="uvp-table-action uvp-table-action--edit" @click="editor?.editPolicy(record)"
              ><template #icon><Pencil :size="13" /></template>编辑</a-link
            >
            <a-link class="uvp-table-action" @click="editor?.bind(record)"
              ><template #icon><Link2 :size="13" /></template>关联计划</a-link
            >
          </template>
          <template v-else-if="isAlerts">
            <a-link class="uvp-table-action" @click="record.state ? (task = record) : (resource = record)"
              ><template #icon><Eye :size="13" /></template>{{ record.state ? "查看任务" : "查看资源" }}</a-link
            >
            <a-link
              v-if="!record.acknowledged"
              class="uvp-table-action uvp-table-action--edit"
              @click="action(record.id, record.state ? 'ack' : 'ackPool')"
              ><template #icon><Check :size="13" /></template>标记知悉</a-link
            >
          </template>
          <template v-else-if="isJobs">
            <a-link class="uvp-table-action" @click="task = record"
              ><template #icon><Eye :size="13" /></template>详情</a-link
            >
            <a-link
              v-if="record.state !== 'complete'"
              class="uvp-table-action uvp-table-action--edit"
              @click="action(record.id, ['failed', 'paused'].includes(record.state) ? 'retry' : 'pause')"
            >
              <template #icon
                ><component :is="record.state === 'failed' ? RotateCw : record.state === 'paused' ? Play : Pause" :size="13"
              /></template>
              {{ record.state === "failed" ? "重试" : record.state === "paused" ? "继续" : "暂停" }}
            </a-link>
          </template>
          <template v-else>
            <a-link class="uvp-table-action" @click="resource = record"
              ><template #icon><Eye :size="13" /></template>详情</a-link
            >
            <a-link class="uvp-table-action uvp-table-action--edit" @click="editor?.editPool(record)"
              ><template #icon><Pencil :size="13" /></template>编辑</a-link
            >
            <a-link v-if="isPool" class="uvp-table-action" @click="editor?.editPolicy(undefined, record)"
              ><template #icon><Plus :size="13" /></template>新建策略</a-link
            >
          </template>
        </div>
      </template>
    </a-table>
    <footer v-if="!isOverview || count > pageSize" class="uvp-pagination-bar">
      <a-pagination
        :current="current"
        :page-size="pageSize"
        :total="count"
        :page-size-options="[10, 20, 50, 100]"
        show-total
        :simple="compact"
        :show-page-size="!compact"
        :show-jumper="!compact"
        @change="changePage"
        @page-size-change="resizePage"
      />
    </footer>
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
      <template v-if="resource">
        <a-descriptions class="details" :column="1" bordered>
          <a-descriptions-item label="资源名称">{{ resource.name }}</a-descriptions-item>
          <a-descriptions-item label="存储类型">{{ types[resource.type] }}</a-descriptions-item>
          <a-descriptions-item label="已用 / 配额">{{ formatBytes(resource.used) }} / {{ resource.cap }} TB</a-descriptions-item>
          <a-descriptions-item label="告警阈值">{{ resource.limit }}%</a-descriptions-item>
          <a-descriptions-item v-if="resource.endpoint" label="服务地址">{{ resource.endpoint }}</a-descriptions-item>
          <template v-if="resource.type === NFS && resource.nfs">
            <a-descriptions-item label="协议版本">NFSv{{ resource.nfs.version }} / TCP</a-descriptions-item>
            <a-descriptions-item v-if="resource.nfs.version === 3" label="mountd 端口">{{
              resource.nfs.mountPort || "自动查询"
            }}</a-descriptions-item>
            <a-descriptions-item label="保留源端口">{{ resource.nfs.reservedPort ? "启用" : "关闭" }}</a-descriptions-item>
            <a-descriptions-item label="最近检测">{{
              resource.nfsHealth
                ? (resource.nfsHealth.online ? "在线" : "连接异常") +
                  " · " +
                  dayjs(resource.nfsHealth.checkedAt).format("MM-DD HH:mm:ss")
                : "待检测"
            }}</a-descriptions-item>
          </template>
          <a-descriptions-item v-if="resource.region" label="地域">{{ resource.region }}</a-descriptions-item>
          <a-descriptions-item v-if="resource.bucket" label="存储桶">{{ resource.bucket }}</a-descriptions-item>
          <a-descriptions-item label="目录">{{
            resource.type === NFS
              ? resource.path.replace(/\/+$/, "") + "/uvp-storage"
              : [resource.path.replace(/\/+$/, ""), "uvp-storage"].filter(Boolean).join("/")
          }}</a-descriptions-item>
        </a-descriptions>
        <a-alert>仅统计平台登记的已校验副本，配额不代表物理可用空间。</a-alert>
        <a-link @click="related(resource.id)">查看相关迁移任务 →</a-link>
      </template>
      <template v-else-if="task">
        <a-descriptions class="details" :column="1" bordered>
          <a-descriptions-item label="录像通道">{{ task.channel || task.id }}</a-descriptions-item>
          <a-descriptions-item label="任务状态">{{ states[task.state] }}</a-descriptions-item>
          <a-descriptions-item label="存储策略">{{ task.policyName }}</a-descriptions-item>
          <a-descriptions-item label="文件大小">{{ formatBytes(task.size) }}</a-descriptions-item>
          <a-descriptions-item label="原媒体节点">{{ task.released ? "已释放" : "未释放" }}</a-descriptions-item>
          <a-descriptions-item v-if="task.local" label="本地副本"
            >{{ poolName(task.local) }} · {{ task.localReady ? "已校验" : "未保留" }}</a-descriptions-item
          >
          <a-descriptions-item v-if="task.remote" label="远端副本"
            >{{ poolName(task.remote) }} · {{ task.remoteReady ? "已校验" : "未保留" }}</a-descriptions-item
          >
          <a-descriptions-item v-if="task.state !== 'paused' && task.state !== 'running'" label="下次处理">{{
            dayjs(task.nextAt).format("YYYY-MM-DD HH:mm:ss")
          }}</a-descriptions-item>
        </a-descriptions>
        <a-alert v-if="task.reason" type="error">{{ task.reason }}（失败 {{ task.attempts }} 次）</a-alert>
        <a-button v-if="task.state === 'failed'" type="primary" @click="action(task.id, 'retry')"
          ><template #icon><RotateCw :size="15" /></template>重试</a-button
        >
      </template>
    </a-drawer>
  </div>
</template>
<style scoped>
.storage-center {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  width: 100%;
  min-width: 0;
  height: 100%;
  padding: 20px;
  overflow: auto;
  color: var(--uvp-text-primary);
}
.storage-center.overview {
  display: block;
}
.storage-center > :not(.uvp-data-table) {
  flex-shrink: 0;
}
.storage-center:not(.overview) > .uvp-data-table {
  min-height: 200px;
}
.keyword {
  width: 260px;
  max-width: 100%;
}
.overview-tools {
  align-items: center;
  margin-bottom: 12px;
}
.pool-cell {
  display: flex;
  gap: 10px;
  align-items: center;
}
.pool-cell > svg {
  flex-shrink: 0;
}
.pool-text {
  min-width: 0;
}
.pool-text .arco-link {
  max-width: 100%;
}
.truncate {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
small {
  display: block;
  margin-top: 3px;
  font-size: 12px;
  color: var(--uvp-text-tertiary);
}
.uvp-pagination-bar {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
.arco-alert {
  margin-bottom: 12px;
}
.details {
  margin-bottom: 16px;
  overflow-wrap: anywhere;
}

@media (width <= 768px) {
  .storage-center {
    padding: 10px;
  }
  .storage-center :deep(.uvp-search-panel__surface) {
    row-gap: 8px;
  }
  .storage-center :deep(.uvp-search-panel__fields) {
    gap: 8px;
    width: 100%;
  }
  .keyword {
    flex: 1 1 156px;
    min-width: 0;
  }
}
</style>
