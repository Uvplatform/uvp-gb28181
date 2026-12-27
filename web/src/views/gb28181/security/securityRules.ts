import {
  listSecurityAccessRules,
  createSecurityAccessRule,
  updateSecurityAccessRule,
  type SecurityAccessRule
} from "@/api/gb28181-security";

export interface AccessRuleToggleModel {
  listType: SecurityAccessRule["listType"];
  matchType: SecurityAccessRule["matchType"];
  value: string;
  scope: string;
  note: string;
  expiresAt?: SecurityAccessRule["expiresAt"];
}

export function buildAccessRuleTogglePayload(rule: AccessRuleToggleModel, enabled: boolean): Partial<SecurityAccessRule> {
  return {
    listType: rule.listType,
    matchType: rule.matchType,
    matchValue: rule.value,
    scope: rule.scope,
    status: enabled ? "enabled" : "disabled",
    expiresAt: rule.expiresAt,
    note: rule.note
  };
}

function permanentBlacklistPayload(source: string, note: string): Partial<SecurityAccessRule> {
  return {
    listType: "blacklist",
    matchType: "ip",
    matchValue: source,
    scope: "all_sip",
    status: "enabled",
    // PUT replaces the full rule. Omitting expiresAt clears a previous expiry.
    note
  };
}

function isPermanentBlacklist(rule: SecurityAccessRule | undefined, source: string) {
  return (
    rule?.listType === "blacklist" &&
    rule.matchType === "ip" &&
    rule.matchValue === source &&
    rule.scope === "all_sip" &&
    rule.status === "enabled" &&
    !rule.expiresAt
  );
}

async function findBlacklist(source: string) {
  const result = await listSecurityAccessRules("blacklist", { matchType: "ip", exactValue: source, page: 1, pageSize: 1 });
  if (result.code !== 0 || !result.data) throw new Error(result.message || "黑名单查询失败");
  return result.data.items.find(rule => rule.matchValue === source && rule.matchType === "ip");
}

export async function ensurePermanentBlacklist(item: { source: string; reason: string }) {
  const existing = await findBlacklist(item.source);
  if (!isPermanentBlacklist(existing, item.source)) {
    const payload = permanentBlacklistPayload(item.source, existing?.note || item.reason);
    const result = existing ? await updateSecurityAccessRule(existing.id, payload) : await createSecurityAccessRule(payload);
    if (result.code !== 0) throw new Error(result.message || "黑名单保存失败");
    if (!isPermanentBlacklist(await findBlacklist(item.source), item.source))
      throw new Error("未确认永久黑名单已启用，请刷新后核对");
  }
}
