<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { Message } from "@arco-design/web-vue";
import { isAxiosError } from "axios";
import VChart from "@visactor/vchart";
import {
  Activity,
  Ban,
  BrickWall,
  Check,
  CheckCircle2,
  ChevronRight,
  CloudCog,
  Fingerprint,
  Globe2,
  LockKeyhole,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  ShieldOff,
  SlidersHorizontal,
  Trash2,
  TriangleAlert,
  UserRoundCheck
} from "lucide-vue-next";
import {
  createSecurityAccessRule,
  deleteSecurityAccessRule,
  getSecurityAgentHealth,
  getSecurityPolicy,
  getSecuritySnapshot,
  getSecurityTrend,
  listSecurityAccessRules,
  listSecurityEvents,
  unbanSecurity,
  updateSecurityAccessRule,
  updateSecurityPolicy,
  type AgentStatus,
  type FirewallBan,
  type SecurityAccessRule,
  type SecurityEventAggregate,
  type SecurityEventSeverity,
  type RuleFirewallState,
  type SecurityRulePageParams,
  type SecurityMode,
  type SecurityPolicy,
  type SecuritySnapshot,
  type SecurityTrend,
  type SecurityTrendPeriod
} from "@/api/gb28181-security";
import SNumberField from "@/components/s-number-field/index.vue";
import { writeTextToClipboard } from "@/utils/app";
import { buildSecurityTrend } from "./securityTrend";
import {
  formatAutomaticBanTTL,
  formatRemaining,
  formatSecurityAction,
  formatSecurityDisposition,
  formatSecurityReason,
  formatShortWindowInviteRule,
  isHighRiskSecurityReason
} from "./securityFormatting";
import { buildAccessRuleTogglePayload, ensurePermanentBlacklist } from "./securityRules";
import {
  isEmptyQuery,
  matchTypeParam,
  normalizeKeyword,
  severityParam,
  statusParam,
  STATE_ANY,
  TYPE_ANY,
  RISK_ANY
} from "./securityQuery";

type TabKey = "overview" | "events" | "blacklist" | "allowlist" | "policy";
type RuleKind = "blacklist" | "allowlist";
type ProtectionMode = SecurityMode;

interface SecurityEvent {
  id: number;
  severity: "高危" | "中危" | "低危";
  source: string;
  location: string;
  method: string;
  userAgent: string;
  rule: string;
  action: string;
  disposition: string;
  count: number;
  time: string;
}

interface AccessRule {
  key: string;
  origin: "manual" | "auto";
  ban?: AutoBanRecord;
  firewallState: RuleFirewallState;
  created: string;
  id: number;
  listType: RuleKind;
  matchType: SecurityAccessRule["matchType"];
  type: "IP" | "CIDR" | "User-Agent";
  value: string;
  note: string;
  scope: string;
  expires: string;
  expiresAt?: SecurityAccessRule["expiresAt"];
  enabled: boolean;
}

interface AutoBanRecord {
  id: number;
  decisionId: string;
  source: string;
  location: string;
  method: string;
  reason: string;
  evidence: string;
  mode: "保护" | "严格" | "仅应用层";
  applicationActive: boolean;
  firewallState: "已生效" | "待同步" | "同步失败" | "未启用";
  createdAt: string;
  expires: string;
  blocked: number;
}

interface ProtectionModeOption {
  key: ProtectionMode;
  title: string;
  badge: string;
  desc: string;
  headline: string;
  summary: string;
  entryResult: string;
  protocolResult: string;
  banResult: string;
  icon: typeof Globe2;
}

const events = ref<SecurityEvent[]>([]);
const securityEvents = ref<SecurityEventAggregate[]>([]);
const blackRules = ref<AccessRule[]>([]);
const allowRules = ref<AccessRule[]>([]);
const securitySnapshot = ref<SecuritySnapshot | null>(null);
const securityPolicy = ref<SecurityPolicy | null>(null);
const securityAgent = ref<AgentStatus>({ connected: false, appliedRules: 0, lastError: "", checkedAt: undefined });

const activeTab = ref<TabKey>("overview");
const live = ref(true);
const period = ref<SecurityTrendPeriod>("24h");
const trendPeriods: SecurityTrendPeriod[] = ["1h", "24h", "7d"];
const eventSeverity = ref<string>(RISK_ANY);
const eventSearch = ref("");
const originFilter = ref<"auto" | "manual" | "all">("all");
const firewallFilter = ref<RuleFirewallState | "all">("all");
const hostLabels: Record<RuleFirewallState, string> = {
  applied: "已生效",
  failed: "同步失败",
  pending: "待同步",
  inactive: "未启用",
  unsupported: "代理不可用",
  exempt: "白名单豁免",
  partial: "已生效（部分豁免）"
};
const ruleSearch = ref("");
const ruleTypeFilter = ref<string>(TYPE_ANY);
const ruleStatusFilter = ref<string>(STATE_ANY);
// ⛔ 台账筛选一律是"草稿 + 提交"两段式：输入框只改草稿，点「查询」才落到 xxxQuery 并重查。
//    原来是输入即筛（computed 过滤本页），跨页找不到人；现在与全站列表页一致走后端条件。
const eventQuery = ref<{ keyword: string; severity?: SecurityEventSeverity }>({ keyword: "" });
type RuleSearch = SecurityRulePageParams & { keyword: string };
const blackQuery = ref<RuleSearch>({ keyword: "", origin: "all" });
const allowQuery = ref<RuleSearch>({ keyword: "" });
const querying = ref<"" | "events" | "rules">("");
const tablePageSizeOptions = [10, 20, 50, 100];
const eventPage = ref(1);
const eventPageSize = ref(10);
const eventTotal = ref(0);
const blackRulePage = ref(1);
const blackRulePageSize = ref(10);
const blackRuleTotal = ref(0);
const allowRulePage = ref(1);
const allowRulePageSize = ref(10);
const allowRuleTotal = ref(0);
// 总览"安全建议"专用的白名单总数：只在不带筛选条件时刷新，避免被台账查询污染。
const allowOverviewTotal = ref(0);
const registerValidationNote = "REGISTER 始终校验格式、鉴权和设备身份；无效请求拒绝，修正后可重新注册";
const protectionModes: ProtectionModeOption[] = [
  {
    key: "observe",
    title: "观察",
    badge: "不自动封 IP",
    desc: "仍校验协议，仅关闭自动封 IP",
    headline: "仍校验 REGISTER，仅关闭自动封 IP",
    summary: "适合上线前校准规则。无效 REGISTER 仍会拒绝并记录，观察模式只关闭自动封 IP。",
    entryResult: "记录入口包大小、来源和速率风险；REGISTER 无效请求仍拒绝",
    protocolResult: `${registerValidationNote}；MESSAGE 继续解析`,
    banResult: "只累计风险并记录，不执行自动 IP 封禁",
    icon: Globe2
  },
  {
    key: "protect",
    title: "保护",
    badge: "推荐",
    desc: "自动封禁并联动主机防火墙",
    headline: "陌生 INVITE 与异常入口先拦截，重复风险自动封禁",
    summary: "兼顾公网防护与设备兼容性，适合大多数国标平台。",
    entryResult: "陌生 INVITE、超大包和未知方法风险先丢弃，不进入业务处理",
    protocolResult: `${registerValidationNote}；MESSAGE 继续经过协议解析链路`,
    banResult: "已验证来源达到阈值或命中持续 UDP INVITE 扫描时永久封禁，保护成功认证共享出口",
    icon: ShieldCheck
  },
  {
    key: "protect_app",
    title: "仅应用层保护",
    badge: "免提权",
    desc: "在 SIP 入口拦截已封 IP",
    headline: "在 UVP 的 SIP 入口拦截异常访问",
    summary: "无需安装主机防火墙代理，直接在 SIP 入口拦截。",
    entryResult: "拒绝已封 IP 与明确的入口风险",
    protocolResult: registerValidationNote,
    banResult: "已验证来源达到阈值或命中持续 UDP INVITE 扫描时，在应用层封禁 IP",
    icon: ShieldCheck
  },
  {
    key: "strict",
    title: "严格",
    badge: "高安全",
    desc: "限制单一来源的并发连接",
    headline: "在保护模式基础上限制单一来源的 TCP 和 TLS 连接数",
    summary: "多台设备共用出口时，请先核对并发连接上限。",
    entryResult: "与保护模式使用相同的入口规则，另限制每个来源的并发流连接",
    protocolResult: `${registerValidationNote}；其他方法仍走协议处理`,
    banResult: "与保护模式使用相同的自动封禁规则，保护成功认证共享出口",
    icon: LockKeyhole
  }
];

const selectedMode = ref<ProtectionMode>("protect");
const firewallActivationError = ref("");
const agentPlatform = computed(() => securityAgent.value.deployment ?? "linux");
const agentPlatformLabel = computed(
  () => ({ windows: "Windows", linux: "Linux", docker: "Docker", compose: "Docker Compose" })[agentPlatform.value]
);
const agentHealthLabel = computed(() => {
  const agent = securityAgent.value;
  if (agent.connected) return agent.lastError ? "同步异常" : "在线";
  return agent.capability === "unsupported" ? "代理未运行" : "降级";
});
const firewallEngine = computed(() => (agentPlatform.value === "windows" ? "Windows Defender 防火墙" : "nftables"));
const firewallSetup = computed(() => {
  switch (agentPlatform.value) {
    case "windows":
      return {
        help: "在绿色包目录用管理员 PowerShell 安装服务，确认当前网络的 Windows 防火墙已启用。",
        command: ".\\install-firewall.ps1"
      };
    case "compose":
      return {
        help: "在 Linux 宿主机安装包目录执行，会重建后端容器。自定义安装目录请追加 --root 路径。",
        command: "sudo ./install.sh --firewall-only"
      };
    case "docker":
      return {
        help: "从单镜像中复制 host-tools 到宿主机，安装代理并将 /run/uvp-sip-firewall 只读挂载到容器同一路径。",
        command: "sudo ./host-tools/uvp-firewall.sh install"
      };
    default:
      return {
        help: "请在 Linux 服务器的绿色包目录启动代理后再重试。",
        command: "sudo ./uvp-gb28181-service-install.sh --firewall-only"
      };
  }
});
const firewallGuideUrl = "https://uvplatform.com/blog/tutorials/linux-green-package-sip-firewall";
const ruleDrawerVisible = ref(false);
const editingRuleKind = ref<RuleKind>("blacklist");
const ruleType = ref<AccessRule["type"]>("IP");
const ruleValue = ref("");
const ruleNote = ref("");
const ruleFormModel = computed(() => ({
  type: ruleType.value,
  value: ruleValue.value,
  note: ruleNote.value
}));
const maxUdpThreshold = ref(120);
const banThreshold = ref(100);
type NumberFieldInstance = InstanceType<typeof SNumberField>;
const maxUdpThresholdField = ref<NumberFieldInstance | null>(null);
const banThresholdField = ref<NumberFieldInstance | null>(null);
const refreshCountdown = ref(10);
const dataUnavailable = ref(false);
const chartElement = ref<HTMLElement | null>(null);
let chart: VChart | null = null;
let resizeObserver: ResizeObserver | null = null;
let themeObserver: MutationObserver | null = null;
let refreshTimer: number | null = null;
let refreshInFlight = false;
let refreshRequested = false;

// 台账数据本身由后端按已提交条件分页返回，这里不再做本页过滤 ——
// 保留"本页过滤"会让分页 total 与可见行数对不上，也搜不到其它页的记录。
const currentRules = computed(() => (activeTab.value === "allowlist" ? allowRules.value : blackRules.value));
const currentRulePage = computed(() => (activeTab.value === "allowlist" ? allowRulePage.value : blackRulePage.value));
const currentRulePageSize = computed(() => (activeTab.value === "allowlist" ? allowRulePageSize.value : blackRulePageSize.value));
const currentRuleTotal = computed(() => (activeTab.value === "allowlist" ? allowRuleTotal.value : blackRuleTotal.value));
const eventPagination = computed(() => ({
  total: eventTotal.value,
  current: eventPage.value,
  pageSize: eventPageSize.value,
  showTotal: true,
  showJumper: true,
  showPageSize: true,
  pageSizeOptions: tablePageSizeOptions
}));
const rulePagination = computed(() => ({
  total: currentRuleTotal.value,
  current: currentRulePage.value,
  pageSize: currentRulePageSize.value,
  showTotal: true,
  showJumper: true,
  showPageSize: true,
  pageSizeOptions: tablePageSizeOptions
}));
const selectedModeConfig = computed(() => protectionModes.find(item => item.key === selectedMode.value) ?? protectionModes[1]);
const trendHistory = ref<Partial<Record<SecurityTrendPeriod, SecurityTrend>>>({});
const trendErrors = ref<Partial<Record<SecurityTrendPeriod, boolean>>>({});
const pendingTrends = new Set<SecurityTrendPeriod>();
const currentTrend = computed(() => trendHistory.value[period.value]);
const trendData = computed(() => buildSecurityTrend(currentTrend.value?.points ?? [], period.value));
const trendInterval = computed(() => {
  const seconds = currentTrend.value?.bucketSeconds;
  if (!seconds) return "";
  return seconds === 3600 ? "每小时" : seconds === 60 ? "每分钟" : `每 ${seconds / 60} 分钟`;
});
const recognizedCount = computed(() =>
  securityEvents.value.reduce((total, item) => total + Math.max(0, Number(item.count) || 0), 0)
);
const blockedCount = computed(() =>
  securityEvents.value.reduce(
    (total, item) => total + (["drop", "ban"].includes(item.action) ? Math.max(0, Number(item.count) || 0) : 0),
    0
  )
);
const overviewEvents = computed(() =>
  (securitySnapshot.value?.events || [])
    .slice()
    .sort((left, right) => Date.parse(right.lastSeenAt) - Date.parse(left.lastSeenAt))
    .map((item, index) => mapEvent(item, index))
);
const overviewBans = computed(() =>
  (securitySnapshot.value?.bans || [])
    .filter(item => item.status === "active" || item.status === "agent_failed")
    .map((item, index) => mapBan(item, index))
);
// 总览计数取快照（全量、不受台账筛选和分页影响），不要用列表接口的 total。
const attentionCount = computed(() => overviewBans.value.length + (allowOverviewTotal.value > 0 ? 1 : 0));
const currentMode = computed(() => securityPolicy.value?.mode ?? securitySnapshot.value?.mode);
const currentModeConfig = computed(() => protectionModes.find(item => item.key === currentMode.value));
const degraded = computed(() => securitySnapshot.value?.persistent === false);
const hostEnabled = computed(
  () => ["protect", "strict"].includes(currentMode.value ?? "") && securityAgent.value.connected && !securityAgent.value.lastError
);
const enabledDefenseLayers = computed(() => 1 + (hostEnabled.value ? 1 : 0));
const activeBans = computed(() => overviewBans.value.filter(item => item.applicationActive));
const savingPolicy = ref(false);
const draftChanged = computed(
  () =>
    !!securityPolicy.value &&
    (selectedMode.value !== securityPolicy.value.mode ||
      maxUdpThreshold.value !== securityPolicy.value.maxUdpPerWindow ||
      banThreshold.value !== securityPolicy.value.banScore)
);
let savedRevision = 0;
function acceptPolicy(policy: SecurityPolicy) {
  securityPolicy.value = policy;
  selectedMode.value = policy.mode;
  maxUdpThreshold.value = policy.maxUdpPerWindow;
  banThreshold.value = policy.banScore;
}
const policyWindowLabel = computed(() => (securityPolicy.value ? `${securityPolicy.value.window} 秒窗口` : "策略窗口读取中"));
const shortWindowInviteRuleLabel = computed(() =>
  formatShortWindowInviteRule(securityPolicy.value?.window, securityPolicy.value?.banScore)
);
const lowFrequencyInviteRuleLabel = "10 分钟累计 10 次未授权 INVITE";
const sourceVerificationNote =
  "常规封禁要求真实 TCP 或平台回程验证。未验证的 UDP REGISTER 枚举只拒绝并记录。公网 UDP INVITE 持续扫描可独立触发永久封禁。白名单和已认证设备的共享出口受保护。";
const automaticBanTTLLabel = computed(() =>
  formatAutomaticBanTTL(
    securityPolicy.value?.banTTLs || [],
    securityPolicy.value?.permanentAutoBan === true,
    securityPolicy.value?.banScore
  )
);
const liveStatus = computed(() => {
  if (dataUnavailable.value) return { label: "数据不可用", color: "red" as const };
  if (degraded.value) return { label: "内存降级", color: "red" as const };
  if (securitySnapshot.value?.persistenceError) return { label: "数据同步异常", color: "red" as const };
  if (!currentMode.value) return { label: "读取状态中", color: "orange" as const };
  if (currentMode.value === "observe") return { label: "观察（不自动封 IP）", color: "orange" as const };
  if (securitySnapshot.value?.autoBanEnabled === false) return { label: "自动封禁已关闭", color: "orange" as const };
  return {
    label: hostEnabled.value ? "防护运行中" : "应用层防护运行中",
    color: hostEnabled.value ? ("green" as const) : ("orange" as const)
  };
});
const agentStatus = computed(() => {
  if (securityAgent.value.connected && securityAgent.value.lastError) {
    return { title: "主机防火墙同步异常", detail: securityAgent.value.lastError, label: "待重试", color: "red" };
  }
  if (currentMode.value === "observe" || currentMode.value === "protect_app") {
    return {
      title: "当前策略未启用主机封禁",
      detail: securityAgent.value.connected
        ? "代理在线"
        : securityAgent.value.capability === "unsupported"
          ? "代理未安装或未运行"
          : securityAgent.value.lastError || "代理未连接",
      label: "未启用",
      color: "gray"
    };
  }
  if (securityAgent.value.connected) {
    return {
      title: "主机防火墙联动正常",
      detail: `最后心跳 ${formatAgentHeartbeat(securityAgent.value.checkedAt)} · 已应用 ${securityAgent.value.appliedRules} 条规则`,
      label: "健康",
      color: "green"
    };
  }
  return {
    title: "主机防火墙未连接",
    detail:
      securityAgent.value.capability === "unsupported"
        ? "代理未安装或未运行，当前仅在应用层拦截"
        : securityAgent.value.lastError
          ? `${securityAgent.value.lastError} · 应用层拦截仍生效`
          : "尚未收到 Agent 心跳 · 应用层拦截仍生效",
    label: "降级",
    color: "orange"
  };
});

function formatAgentHeartbeat(checkedAt?: string) {
  if (!checkedAt) return "尚未收到";
  const timestamp = Date.parse(checkedAt);
  if (!Number.isFinite(timestamp)) return "时间未知";
  const seconds = Math.max(0, Math.floor((Date.now() - timestamp) / 1000));
  if (seconds < 60) return `${seconds} 秒前`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分钟前`;
  return `${Math.floor(minutes / 60)} 小时前`;
}

function themeColor(name: string, fallback: string) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback;
}

function buildTrendChartSpec() {
  const brand = themeColor("--uvp-brand", "#2563eb");
  const danger = themeColor("--uvp-danger", "#d14343");
  const tertiary = themeColor("--uvp-text-tertiary", "#6b7280");
  const border = themeColor("--uvp-panel-border", "#e8edf5");
  return {
    type: "line",
    data: [{ id: "trend", values: trendData.value.points }],
    xField: "time",
    yField: "value",
    seriesField: "series",
    color: [brand, danger],
    background: "transparent",
    padding: { top: 14, right: 12, bottom: 4, left: 4 },
    point: { visible: false },
    line: { style: { lineWidth: 2 } },
    area: { visible: true, style: { fillOpacity: 0.06 } },
    axes: [
      {
        orient: "left",
        grid: { visible: true, style: { stroke: border, lineDash: [3, 4] } },
        label: { style: { fill: tertiary, fontSize: 11 } },
        domainLine: { visible: false },
        tick: { visible: false }
      },
      {
        orient: "bottom",
        label: { autoHide: true, autoRotate: false, style: { fill: tertiary, fontSize: 11 } },
        domainLine: { style: { stroke: border } },
        tick: { visible: false, tickStep: { "1h": 10, "24h": 48, "7d": 24 }[period.value] }
      }
    ],
    legends: { visible: false },
    tooltip: {
      mark: {
        content: [{ key: (datum: { series: string }) => datum.series, value: (datum: { value: number }) => `${datum.value} 次` }]
      }
    },
    animationAppear: { duration: 360, easing: "cubicOut" },
    animationUpdate: { duration: 220, easing: "cubicOut" }
  } as any;
}

function renderTrendChart() {
  if (!chartElement.value || activeTab.value !== "overview" || !trendData.value.hasData) {
    chart?.release();
    chart = null;
    return;
  }
  const spec = buildTrendChartSpec();
  if (!chart) {
    chart = new VChart(spec, { dom: chartElement.value });
    chart.renderSync();
    return;
  }
  // 与仪表盘一致：保留实例做增量更新，数据变化走 update 过渡动画而不是整图重画。
  chart.updateSpecSync(spec, true);
  chart.renderSync();
}

function openRuleDrawer(kind: RuleKind) {
  editingRuleKind.value = kind;
  ruleType.value = kind === "blacklist" ? "IP" : "CIDR";
  ruleValue.value = "";
  ruleNote.value = "";
  ruleDrawerVisible.value = true;
}

function uiRuleType(type: SecurityAccessRule["matchType"]): AccessRule["type"] {
  return type === "user_agent" ? "User-Agent" : (type.toUpperCase() as AccessRule["type"]);
}

function mapRule(rule: SecurityAccessRule): AccessRule {
  const ban = rule.origin === "auto" && rule.ban ? mapBan(rule.ban, 0) : undefined;
  return {
    key: ban ? "auto:" + ban.decisionId : "manual:" + rule.id,
    origin: rule.origin || "manual",
    ban,
    firewallState: rule.firewallState || "inactive",
    created: new Date(rule.createdAt).toLocaleString(),
    id: rule.id,
    listType: rule.listType,
    matchType: rule.matchType,
    type: uiRuleType(rule.matchType),
    value: rule.matchValue,
    note: ban?.reason || rule.note,
    scope: rule.scope,
    expires: rule.expiresAt ? new Date(rule.expiresAt).toLocaleString() : "永久",
    expiresAt: rule.expiresAt,
    enabled: rule.status === "enabled"
  };
}

// 等级优先取服务端下发的 severity（筛选就按它算），快照接口不带时才本地兜底。
// ⛔ 本地兜底必须与 server/app/gb28181/security/severity.go 的 EventSeverityFor 一致。
function eventSeverityLabel(event: SecurityEventAggregate): SecurityEvent["severity"] {
  if (event.severity) {
    return event.severity === "high" ? "高危" : event.severity === "medium" ? "中危" : "低危";
  }
  return event.action === "ban" || isHighRiskSecurityReason(event.reason) ? "高危" : event.action === "drop" ? "中危" : "低危";
}

function mapEvent(event: SecurityEventAggregate, index: number, offset = 0): SecurityEvent {
  const location = event.riskScope === "device" ? `设备 ${event.deviceId || "未知"}` : "来源 IP";
  return {
    id: offset + index + 1,
    severity: eventSeverityLabel(event),
    source: event.sourceIp,
    location,
    method: event.method || "未知",
    userAgent: event.userAgent || "未上报",
    rule: formatSecurityReason(event.reason),
    action: formatSecurityAction(event.action),
    disposition: formatSecurityDisposition(event.disposition),
    count: event.count,
    time: new Date(event.lastSeenAt).toLocaleString()
  };
}

function mapBan(ban: FirewallBan, index: number, offset = 0): AutoBanRecord {
  const decision = ban.decision;
  const applied = ban.agentState === "applied";
  const location = decision.riskScope === "device" ? `设备 ${decision.deviceId || "未知"}` : "来源 IP";
  return {
    id: offset + index + 1,
    decisionId: decision.decisionId,
    source: decision.sourceIp,
    location,
    method: decision.triggerMethod || "未知",
    reason: formatSecurityReason(decision.reason),
    evidence:
      decision.reason === "udp_invite_id_scan"
        ? `${decision.windowSeconds || 600} 秒内至少 ${decision.triggerCount} 个不同非法 ID，持续至少 30 秒`
        : `${decision.windowSeconds || 0} 秒内 ${decision.triggerCount || 0} 次，阈值 ${decision.triggerThreshold || decision.score}，累计评分 ${decision.score}`,
    mode: decision.policyMode === "strict" ? "严格" : decision.policyMode === "protect_app" ? "仅应用层" : "保护",
    applicationActive: ban.applicationActive ?? currentMode.value !== "observe",
    firewallState: applied
      ? "已生效"
      : ban.agentState === "failed"
        ? "同步失败"
        : ["inactive", "unsupported"].includes(ban.agentState)
          ? "未启用"
          : "待同步",
    createdAt: new Date(decision.createdAt).toLocaleTimeString(),
    expires: formatRemaining(decision.createdAt, decision.ttl, Date.now(), decision.permanent === true),
    blocked: ban.blockedCountAfterBan || 0
  };
}

// Keep each period independent so a slow response cannot replace a newer selection.
async function refreshTrend() {
  const selected = period.value;
  if (activeTab.value !== "overview" || pendingTrends.has(selected)) return;
  pendingTrends.add(selected);
  try {
    const result = await getSecurityTrend(selected);
    if (result.code !== 0 || !Array.isArray(result.data?.points)) {
      trendErrors.value[selected] = true;
      return;
    }
    trendHistory.value[selected] = result.data;
    trendErrors.value[selected] = false;
  } catch {
    trendErrors.value[selected] = true;
  } finally {
    pendingTrends.delete(selected);
  }
}

async function refreshPreview(showMessage = false, forceLists = false) {
  if (showMessage) refreshCountdown.value = 10;
  if (refreshInFlight) {
    if (forceLists || showMessage) refreshRequested = true;
    return;
  }
  refreshInFlight = true;
  void refreshTrend();
  const revision = savedRevision;
  try {
    const shouldRefreshEvents = forceLists || showMessage || eventPage.value === 1;
    const shouldRefreshBlackRules = forceLists || showMessage || blackRulePage.value === 1;
    const shouldRefreshAllowRules = forceLists || showMessage || allowRulePage.value === 1;
    const [snapshot, eventResult, policy, black, allow, agentHealth] = await Promise.all([
      getSecuritySnapshot(),
      shouldRefreshEvents
        ? listSecurityEvents({ page: eventPage.value, pageSize: eventPageSize.value, ...eventQuery.value })
        : Promise.resolve(null),
      getSecurityPolicy(),
      shouldRefreshBlackRules
        ? listSecurityAccessRules("blacklist", {
            page: blackRulePage.value,
            pageSize: blackRulePageSize.value,
            ...blackQuery.value
          })
        : Promise.resolve(null),
      shouldRefreshAllowRules
        ? listSecurityAccessRules("allowlist", {
            page: allowRulePage.value,
            pageSize: allowRulePageSize.value,
            ...allowQuery.value
          })
        : Promise.resolve(null),
      getSecurityAgentHealth()
    ]);
    if (revision !== savedRevision) return;
    dataUnavailable.value = snapshot.code !== 0 || !snapshot.data || policy.code !== 0 || !policy.data;
    if (snapshot.code === 0 && snapshot.data) {
      securitySnapshot.value = snapshot.data;
      securityEvents.value = snapshot.data.events || [];
      securityAgent.value = {
        ...snapshot.data.agent,
        connected: !!snapshot.data.agent?.connected,
        appliedRules: snapshot.data.agent?.appliedRules ?? 0,
        lastError: snapshot.data.agent?.lastError || "",
        checkedAt: snapshot.data.agent?.checkedAt
      };
    }
    if (agentHealth.code === 0 && agentHealth.data) {
      securityAgent.value = agentHealth.data;
    }
    if (eventResult?.code === 0) {
      const items = (eventResult.data?.items || [])
        .slice()
        .sort((left, right) => Date.parse(right.lastSeenAt) - Date.parse(left.lastSeenAt));
      eventTotal.value = eventResult.data?.total || 0;
      events.value = items.map((item, index) => mapEvent(item, index, (eventPage.value - 1) * eventPageSize.value));
    }
    if (policy.code === 0 && policy.data && !savingPolicy.value) {
      if (draftChanged.value) securityPolicy.value = policy.data;
      else acceptPolicy(policy.data);
    }
    if (black?.code === 0) {
      blackRuleTotal.value = black.data?.total || 0;
      const lastPage = Math.max(1, Math.ceil(blackRuleTotal.value / blackRulePageSize.value));
      if (blackRulePage.value > lastPage) {
        blackRulePage.value = lastPage;
        refreshRequested = true;
      }
      blackRules.value = (black.data?.items || []).map(mapRule);
    }
    if (allow?.code === 0) {
      allowRuleTotal.value = allow.data?.total || 0;
      const lastPage = Math.max(1, Math.ceil(allowRuleTotal.value / allowRulePageSize.value));
      if (allowRulePage.value > lastPage) {
        allowRulePage.value = lastPage;
        refreshRequested = true;
      }
      // 总览的"待处理"计数只认同口径（无筛选）的总数，否则查一次白名单就把建议数算小。
      if (isEmptyQuery(allowQuery.value)) allowOverviewTotal.value = allowRuleTotal.value;
      allowRules.value = (allow.data?.items || []).map(mapRule);
    }
    if (showMessage) Message.success("安全数据已刷新");
  } catch (error: any) {
    dataUnavailable.value = true;
    Message.warning(error?.message || "安全数据暂时不可用");
  } finally {
    refreshInFlight = false;
    if (refreshRequested) {
      refreshRequested = false;
      await refreshPreview(false, true);
    }
  }
}

function handleEventPageChange(page: number) {
  eventPage.value = page;
  void refreshPreview(false, true);
}
function handleEventPageSizeChange(pageSize: number) {
  eventPageSize.value = pageSize;
  eventPage.value = 1;
  void refreshPreview(false, true);
}
async function runQuery(tab: "events" | "rules") {
  querying.value = tab;
  try {
    await refreshPreview(false, true);
  } finally {
    querying.value = "";
  }
}
function applyEventQuery() {
  const severity = severityParam(eventSeverity.value);
  eventQuery.value = { keyword: normalizeKeyword(eventSearch.value), ...(severity ? { severity } : {}) };
  eventPage.value = 1;
  return runQuery("events");
}
function applyRuleQuery() {
  const matchType = matchTypeParam(ruleTypeFilter.value);
  const status = statusParam(ruleStatusFilter.value);
  const query = {
    keyword: normalizeKeyword(ruleSearch.value),
    ...(matchType ? { matchType } : {}),
    ...(status ? { status } : {})
  };
  if (activeTab.value === "allowlist") {
    allowQuery.value = query;
    allowRulePage.value = 1;
  } else {
    blackQuery.value = {
      ...query,
      origin: originFilter.value,
      ...(firewallFilter.value !== "all" ? { firewallState: firewallFilter.value } : {})
    };
    blackRulePage.value = 1;
  }
  return runQuery("rules");
}
function resetEventSearch() {
  eventSeverity.value = RISK_ANY;
  eventSearch.value = "";
  return applyEventQuery();
}
function showAutomaticBans() {
  activeTab.value = "blacklist";
  originFilter.value = "auto";
  firewallFilter.value = "all";
  ruleSearch.value = "";
  ruleStatusFilter.value = STATE_ANY;
  ruleTypeFilter.value = TYPE_ANY;
  return applyRuleQuery();
}
function resetRuleSearch() {
  originFilter.value = "all";
  firewallFilter.value = "all";
  ruleSearch.value = "";
  ruleTypeFilter.value = TYPE_ANY;
  ruleStatusFilter.value = STATE_ANY;
  return applyRuleQuery();
}
function handleRulePageChange(page: number) {
  if (activeTab.value === "allowlist") allowRulePage.value = page;
  else blackRulePage.value = page;
  void refreshPreview(false, true);
}
function handleRulePageSizeChange(pageSize: number) {
  if (activeTab.value === "allowlist") {
    allowRulePageSize.value = pageSize;
    allowRulePage.value = 1;
  } else {
    blackRulePageSize.value = pageSize;
    blackRulePage.value = 1;
  }
  void refreshPreview(false, true);
}

function stopLiveRefresh() {
  if (refreshTimer !== null) {
    window.clearInterval(refreshTimer);
    refreshTimer = null;
  }
}

function startLiveRefresh() {
  stopLiveRefresh();
  refreshCountdown.value = 10;
  if (!live.value) return;
  refreshTimer = window.setInterval(() => {
    refreshCountdown.value -= 1;
    if (refreshCountdown.value <= 0) {
      refreshCountdown.value = 10;
      void refreshPreview();
    }
  }, 1000);
}

async function saveRule() {
  if (!ruleValue.value.trim()) {
    Message.warning("请输入匹配内容");
    return;
  }
  const type = ruleType.value === "User-Agent" ? "user_agent" : (ruleType.value.toLowerCase() as "ip" | "cidr");
  const result = await createSecurityAccessRule({
    listType: editingRuleKind.value === "blacklist" ? "blacklist" : "allowlist",
    matchType: type,
    matchValue: ruleValue.value.trim(),
    scope: ruleType.value === "User-Agent" ? "public" : "all_sip",
    status: "enabled",
    note: ruleNote.value.trim() || "手动添加"
  });
  if (result.code !== 0) {
    Message.error(result.message || "规则保存失败");
    return;
  }
  ruleDrawerVisible.value = false;
  if (activeTab.value === editingRuleKind.value) await resetRuleSearch();
  else await refreshPreview(false, true);
  reportRuleChange("规则已保存", type);
}

function reportRuleChange(message: string, type: SecurityAccessRule["matchType"]) {
  if (
    type !== "user_agent" &&
    ["protect", "strict"].includes(currentMode.value || "") &&
    (!hostEnabled.value || dataUnavailable.value)
  ) {
    Message.warning(message + "，主机防火墙同步尚未确认，请检查代理状态");
    return;
  }
  Message.success(message);
}

async function toggleRule(rule: AccessRule, enabled: boolean) {
  try {
    const result = await updateSecurityAccessRule(rule.id, buildAccessRuleTogglePayload(rule, enabled));
    if (result.code !== 0) {
      Message.error(result.message || "规则状态更新失败");
      return;
    }
    rule.enabled = enabled;
    await refreshPreview(false, true);
    reportRuleChange(enabled ? "规则已启用" : "规则已停用", rule.matchType);
  } catch {
    await refreshPreview(false, true);
  }
}

function toggleRuleFromEvent(rule: AccessRule, value: unknown) {
  return toggleRule(rule, value === true);
}

async function removeRule(rule: AccessRule) {
  const id = rule.id;
  const result = await deleteSecurityAccessRule(id);
  if (result.code !== 0) {
    Message.error(result.message || "规则删除失败");
    return;
  }
  await refreshPreview(false, true);
  reportRuleChange("规则已移除", rule.matchType);
}

function showBanEvents(item: AutoBanRecord) {
  // 这是"程序带条件跳转"，条件由系统给，直接提交查询（用户仍需自己点查询的场景只限手工输入）。
  eventSearch.value = item.source;
  eventSeverity.value = RISK_ANY;
  activeTab.value = "events";
  void applyEventQuery();
}

async function unbanPreview(item: AutoBanRecord) {
  const result = await unbanSecurity(item.decisionId);
  if (result.code !== 0) {
    Message.error(result.message || "解除封禁失败");
    return;
  }
  await refreshPreview(false, true);
  Message.success(`${item.source} 已解除自动封禁`);
}

const promoting = ref(false);
async function promoteToBlacklist(item: AutoBanRecord) {
  if (promoting.value) return;
  promoting.value = true;
  try {
    await ensurePermanentBlacklist(item);
    activeTab.value = "blacklist";
    originFilter.value = "all";
    firewallFilter.value = "all";
    ruleSearch.value = item.source;
    ruleStatusFilter.value = STATE_ANY;
    ruleTypeFilter.value = "IP";
    await applyRuleQuery();
    Message.success(`${item.source} 已加入永久黑名单，原自动封禁保留`);
  } catch (error) {
    Message.error(error instanceof Error ? error.message : "黑名单保存失败");
  } finally {
    promoting.value = false;
  }
}

async function savePolicyPreview() {
  if (!securityPolicy.value || savingPolicy.value || degraded.value || dataUnavailable.value) return;
  const numberFieldError = maxUdpThresholdField.value?.error || banThresholdField.value?.error;
  if (numberFieldError) {
    Message.warning(numberFieldError);
    return;
  }
  firewallActivationError.value = "";
  savingPolicy.value = true;
  try {
    const result = await updateSecurityPolicy({
      ...securityPolicy.value,
      mode: selectedMode.value,
      banScore: Math.max(1, banThreshold.value),
      maxUdpPerWindow: Math.max(1, maxUdpThreshold.value)
    });
    if (result.code !== 0) {
      Message.error(result.message || "防护策略保存失败");
      return;
    }
    savedRevision++;
    acceptPolicy(result.data);
    await refreshPreview(false, true);
    Message.success("防护策略已保存");
  } catch (error) {
    const failure = isAxiosError<{ errorCode?: string; message?: string; data?: SecurityPolicy }>(error)
      ? error.response?.data
      : undefined;
    if (failure?.errorCode === "firewall_activation_failed" && failure.data) {
      savedRevision++;
      securityPolicy.value = failure.data;
      selectedMode.value = failure.data.mode;
      maxUdpThreshold.value = failure.data.maxUdpPerWindow;
      banThreshold.value = failure.data.banScore;
      const currentMode = protectionModes.find(mode => mode.key === failure.data?.mode)?.title ?? failure.data.mode;
      firewallActivationError.value = `${failure.message || "主机防火墙联动失败。"}当前仍为「${currentMode}」。`;
      return;
    }
    Message.error(failure?.message || "防护策略保存失败");
  } finally {
    savingPolicy.value = false;
  }
}

async function copyFirewallStartCommand() {
  const copied = await writeTextToClipboard(firewallSetup.value.command);
  if (copied) Message.success("命令已复制");
  else Message.warning("复制失败，请选中命令手动复制");
}

watch(activeTab, tab => {
  if (tab !== "blacklist" && tab !== "allowlist") return;
  const q = tab === "blacklist" ? blackQuery.value : allowQuery.value;
  ruleSearch.value = q.keyword;
  ruleTypeFilter.value = q.matchType ? uiRuleType(q.matchType) : TYPE_ANY;
  ruleStatusFilter.value = q.status === "enabled" ? "已启用" : q.status === "disabled" ? "已停用" : STATE_ANY;
  originFilter.value = q.origin || "all";
  firewallFilter.value = q.firewallState || "all";
});
watch([activeTab, period], () => void refreshTrend());
watch(chartElement, (element, previous) => {
  if (previous) resizeObserver?.unobserve(previous);
  if (element) resizeObserver?.observe(element);
});

watch([activeTab, period, trendData], async () => {
  await nextTick();
  renderTrendChart();
});

watch(live, startLiveRefresh);

onMounted(async () => {
  await refreshPreview();
  startLiveRefresh();
  await nextTick();
  renderTrendChart();
  resizeObserver = new ResizeObserver(() => {
    if (chart && chartElement.value) chart.resize(chartElement.value.clientWidth, chartElement.value.clientHeight);
  });
  if (chartElement.value) resizeObserver.observe(chartElement.value);
  themeObserver = new MutationObserver(() => renderTrendChart());
  themeObserver.observe(document.body, { attributes: true, attributeFilter: ["arco-theme"] });
});

onBeforeUnmount(() => {
  chart?.release();
  resizeObserver?.disconnect();
  themeObserver?.disconnect();
  stopLiveRefresh();
});
</script>

<template>
  <main
    :class="[
      'snow-page',
      'security-preview',
      { 'security-preview--workspace': ['events', 'blacklist', 'allowlist'].includes(activeTab) }
    ]"
  >
    <div class="snow-inner uvp-page-shell-flat security-shell">
      <div class="security-nav">
        <a-tabs v-model:active-key="activeTab" class="security-tabs" type="line">
          <a-tab-pane key="overview"
            ><template #title><ShieldCheck :size="14" />安全总览</template></a-tab-pane
          >
          <a-tab-pane key="policy"
            ><template #title><SlidersHorizontal :size="14" />防护策略</template></a-tab-pane
          >
          <a-tab-pane key="events"
            ><template #title><TriangleAlert :size="14" />风险事件</template></a-tab-pane
          >
          <a-tab-pane key="blacklist"
            ><template #title><ShieldOff :size="14" />黑名单</template></a-tab-pane
          >
          <a-tab-pane key="allowlist"
            ><template #title><UserRoundCheck :size="14" />白名单</template></a-tab-pane
          >
        </a-tabs>
        <div class="tab-actions">
          <span :class="['security-live-status', `security-live-status--${liveStatus.color}`]"
            ><span class="live-dot" />{{ liveStatus.label }}</span
          >
          <a-tooltip content="刷新安全数据">
            <a-button class="uvp-page-action-btn uvp-refresh-btn" aria-label="刷新安全数据" @click="refreshPreview(true)"
              ><template #icon><RefreshCw :size="16" /></template>{{ live ? `刷新 ${refreshCountdown}s` : "刷新" }}</a-button
            >
          </a-tooltip>
          <a-button
            v-if="activeTab === 'policy'"
            type="primary"
            :disabled="degraded || dataUnavailable || !securityPolicy"
            :loading="savingPolicy"
            @click="savePolicyPreview"
            ><template #icon><Check :size="16" /></template>保存策略</a-button
          >
          <a-button
            v-else-if="['events', 'blacklist', 'allowlist'].includes(activeTab)"
            class="uvp-page-action-btn uvp-create-btn"
            :disabled="degraded"
            type="primary"
            @click="openRuleDrawer(activeTab === 'allowlist' ? 'allowlist' : 'blacklist')"
            ><template #icon><Plus :size="16" /></template>{{ activeTab === "allowlist" ? "添加白名单" : "添加黑名单" }}</a-button
          >
        </div>
      </div>

      <a-alert v-if="degraded" type="error"
        >安全模块使用临时内存配置，未恢复持久化名单，新增自动封禁已关闭。请修复数据库后重新加载服务。</a-alert
      >
      <a-alert v-else-if="securitySnapshot?.persistenceError" type="error"
        >安全数据写入或名单加载失败，系统正在重试。请检查数据库连接。</a-alert
      >
      <a-alert v-else-if="dataUnavailable" type="warning">安全数据读取失败，当前显示的状态可能已过期。</a-alert>
      <a-alert v-else-if="securityAgent.connected && securityAgent.lastError" type="warning"
        >主机防火墙同步异常，系统正在重试。请核对主机规则。</a-alert
      >
      <template v-if="activeTab === 'overview'">
        <section class="posture-panel uvp-system-panel" aria-label="当前防护状态">
          <div class="posture-main">
            <span class="shield-orbit" aria-hidden="true"><ShieldCheck :size="30" /></span>
            <div>
              <span class="section-label">当前安全态势</span>
              <h2>
                {{ degraded ? "安全模块已降级" : currentModeConfig ? currentModeConfig.title + "模式已启用" : "等待策略数据" }}
              </h2>
              <p v-if="degraded">仅临时应用层规则生效，自动封禁已关闭。</p>
              <p v-else>{{ currentModeConfig?.summary }}主机防火墙状态以 Agent 实际回报为准，云厂商边界防护尚未接入。</p>
            </div>
          </div>
          <button class="advice-block" type="button" @click="activeTab = 'policy'">
            <span><TriangleAlert :size="18" /></span>
            <span
              ><strong>{{ attentionCount ? `还有 ${attentionCount} 项待处理` : "当前没有待处理项" }}</strong
              ><small>{{
                attentionCount ? "查看自动封禁和访问名单，确认是否需要长期处理。" : "自动封禁和访问名单当前没有需要复核的项目。"
              }}</small></span
            >
            <ChevronRight :size="18" />
          </button>
        </section>

        <section class="metric-grid" aria-label="安全指标">
          <article>
            <span>已识别安全事件</span><strong>{{ recognizedCount }}</strong
            ><small class="warning"><Activity :size="13" />来自安全事件接口聚合</small>
          </article>
          <article>
            <span>应用层已拦截</span><strong>{{ blockedCount }}</strong
            ><small class="success"><ShieldCheck :size="13" />拒绝与封禁动作累计</small>
          </article>
          <article>
            <span>生效中自动封禁</span><strong>{{ activeBans.length }}</strong
            ><small
              ><Ban :size="13" />主机防火墙已生效 {{ overviewBans.filter(item => item.firewallState === "已生效").length }}</small
            >
          </article>
          <article>
            <span>主机防火墙</span><strong class="status-value">{{ agentHealthLabel }}</strong
            ><small :class="securityAgent.connected ? 'success' : 'warning'"
              ><BrickWall :size="13" />{{ securityAgent.appliedRules }} 条动态规则</small
            >
          </article>
        </section>

        <section class="overview-grid">
          <article class="uvp-system-panel chart-panel">
            <div class="panel-heading">
              <div>
                <span class="section-label">攻击趋势</span>
                <h3>识别与封禁</h3>
              </div>
              <div class="period-switch" aria-label="趋势周期">
                <button
                  v-for="item in trendPeriods"
                  :key="item"
                  type="button"
                  :class="{ active: period === item }"
                  @click="period = item"
                >
                  {{ item }}
                </button>
              </div>
            </div>
            <div class="chart-legend">
              <span><i class="detected" />识别</span><span><i class="blocked" />封禁</span
              ><b v-if="trendErrors[period] && currentTrend" class="warning" role="status">更新失败，显示上次数据</b>
              <b v-else-if="currentTrend">{{ currentTrend.persistent ? "" : "仅本次运行 · " }}{{ trendInterval }}统计</b>
            </div>
            <div v-if="trendData.hasData" ref="chartElement" class="trend-chart" aria-label="攻击识别与封禁趋势图" />
            <div v-else-if="!currentTrend" class="empty-state chart-empty" role="status">
              <strong>{{ trendErrors[period] ? "趋势数据加载失败" : "正在加载趋势数据…" }}</strong>
              <small v-if="trendErrors[period]">请稍后刷新重试。</small>
            </div>
            <div v-else class="empty-state chart-empty" role="status">
              <span class="empty-state-icon"><Activity :size="22" /></span><strong>暂无趋势数据</strong
              ><small>当前时间范围内还没有安全事件，接口收到数据后会自动更新。</small>
            </div>
          </article>

          <article class="uvp-system-panel defense-panel">
            <div class="panel-heading">
              <div>
                <span class="section-label">三层防护</span>
                <h3>防护链路</h3>
              </div>
              <a-tag color="blue">{{ enabledDefenseLayers }} / 3 已启用</a-tag>
            </div>
            <div class="defense-chain">
              <div class="defense-item pending">
                <span><CloudCog :size="19" /></span>
                <div><strong>云边界防护</strong><small>待接入云厂商 API</small></div>
                <a-tag color="orange">规划中</a-tag>
              </div>
              <i class="chain-line" />
              <div class="defense-item" :class="{ active: hostEnabled }">
                <span><BrickWall :size="19" /></span>
                <div>
                  <strong>主机防火墙</strong><small>{{ agentPlatformLabel }} · {{ firewallEngine }}</small>
                </div>
                <a-tag :color="hostEnabled ? 'green' : 'orange'"
                  ><Check v-if="hostEnabled" :size="12" />{{ agentHealthLabel }}</a-tag
                >
              </div>
              <i class="chain-line active" />
              <div class="defense-item active">
                <span><Fingerprint :size="19" /></span>
                <div><strong>应用协议防护</strong><small>限速 · 鉴权 · 风险评分</small></div>
                <a-tag color="green"><Check :size="12" />保护</a-tag>
              </div>
            </div>
          </article>
        </section>

        <section class="overview-grid lower-grid">
          <article class="uvp-system-panel signal-panel">
            <div class="panel-heading">
              <div>
                <span class="section-label">实时信号</span>
                <h3>最近高频来源</h3>
              </div>
              <button class="live-toggle" type="button" :aria-pressed="live" @click="live = !live">
                <Pause v-if="live" :size="14" /><Play v-else :size="14" />{{ live ? "自动刷新" : "已暂停" }}
              </button>
            </div>
            <div v-if="!overviewEvents.length" class="empty-state signal-empty" role="status">
              <span class="empty-state-icon"><Activity :size="22" /></span><strong>暂无高频来源</strong
              ><small>安全事件接口暂未发现重复风险来源，收到数据后会在这里显示。</small>
            </div>
            <button
              v-for="event in overviewEvents.slice(0, 3)"
              v-else
              :key="event.id"
              class="signal-row"
              type="button"
              @click="activeTab = 'events'"
            >
              <span :class="['risk-dot', event.severity === '高危' ? 'danger' : 'warning']" />
              <span
                ><strong>{{ event.source }}</strong
                ><small>{{ event.method }} · {{ event.rule }}</small></span
              >
              <b>{{ event.count }} 次</b><ChevronRight :size="16" />
            </button>
          </article>

          <article class="uvp-system-panel attention-panel">
            <div class="panel-heading">
              <div>
                <span class="section-label">待处理</span>
                <h3>安全建议</h3>
              </div>
              <span class="attention-count">{{ attentionCount }}</span>
            </div>
            <button v-if="overviewBans.length" class="attention-row" type="button" @click="showAutomaticBans">
              <span class="attention-icon danger"><Ban :size="18" /></span
              ><span
                ><strong>{{ overviewBans.length }} 条自动封禁待复核</strong
                ><small>新自动封禁永久生效，请核对来源后决定是否人工解封。</small></span
              ><ChevronRight :size="16" />
            </button>
            <button v-if="allowOverviewTotal" class="attention-row" type="button" @click="activeTab = 'allowlist'">
              <span class="attention-icon warning"><UserRoundCheck :size="18" /></span
              ><span
                ><strong>{{ allowOverviewTotal }} 条白名单规则</strong><small>可信出口加入白名单后可减少误判。</small></span
              ><ChevronRight :size="16" />
            </button>
            <div v-if="!attentionCount" class="empty-state attention-empty" role="status">
              <span class="empty-state-icon"><CheckCircle2 :size="22" /></span><strong>当前没有待处理项</strong
              ><small>安全事件、自动封禁和访问名单会在接口刷新后更新。</small>
            </div>
          </article>
        </section>
      </template>

      <section v-else-if="activeTab === 'events'" class="workspace-panel">
        <s-layout-search class="security-list-search event-search-panel">
          <template #fields>
            <div class="security-list-filter security-list-filter--keyword">
              <a-input
                v-model="eventSearch"
                allow-clear
                placeholder="IP、方法或 User-Agent"
                aria-label="筛选风险事件"
                @press-enter="applyEventQuery"
                ><template #prefix><Search :size="15" /></template
              ></a-input>
            </div>
            <div class="security-list-filter security-list-filter--status">
              <a-select v-model="eventSeverity" aria-label="风险等级"
                ><a-option>全部风险</a-option><a-option>高危</a-option><a-option>中危</a-option
                ><a-option>低危</a-option></a-select
              >
            </div>
          </template>
          <template #actions>
            <a-button type="primary" :loading="querying === 'events'" @click="applyEventQuery">查询</a-button>
            <a-button class="uvp-btn-neutral" :disabled="querying === 'events'" @click="resetEventSearch">重置</a-button>
          </template>
        </s-layout-search>
        <a-table
          class="security-table uvp-data-table"
          :data="events"
          row-key="id"
          :pagination="eventPagination"
          :scroll="{ x: 1110, y: '100%' }"
          @page-change="handleEventPageChange"
          @page-size-change="handleEventPageSizeChange"
        >
          <template #columns>
            <a-table-column title="风险" :width="90"
              ><template #cell="{ record }"
                ><span :class="['severity', record.severity === '高危' ? 'high' : record.severity === '中危' ? 'medium' : 'low']"
                  ><i />{{ record.severity }}</span
                ></template
              ></a-table-column
            >
            <a-table-column title="来源" :width="170"
              ><template #cell="{ record }"
                ><strong class="mono">{{ record.source }}</strong
                ><small class="cell-subline">{{ record.location }}</small></template
              ></a-table-column
            >
            <a-table-column title="方法" data-index="method" :width="100" />
            <a-table-column title="User-Agent" data-index="userAgent" :width="190" ellipsis tooltip />
            <a-table-column title="识别规则" data-index="rule" :width="200" />
            <a-table-column title="处理结果" :width="200">
              <template #cell="{ record }">
                <span>{{ record.action }}</span>
                <small class="cell-subline">{{ record.disposition }}</small>
              </template>
            </a-table-column>
            <a-table-column title="次数" data-index="count" :width="80" />
            <a-table-column title="最近发生" data-index="time" :width="110" />
          </template>
        </a-table>
      </section>

      <section v-else-if="activeTab === 'blacklist' || activeTab === 'allowlist'" class="workspace-panel">
        <s-layout-search class="security-list-search rule-search-panel">
          <template #fields>
            <div class="security-list-filter security-list-filter--keyword">
              <a-input
                v-model="ruleSearch"
                allow-clear
                placeholder="匹配内容、备注或范围"
                :aria-label="`筛选${activeTab === 'blacklist' ? '黑名单' : '白名单'}`"
                @press-enter="applyRuleQuery"
                ><template #prefix><Search :size="15" /></template
              ></a-input>
            </div>
            <div v-if="activeTab === 'blacklist'" class="security-list-filter security-list-filter--status">
              <a-select v-model="originFilter" aria-label="黑名单来源">
                <a-option value="all">全部来源</a-option>
                <a-option value="auto">自动封禁</a-option>
                <a-option value="manual">手动添加</a-option>
              </a-select>
            </div>
            <div v-if="activeTab === 'blacklist'" class="security-list-filter">
              <a-select v-model="firewallFilter" aria-label="主机防火墙状态">
                <a-option value="all">全部防火墙状态</a-option>
                <a-option v-for="(label, state) in hostLabels" :key="state" :value="state">{{ label }}</a-option>
              </a-select>
            </div>
            <div class="security-list-filter security-list-filter--status">
              <a-select v-model="ruleTypeFilter" aria-label="规则类型"
                ><a-option>全部类型</a-option><a-option>IP</a-option><a-option>CIDR</a-option
                ><a-option v-if="activeTab === 'blacklist'">User-Agent</a-option></a-select
              >
            </div>
            <div class="security-list-filter security-list-filter--status">
              <a-select v-model="ruleStatusFilter" aria-label="规则状态"
                ><a-option>全部状态</a-option><a-option>已启用</a-option><a-option>已停用</a-option></a-select
              >
            </div>
          </template>
          <template #actions>
            <a-button type="primary" :loading="querying === 'rules'" @click="applyRuleQuery">查询</a-button>
            <a-button class="uvp-btn-neutral" :disabled="querying === 'rules'" @click="resetRuleSearch">重置</a-button>
          </template>
        </s-layout-search>
        <a-table
          class="security-table uvp-data-table"
          :data="currentRules"
          row-key="key"
          :pagination="rulePagination"
          :scroll="{ x: activeTab === 'blacklist' ? 1200 : 900, y: '100%' }"
          @page-change="handleRulePageChange"
          @page-size-change="handleRulePageSizeChange"
        >
          <template #columns>
            <a-table-column title="匹配内容" :width="200">
              <template #cell="{ record }">
                <strong class="mono">{{ record.value }}</strong>
                <small class="cell-subline">{{ record.type }}{{ record.ban ? " · " + record.ban.location : "" }}</small>
              </template>
            </a-table-column>
            <a-table-column v-if="activeTab === 'blacklist'" title="来源" :width="112">
              <template #cell="{ record }">
                <a-tag :color="record.origin === 'auto' ? 'orange' : 'blue'">{{
                  record.origin === "auto" ? "自动封禁" : "手动添加"
                }}</a-tag>
              </template>
            </a-table-column>
            <a-table-column :title="activeTab === 'blacklist' ? '进入原因 / 备注' : '备注'" :width="254">
              <template #cell="{ record }">
                <span class="ban-reason">{{ record.note || "—" }}</span>
                <small v-if="record.ban" class="cell-subline"
                  >{{ record.ban.method }} · {{ record.ban.mode }}模式 · 封禁后拦截 {{ record.ban.blocked }} 次</small
                >
                <small v-if="record.ban" class="cell-subline">{{ record.ban.evidence }}</small>
              </template>
            </a-table-column>
            <a-table-column v-if="activeTab === 'blacklist'" title="主机防火墙" :width="174">
              <template #cell="{ record }">
                <span v-if="record.type === 'User-Agent'">仅应用层</span>
                <a-tag
                  v-else
                  :color="
                    record.firewallState === 'applied'
                      ? 'green'
                      : record.firewallState === 'failed'
                        ? 'red'
                        : ['partial', 'pending', 'unsupported'].includes(record.firewallState)
                          ? 'orange'
                          : 'gray'
                  "
                  >{{ hostLabels[record.firewallState as RuleFirewallState] }}</a-tag
                >
              </template>
            </a-table-column>
            <a-table-column v-else title="范围" data-index="scope" :width="160" />
            <a-table-column title="添加时间 / 有效期" :width="184">
              <template #cell="{ record }"
                >{{ record.created }}<small class="cell-subline">{{ record.ban?.expires || record.expires }}</small></template
              >
            </a-table-column>
            <a-table-column title="状态" :width="100"
              ><template #cell="{ record }"
                ><a-tag v-if="record.ban" :color="record.ban.applicationActive ? 'green' : 'gray'">{{
                  record.ban.applicationActive ? "拦截中" : "已暂停"
                }}</a-tag>
                <a-tag v-else-if="record.listType === 'allowlist' && record.matchType === 'user_agent'" color="orange"
                  >不支持</a-tag
                >
                <a-tag v-else-if="record.expiresAt && Date.parse(record.expiresAt) <= Date.now()" color="gray">已过期</a-tag>
                <a-switch
                  v-else
                  :model-value="record.enabled"
                  size="small"
                  @change="toggleRuleFromEvent(record, $event)" /></template
            ></a-table-column>
            <a-table-column title="操作" :width="activeTab === 'blacklist' ? 145 : 80" fixed="right"
              ><template #cell="{ record }">
                <span v-if="record.ban" class="ban-actions">
                  <a-tooltip content="查看关联风险事件"
                    ><a-button size="small" aria-label="查看关联风险事件" @click="showBanEvents(record.ban)"
                      ><template #icon><Search :size="14" /></template></a-button
                  ></a-tooltip>
                  <a-tooltip content="追加永久手动黑名单，保留自动封禁"
                    ><a-button
                      size="small"
                      aria-label="追加永久手动黑名单"
                      :disabled="promoting"
                      @click="promoteToBlacklist(record.ban)"
                      ><template #icon><Ban :size="14" /></template></a-button
                  ></a-tooltip>
                  <a-tooltip content="解除自动封禁，保留手动规则"
                    ><a-button size="small" status="danger" aria-label="解除自动封禁" @click="unbanPreview(record.ban)"
                      ><template #icon><ShieldCheck :size="14" /></template></a-button
                  ></a-tooltip>
                </span>
                <a-tooltip v-else content="删除规则"
                  ><a-button type="text" status="danger" aria-label="删除规则" @click="removeRule(record)"
                    ><template #icon><Trash2 :size="16" /></template></a-button></a-tooltip></template
            ></a-table-column>
          </template>
        </a-table>
      </section>

      <section v-else class="workspace-panel policy-workspace">
        <a-alert v-if="draftChanged" type="info"
          >当前有未保存的修改，正在执行{{ currentModeConfig?.title }}模式。<a-button
            type="text"
            size="small"
            @click="securityPolicy && acceptPolicy(securityPolicy)"
            >撤销修改</a-button
          ></a-alert
        >
        <a-alert v-if="firewallActivationError" type="warning" show-icon>
          <template #title>{{ firewallActivationError }}</template>
          <div>{{ firewallSetup.help }}</div>
          <code>{{ firewallSetup.command }}</code>
          <a-button type="text" size="small" @click="copyFirewallStartCommand">复制命令</a-button>
          <a v-if="agentPlatform === 'linux'" :href="firewallGuideUrl" target="_blank" rel="noopener noreferrer">查看官网教程</a>
        </a-alert>
        <div class="mode-selector" role="radiogroup" aria-label="防护模式">
          <button
            v-for="mode in protectionModes"
            :key="mode.key"
            type="button"
            :class="['mode-option', `mode-${mode.key}`, { active: selectedMode === mode.key }]"
            :aria-checked="selectedMode === mode.key"
            role="radio"
            @click="selectedMode = mode.key"
          >
            <span class="mode-icon"><component :is="mode.icon" :size="20" /></span>
            <span class="mode-copy"
              ><span class="mode-heading"
                ><strong>{{ mode.title }}</strong
                ><em>{{ mode.badge }}</em></span
              ><small>{{ mode.desc }}</small></span
            >
            <CheckCircle2 v-if="selectedMode === mode.key" class="mode-check" :size="18" />
          </button>
        </div>
        <section :class="['mode-explainer', `mode-${selectedModeConfig.key}`]" aria-live="polite">
          <div class="mode-explainer-heading">
            <span><component :is="selectedModeConfig.icon" :size="22" /></span>
            <div>
              <small>{{ selectedModeConfig.title }}模式启用后</small>
              <h3>{{ selectedModeConfig.headline }}</h3>
              <p>{{ selectedModeConfig.summary }}</p>
            </div>
          </div>
          <div class="mode-result-grid">
            <article>
              <span>入口与速率</span
              ><strong
                >{{ selectedModeConfig.entryResult
                }}<template v-if="selectedMode === 'strict' && securityPolicy"
                  >，每个来源最多 {{ securityPolicy.maxTcpConnections }} 条</template
                ></strong
              >
            </article>
            <article>
              <span>协议鉴权</span><strong>{{ selectedModeConfig.protocolResult }}</strong>
            </article>
            <article>
              <span>风险升级</span><strong>{{ selectedModeConfig.banResult }}</strong>
            </article>
          </div>
        </section>
        <div class="policy-grid">
          <div class="policy-section">
            <div class="policy-title">
              <span><Activity :size="18" /></span>
              <div>
                <h3>自动防护规则</h3>
                <p>控制异常来源何时被识别并升级处理。</p>
              </div>
            </div>
            <div class="setting-row">
              <span
                ><strong>重复攻击自动封禁</strong
                ><small
                  >{{ selectedMode === "observe" ? "观察模式仅记录" : "已验证来源达到任一条件即封禁" }}；短期
                  {{ shortWindowInviteRuleLabel }}；固定低频 {{ lowFrequencyInviteRuleLabel }}。</small
                ></span
              ><a-tag :color="selectedMode === 'observe' ? 'orange' : 'green'">{{
                selectedMode === "observe" ? "观察模式不执行" : automaticBanTTLLabel
              }}</a-tag>
            </div>
            <div class="setting-row">
              <span
                ><strong>注册失败处理</strong
                ><small
                  >所有模式都校验 REGISTER 格式、鉴权和设备 ID；密码错误或单一非法 ID
                  会拒绝并提示检查配置，修正后可重新注册。</small
                ></span
              ><a-tag color="blue">可修正重试</a-tag>
            </div>
            <div class="setting-row">
              <span
                ><strong>扫描器特征识别</strong
                ><small
                  >同一公网 IP 在 10 分钟内发起未授权 UDP INVITE，使用至少 20 个不同的非法 From ID，且持续至少 30
                  秒，即使来源未验证也会自动加入永久黑名单。重复 ID 只计一次，观察模式仅记录。</small
                ></span
              ><a-tag :color="selectedMode === 'observe' ? 'orange' : 'green'">{{
                selectedMode === "observe" ? "仅记录" : "自动封禁"
              }}</a-tag>
            </div>
            <div class="setting-row">
              <span
                ><strong>入口速率阈值</strong
                ><small>按来源 IP 和传输协议统计未知 SIP 方法请求 · {{ policyWindowLabel }}</small></span
              >
              <div class="threshold-control">
                <s-number-field ref="maxUdpThresholdField" v-model="maxUdpThreshold" :min="1" :max="100000" required /><span
                  >次/窗口</span
                >
              </div>
            </div>
            <div class="setting-row">
              <span
                ><strong>风险累计封禁阈值</strong
                ><small
                  >已验证来源按 INVITE、REGISTER、MESSAGE 等事件累计风险。持续 UDP INVITE 扫描单独判定，不受此分值影响。</small
                ></span
              >
              <div class="threshold-control">
                <s-number-field ref="banThresholdField" v-model="banThreshold" :min="1" :max="10000" required /><span
                  >风险分</span
                >
              </div>
            </div>
            <div class="setting-row">
              <span
                ><strong>来源验证门禁</strong><small>{{ sourceVerificationNote }}</small></span
              ><a-tag color="blue">自动校验</a-tag>
            </div>
          </div>
          <div class="policy-section">
            <div class="policy-title">
              <span><BrickWall :size="18" /></span>
              <div>
                <h3>主机防火墙</h3>
                <p>{{ agentPlatformLabel }} · {{ firewallEngine }} · 仅拦截 SIP 端口的入站流量</p>
              </div>
            </div>
            <div class="setting-row">
              <span
                ><strong>联动主机防火墙</strong
                ><small>保护和严格模式下，自动封禁的来源 IP 同步至主机防火墙，仅拦截 SIP 端口。</small></span
              ><a-tag :color="securityAgent.connected ? 'green' : 'orange'">{{
                securityAgent.connected ? "Agent 已连接" : "Agent 未连接"
              }}</a-tag>
            </div>
            <div class="agent-status">
              <span :class="['agent-icon', { warning: !securityAgent.connected }]"
                ><CheckCircle2 v-if="securityAgent.connected" :size="22" /><TriangleAlert v-else :size="22" /></span
              ><span
                ><strong>{{ agentStatus.title }}</strong
                ><small>{{ agentStatus.detail }}</small></span
              ><a-tag :color="agentStatus.color">{{ agentStatus.label }}</a-tag>
            </div>
            <details v-if="!securityAgent.connected && !firewallActivationError" class="firewall-install">
              <summary>如何启用主机防火墙联动</summary>
              <p>{{ firewallSetup.help }}</p>
              <code>{{ firewallSetup.command }}</code>
              <a-button type="text" size="small" @click="copyFirewallStartCommand">复制命令</a-button>
            </details>
            <div class="ttl-row">
              <span
                ><strong>自动封禁有效期</strong><small>新自动封禁永久生效，需人工解封；历史限时记录保留原到期时间。</small></span
              ><a-tag color="orange">{{ automaticBanTTLLabel }}</a-tag>
            </div>
            <div class="cloud-roadmap">
              <CloudCog :size="18" /><span
                ><strong>云厂商防火墙联动</strong><small>当前系统未接入云厂商 API，暂不宣称已生效。</small></span
              ><a-tag color="orange">未接入</a-tag>
            </div>
          </div>
        </div>
      </section>
    </div>

    <a-modal
      v-model:visible="ruleDrawerVisible"
      modal-class="uvp-system-dialog security-rule-dialog"
      :title="editingRuleKind === 'blacklist' ? '新增黑名单规则' : '新增白名单规则'"
      :width="560"
      :footer="false"
      unmount-on-close
    >
      <div class="drawer-intro">
        <span :class="editingRuleKind"
          ><Ban v-if="editingRuleKind === 'blacklist'" :size="20" /><UserRoundCheck v-else :size="20"
        /></span>
        <div>
          <strong>{{ editingRuleKind === "blacklist" ? "拒绝风险来源" : "放行可信来源" }}</strong>
          <p>
            {{
              editingRuleKind === "blacklist"
                ? "保护模式下，IP 和 CIDR 同步到主机防火墙，仅拦截 SIP 端口。User-Agent 仅在应用层生效。"
                : "白名单优先于手动黑名单和自动封禁，注册仍需鉴权。"
            }}
          </p>
        </div>
      </div>
      <p class="rule-duration-hint">新增规则永久有效，可随时停用或删除。</p>
      <a-form :model="ruleFormModel" layout="vertical" class="rule-form">
        <a-form-item label="规则类型"
          ><a-radio-group v-model="ruleType" type="button"
            ><a-radio value="IP">IP</a-radio><a-radio value="CIDR">CIDR</a-radio
            ><a-radio v-if="editingRuleKind === 'blacklist'" value="User-Agent">User-Agent</a-radio></a-radio-group
          ></a-form-item
        >
        <a-form-item label="匹配内容" required
          ><a-input
            v-model="ruleValue"
            allow-clear
            :placeholder="
              ruleType === 'IP' ? '例如 203.0.113.12' : ruleType === 'CIDR' ? '例如 203.0.113.0/24' : '例如 friendly-scanner*'
            "
        /></a-form-item>
        <a-form-item label="备注"
          ><a-textarea v-model="ruleNote" allow-clear placeholder="说明规则用途，方便后续复核" :max-length="80" show-word-limit
        /></a-form-item>
      </a-form>
      <a-alert v-if="editingRuleKind === 'allowlist'" type="warning"
        >IP 和 CIDR 白名单优先于黑名单，暂停对应来源的自动封禁。移除或停用白名单后恢复尚未到期的封禁，注册仍需鉴权。</a-alert
      >
      <div class="drawer-actions">
        <a-button @click="ruleDrawerVisible = false" class="uvp-btn-neutral">取消</a-button
        ><a-button type="primary" @click="saveRule">保存规则</a-button>
      </div>
    </a-modal>
  </main>
</template>

<style scoped>
.firewall-install {
  margin: 12px 0;
  line-height: 1.8;
  color: var(--uvp-text-secondary);
  overflow-wrap: anywhere;
}
.firewall-install summary {
  color: var(--uvp-brand);
  cursor: pointer;
}
.rule-duration-hint {
  margin-bottom: 12px;
  color: var(--uvp-text-secondary);
}
.security-preview {
  box-sizing: border-box;
  padding: var(--uvp-main-padding);
  color: var(--uvp-text-primary);
}

.security-shell {
  width: 100%;
  min-width: 0;
  max-width: 100%;
}

.security-preview--workspace {
  overflow: hidden;
}

.security-preview--workspace .security-shell {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.security-nav,
.tab-actions,
.posture-main,
.advice-block,
.panel-heading,
.chart-legend,
.chart-legend span,
.defense-item,
.live-toggle,
.signal-row,
.rule-safety,
.policy-title,
.setting-row,
.agent-status,
.ttl-row,
.ttl-row > div,
.cloud-roadmap,
.drawer-intro,
.drawer-actions {
  display: flex;
  align-items: center;
}

.security-nav {
  flex: 0 0 auto;
  gap: 20px;
  align-items: flex-end;
  margin-bottom: 16px;
  border-bottom: 1px solid var(--uvp-panel-border);
}

.tab-actions {
  flex: 0 0 auto;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
  padding-bottom: 8px;
}
.live-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-right: 6px;
  background: var(--uvp-brand-cyan);
  border-radius: 50%;
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--uvp-brand-cyan) 14%, transparent);
}

.security-live-status {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  min-height: 32px;
  padding: 0 4px;
  font-size: 12px;
  white-space: nowrap;
}

.security-live-status--green {
  color: var(--uvp-success);
}
.security-live-status--orange {
  color: var(--uvp-warning);
}
.security-live-status--red {
  color: var(--uvp-danger);
}

.security-tabs {
  flex: 1;
  min-width: 0;
  margin-bottom: 0;
}

:deep(.security-tabs .arco-tabs-content) {
  display: none;
}

:deep(.security-tabs .arco-tabs-nav-tab-list) {
  gap: 12px;
}

:deep(.security-tabs .arco-tabs-tab) {
  display: inline-flex;
  gap: 8px;
  align-items: center;
}

:deep(.security-tabs .arco-tabs-tab svg) {
  transform: translateY(1px);
}

.uvp-system-panel,
.metric-grid article {
  background: var(--uvp-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: var(--uvp-panel-radius);
  box-shadow: var(--uvp-panel-shadow);
}

.posture-panel {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(300px, 0.65fr);
  align-items: stretch;
  overflow: hidden;
  border-color: color-mix(in srgb, var(--uvp-brand) 24%, var(--uvp-panel-border));
}

.posture-main {
  gap: 17px;
  padding: 20px 22px;
}

.shield-orbit {
  position: relative;
  display: grid;
  flex: 0 0 54px;
  place-items: center;
  width: 54px;
  height: 54px;
  color: var(--uvp-brand);
  background: var(--uvp-brand-soft);
  border-radius: 50%;
}

.shield-orbit::after {
  position: absolute;
  inset: -5px;
  content: "";
  border: 1px solid color-mix(in srgb, var(--uvp-brand) 28%, transparent);
  border-radius: 50%;
  animation: shield-pulse 2.2s ease-out infinite;
}

.section-label {
  font-size: 11px;
  font-weight: 650;
  color: var(--uvp-text-tertiary);
}

.posture-main h2 {
  margin: 4px 0 5px;
  font-size: 18px;
}

.posture-main p {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--uvp-text-secondary);
}

.advice-block {
  gap: 12px;
  width: 100%;
  padding: 16px 20px;
  color: inherit;
  text-align: left;
  cursor: pointer;
  background: var(--uvp-warning-soft);
  border: 0;
  border-left: 1px solid var(--uvp-warning-border);
  transition: background-color 0.2s ease;
}

.advice-block:hover {
  background: color-mix(in srgb, var(--uvp-warning-soft) 78%, var(--uvp-warning) 10%);
}

.advice-block > span:first-child {
  display: grid;
  flex: 0 0 34px;
  place-items: center;
  width: 34px;
  height: 34px;
  color: var(--uvp-warning);
  background: color-mix(in srgb, var(--uvp-warning) 12%, transparent);
  border-radius: 8px;
}

.advice-block > span:nth-child(2) {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.advice-block small {
  line-height: 1.45;
  color: var(--uvp-text-secondary);
}

.metric-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin-top: 12px;
}

.metric-grid article {
  min-width: 0;
  padding: 17px 18px;
}

.metric-grid article > span {
  font-size: 12px;
  color: var(--uvp-text-tertiary);
}

.metric-grid strong {
  display: block;
  margin: 7px 0 5px;
  font-size: 25px;
  font-variant-numeric: tabular-nums;
}

.metric-grid small {
  display: flex;
  gap: 5px;
  align-items: center;
  color: var(--uvp-text-secondary);
}

.metric-grid .success,
.metric-grid .status-value {
  color: var(--uvp-brand-cyan);
}

.metric-grid .warning {
  color: var(--uvp-warning);
}

.overview-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(340px, 0.65fr);
  gap: 12px;
  margin-top: 12px;
}

.chart-panel,
.defense-panel,
.signal-panel,
.attention-panel {
  min-width: 0;
  padding: 18px;
}

.panel-heading {
  gap: 16px;
  justify-content: space-between;
  min-height: 40px;
}

.panel-heading h3 {
  margin: 4px 0 0;
  font-size: 15px;
}

.period-switch {
  display: grid;
  grid-template-columns: repeat(3, 42px);
  padding: 3px;
  background: var(--uvp-table-header-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 7px;
}

.period-switch button {
  height: 27px;
  color: var(--uvp-text-tertiary);
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 5px;
}

.period-switch button.active {
  color: var(--uvp-brand-strong);
  background: var(--uvp-panel-bg);
  box-shadow: 0 1px 4px rgb(15 23 42 / 10%);
}

.chart-legend {
  gap: 16px;
  margin-top: 12px;
  font-size: 11px;
  color: var(--uvp-text-tertiary);
}

.chart-legend span {
  gap: 6px;
}

.chart-legend i {
  width: 18px;
  height: 2px;
}

.chart-legend .detected {
  background: var(--uvp-brand);
}

.chart-legend .blocked {
  background: var(--uvp-danger);
}

.chart-legend b {
  margin-left: auto;
  font-weight: 500;
}

.trend-chart {
  width: 100%;
  height: 250px;
}

.empty-state {
  display: grid;
  gap: 8px;
  place-items: center;
  align-content: center;
  min-height: 180px;
  padding: 24px 18px;
  color: var(--uvp-text-secondary);
  text-align: center;
}

.empty-state-icon {
  display: grid;
  place-items: center;
  width: 42px;
  height: 42px;
  color: var(--uvp-text-tertiary);
  background: var(--uvp-list-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 50%;
}

.empty-state strong {
  font-size: 13px;
  color: var(--uvp-text-primary);
}

.empty-state small {
  max-width: 310px;
  line-height: 1.55;
  color: var(--uvp-text-tertiary);
}

.chart-empty {
  min-height: 250px;
}

.signal-empty {
  min-height: 190px;
}

.defense-chain {
  padding-top: 13px;
}

.defense-item {
  gap: 11px;
  min-height: 58px;
  padding: 10px 12px;
  background: var(--uvp-list-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 8px;
}

.defense-item > span:first-child {
  display: grid;
  flex: 0 0 34px;
  place-items: center;
  width: 34px;
  height: 34px;
  border-radius: 8px;
}

.defense-item.pending > span:first-child {
  color: var(--uvp-warning);
  background: var(--uvp-warning-soft);
}

.defense-item.active > span:first-child {
  color: var(--uvp-brand-cyan);
  background: color-mix(in srgb, var(--uvp-brand-cyan) 12%, transparent);
}

.defense-item > div {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.defense-item small,
.signal-row small {
  line-height: 1.45;
  color: var(--uvp-text-tertiary);
}

.chain-line {
  display: block;
  width: 1px;
  height: 15px;
  margin-left: 29px;
  background: var(--uvp-warning-border);
}

.chain-line.active {
  background: color-mix(in srgb, var(--uvp-brand-cyan) 42%, var(--uvp-panel-border));
}

.lower-grid {
  grid-template-columns: minmax(0, 1fr) minmax(340px, 0.75fr);
}

.live-toggle {
  gap: 6px;
  padding: 6px 9px;
  color: var(--uvp-brand-cyan);
  cursor: pointer;
  background: var(--uvp-list-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 7px;
}

.signal-row {
  gap: 10px;
  width: 100%;
  min-height: 58px;
  padding: 10px 4px;
  color: inherit;
  text-align: left;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-bottom: 1px solid var(--uvp-panel-border);
}

.signal-row:last-child {
  border-bottom: 0;
}

.signal-row:hover {
  background: var(--uvp-table-row-hover-bg);
}

.risk-dot {
  flex: 0 0 7px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.risk-dot.danger {
  background: var(--uvp-danger);
}

.risk-dot.warning {
  background: var(--uvp-warning);
}

.signal-row > span:nth-child(2) {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.signal-row b {
  font-size: 12px;
  color: var(--uvp-text-secondary);
  white-space: nowrap;
}

.attention-row {
  display: grid;
  grid-template-columns: 36px minmax(0, 1fr) 18px;
  gap: 12px;
  align-items: center;
  width: 100%;
  min-height: 76px;
  padding: 12px;
  margin-top: 10px;
  color: inherit;
  text-align: left;
  cursor: pointer;
  background: var(--uvp-list-panel-bg);
  border: 1px solid var(--uvp-list-panel-border);
  border-radius: 8px;
}

.attention-row:hover {
  background: var(--uvp-table-row-hover-bg);
  border-color: color-mix(in srgb, var(--uvp-brand) 28%, var(--uvp-panel-border));
}

.attention-row > span:nth-child(2) {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.attention-row strong {
  font-size: 13px;
  line-height: 1.4;
}

.attention-row small {
  line-height: 1.5;
  color: var(--uvp-text-tertiary);
}

.attention-row > svg {
  justify-self: end;
  color: var(--uvp-text-tertiary);
}

.attention-count {
  display: grid;
  place-items: center;
  min-width: 26px;
  height: 26px;
  color: var(--uvp-warning);
  background: var(--uvp-warning-soft);
  border-radius: 50%;
}

.attention-icon,
.agent-icon {
  display: grid;
  flex: 0 0 36px;
  place-items: center;
  width: 36px;
  height: 36px;
  border-radius: 8px;
}

.attention-icon.danger {
  color: var(--uvp-danger);
  background: var(--uvp-danger-soft);
}

.attention-icon.warning {
  color: var(--uvp-warning);
  background: var(--uvp-warning-soft);
}

.workspace-panel {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  padding: 0;
}

.security-list-filter {
  flex: 0 1 176px;
  width: 176px;
  max-width: 100%;
}

.security-list-filter--keyword {
  flex-basis: 280px;
  width: 280px;
}

.security-list-filter--status {
  flex-basis: 128px;
  width: 128px;
}

.security-list-filter :deep(.arco-input-wrapper),
.security-list-filter :deep(.arco-select-view) {
  box-sizing: border-box;
  width: 100%;
  background: var(--uvp-search-control-bg) !important;
  border: 1px solid var(--uvp-search-secondary-btn-border) !important;
  border-radius: 10px !important;
  box-shadow: var(--uvp-search-control-shadow) !important;
}

.security-list-filter :deep(.arco-input-wrapper:focus-within),
.security-list-filter :deep(.arco-select-view.arco-select-view-focus),
.security-list-filter :deep(.arco-select-view:focus-within) {
  border-color: var(--uvp-brand) !important;
  box-shadow: var(--uvp-search-control-focus-shadow) !important;
}

.security-list-filter :deep(.arco-input::placeholder),
.security-list-filter :deep(.arco-select-view-input::placeholder) {
  color: var(--uvp-text-tertiary);
  opacity: 1;
}

.drawer-actions :deep(.arco-btn) {
  box-sizing: border-box;
  border-radius: 10px;
}

.security-table {
  flex: 1;
  min-height: 0;
  overflow: hidden;
  border: 0;
  border-radius: 0;
}

.security-preview :deep(.uvp-data-table .arco-table-cell) {
  font-size: 14px;
  line-height: 22px;
}

:deep(.security-table .arco-table-th) {
  background: var(--uvp-table-header-bg);
}

:deep(.security-table .arco-table-tr) {
  background: var(--uvp-table-row-bg);
}

:deep(.security-table .arco-table-tr:hover .arco-table-td) {
  background: var(--uvp-table-row-hover-bg);
}

.mono {
  font-family: SFMono-Regular, Consolas, monospace;
  font-variant-numeric: tabular-nums;
}

.cell-subline {
  display: block;
  margin-top: 4px;
  color: var(--uvp-text-tertiary);
}

.severity {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 4px 7px;
  border-radius: 6px;
}

.severity i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.severity.high {
  color: var(--uvp-danger);
  background: var(--uvp-danger-soft);
}

.severity.high i {
  background: var(--uvp-danger);
}

.severity.medium {
  color: var(--uvp-warning);
  background: var(--uvp-warning-soft);
}

.severity.medium i {
  background: var(--uvp-warning);
}

.severity.low {
  color: var(--uvp-brand-cyan);
  background: color-mix(in srgb, var(--uvp-brand-cyan) 10%, transparent);
}

.severity.low i {
  background: var(--uvp-brand-cyan);
}

.ban-reason {
  display: block;
  line-height: 1.45;
}

.ban-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
}

.mode-selector {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 210px), 1fr));
  gap: 10px;
  margin-bottom: 14px;
}

.mode-selector button {
  position: relative;
  display: flex;
  gap: 12px;
  align-items: center;
  min-height: 76px;
  padding: 13px 14px;
  color: inherit;
  text-align: left;
  cursor: pointer;
  background: var(--uvp-list-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 9px;
  transition:
    border-color 0.2s ease,
    background-color 0.2s ease;
}

.mode-selector button:hover {
  border-color: color-mix(in srgb, var(--uvp-brand) 35%, var(--uvp-panel-border));
}

.mode-selector button.active {
  background: var(--uvp-brand-soft);
  border-color: var(--uvp-brand);
}

.mode-icon {
  display: grid;
  flex: 0 0 40px;
  place-items: center;
  width: 40px;
  height: 40px;
  color: var(--uvp-text-secondary);
  background: var(--uvp-panel-bg);
  border-radius: 8px;
}

.mode-copy {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.mode-selector button.active .mode-icon,
.mode-selector button.active .mode-check {
  color: var(--uvp-brand-strong);
}

.mode-heading {
  display: flex;
  gap: 8px;
  align-items: center;
}

.mode-heading strong {
  font-size: 14px;
}

.mode-heading em {
  padding: 2px 6px;
  font-size: 10px;
  font-style: normal;
  font-weight: 500;
  color: var(--uvp-text-secondary);
  background: var(--uvp-table-header-bg);
  border-radius: 4px;
}

.mode-selector button.active .mode-heading em {
  color: var(--uvp-brand-strong);
  background: color-mix(in srgb, var(--uvp-brand) 10%, var(--uvp-panel-bg));
}

.mode-copy small {
  min-width: 0;
  line-height: 1.45;
  color: var(--uvp-text-tertiary);
}

.mode-check {
  flex: 0 0 18px;
}

.mode-explainer {
  margin-bottom: 14px;
  overflow: hidden;
  background: color-mix(in srgb, var(--uvp-brand) 4%, var(--uvp-list-panel-bg));
  border: 1px solid color-mix(in srgb, var(--uvp-brand) 28%, var(--uvp-panel-border));
  border-radius: 8px;
}

.mode-explainer-heading {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 15px 16px 14px;
}

.mode-explainer-heading > span {
  display: grid;
  flex: 0 0 40px;
  place-items: center;
  width: 40px;
  height: 40px;
  color: var(--uvp-brand-strong);
  background: var(--uvp-brand-soft);
  border-radius: 8px;
}

.mode-explainer-heading > div {
  min-width: 0;
}

.mode-explainer-heading small {
  font-weight: 600;
  color: var(--uvp-brand-strong);
}

.mode-explainer-heading h3,
.mode-explainer-heading p {
  margin: 0;
}

.mode-explainer-heading h3 {
  margin-top: 3px;
  font-size: 15px;
}

.mode-explainer-heading p {
  margin-top: 5px;
  font-size: 12px;
  line-height: 1.55;
  color: var(--uvp-text-secondary);
}

.mode-result-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  background: var(--uvp-list-panel-bg);
  border-top: 1px solid var(--uvp-panel-border);
}

.mode-result-grid article {
  min-width: 0;
  padding: 12px 16px 13px;
  border-right: 1px solid var(--uvp-panel-border);
}

.mode-result-grid article:last-child {
  border-right: 0;
}

.mode-result-grid span,
.mode-result-grid strong {
  display: block;
}

.mode-result-grid span {
  margin-bottom: 5px;
  font-size: 11px;
  color: var(--uvp-text-tertiary);
}

.mode-result-grid strong {
  font-size: 12px;
  line-height: 1.5;
  color: var(--uvp-text-primary);
}

.mode-explainer.mode-observe {
  background: var(--uvp-warning-soft);
  border-color: var(--uvp-warning-border);
}

.mode-explainer.mode-observe .mode-explainer-heading > span,
.mode-explainer.mode-observe .mode-explainer-heading small {
  color: var(--uvp-warning);
}

.mode-explainer.mode-strict {
  background: color-mix(in srgb, var(--uvp-danger) 4%, var(--uvp-list-panel-bg));
  border-color: color-mix(in srgb, var(--uvp-danger) 24%, var(--uvp-panel-border));
}

.mode-explainer.mode-strict .mode-explainer-heading > span,
.mode-explainer.mode-strict .mode-explainer-heading small {
  color: var(--uvp-danger);
}

.policy-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.policy-section {
  overflow: hidden;
  background: var(--uvp-list-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 9px;
}

.policy-title {
  gap: 11px;
  min-height: 70px;
  padding: 13px 16px;
  background: var(--uvp-table-header-bg);
  border-bottom: 1px solid var(--uvp-panel-border);
}

.policy-title > span {
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  color: var(--uvp-brand);
  background: var(--uvp-brand-soft);
  border-radius: 8px;
}

.policy-title h3,
.policy-title p {
  margin: 0;
}

.policy-title h3 {
  font-size: 14px;
}

.policy-title p {
  margin-top: 4px;
  font-size: 11px;
  color: var(--uvp-text-tertiary);
}

.setting-row,
.ttl-row {
  gap: 14px;
  min-height: 68px;
  padding: 11px 16px;
  border-bottom: 1px solid var(--uvp-panel-border);
}

.setting-row > span,
.ttl-row > span,
.agent-status > span:nth-child(2),
.cloud-roadmap > span:nth-child(2) {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.setting-row small,
.ttl-row small,
.agent-status small,
.cloud-roadmap small {
  line-height: 1.45;
  color: var(--uvp-text-tertiary);
}

.threshold-control {
  display: flex;
  flex: 0 0 auto;
  gap: 8px;
  align-items: center;
  color: var(--uvp-text-tertiary);
  white-space: nowrap;
}

:deep(.threshold-control .arco-input-number) {
  width: 112px;
}

.agent-status,
.cloud-roadmap {
  gap: 11px;
  min-height: 72px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--uvp-panel-border);
}

.agent-icon {
  color: var(--uvp-brand-cyan);
  background: color-mix(in srgb, var(--uvp-brand-cyan) 10%, transparent);
}

.agent-icon.warning {
  color: var(--uvp-warning);
  background: var(--uvp-warning-soft);
}

.ttl-row {
  flex-direction: column;
  align-items: flex-start;
}

.ttl-row > div {
  flex-wrap: wrap;
  gap: 5px;
}

.cloud-roadmap {
  color: var(--uvp-warning);
  background: var(--uvp-warning-soft);
  border-bottom: 0;
}

.cloud-roadmap strong {
  color: var(--uvp-text-primary);
}

.drawer-intro {
  gap: 11px;
  padding: 12px;
  margin-bottom: 18px;
  background: var(--uvp-list-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 9px;
}

.drawer-intro > span {
  display: grid;
  flex: 0 0 40px;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 8px;
}

.drawer-intro > span.blacklist {
  color: var(--uvp-danger);
  background: var(--uvp-danger-soft);
}

.drawer-intro > span.allowlist {
  color: var(--uvp-brand-cyan);
  background: color-mix(in srgb, var(--uvp-brand-cyan) 10%, transparent);
}

.drawer-intro p {
  margin: 4px 0 0;
  line-height: 1.5;
  color: var(--uvp-text-tertiary);
}

.drawer-actions {
  gap: 8px;
  justify-content: flex-end;
  margin-top: 18px;
}

@keyframes shield-pulse {
  from {
    opacity: 0.72;
    transform: scale(0.88);
  }
  to {
    opacity: 0;
    transform: scale(1.16);
  }
}

@media (width <= 1180px) {
  .posture-panel {
    grid-template-columns: 1fr;
  }
  .advice-block {
    border-top: 1px solid var(--uvp-warning-border);
    border-left: 0;
  }
  .metric-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .overview-grid,
  .lower-grid {
    grid-template-columns: 1fr;
  }
}

@media (width <= 820px) {
  .security-preview {
    padding: 16px;
  }
  .security-nav {
    flex-direction: column-reverse;
    gap: 0;
    align-items: stretch;
  }
  .tab-actions {
    justify-content: flex-end;
    width: 100%;
    padding-bottom: 6px;
  }
  .posture-panel {
    grid-template-columns: 1fr;
  }
  .mode-selector,
  .policy-grid,
  .mode-result-grid {
    grid-template-columns: 1fr;
  }
  .mode-result-grid article {
    border-right: 0;
    border-bottom: 1px solid var(--uvp-panel-border);
  }
  .mode-result-grid article:last-child {
    border-bottom: 0;
  }
  .security-list-filter,
  .security-list-filter--keyword,
  .security-list-filter--status {
    flex-basis: min(100%, 280px);
    width: min(100%, 280px);
  }
}

@media (width <= 520px) {
  .security-preview {
    padding: 12px;
  }
  .tab-actions :deep(.arco-tag) {
    display: none;
  }
  .tab-actions :deep(.arco-btn) {
    flex: 1;
  }
  :deep(.security-tabs .arco-tabs-nav-tab-list) {
    gap: 0;
  }
  :deep(.security-tabs .arco-tabs-tab) {
    padding-right: 10px;
    padding-left: 10px;
  }
  .metric-grid {
    grid-template-columns: 1fr;
  }
  .posture-main {
    align-items: flex-start;
    padding: 17px;
  }
  .shield-orbit {
    flex-basis: 46px;
    width: 46px;
    height: 46px;
  }
  .chart-panel,
  .defense-panel,
  .signal-panel,
  .attention-panel {
    padding: 14px;
  }
  .period-switch {
    grid-template-columns: repeat(3, 36px);
  }
  .chart-legend b {
    display: none;
  }
  .trend-chart {
    height: 220px;
  }
  .drawer-actions :deep(.arco-btn) {
    flex: 1;
  }
  .setting-row {
    align-items: flex-start;
  }
  .threshold-control {
    align-self: flex-end;
  }
}

@media (prefers-reduced-motion: reduce) {
  *,
  *::before,
  *::after {
    transition-duration: 0.01ms !important;
    animation-duration: 0.01ms !important;
    animation-iteration-count: 1 !important;
  }
}
</style>
