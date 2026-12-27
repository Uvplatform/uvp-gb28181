import { beforeEach, expect, it, vi } from "vitest";
import {
  createSecurityAccessRule,
  listSecurityAccessRules,
  updateSecurityAccessRule,
  type SecurityAccessRule
} from "@/api/gb28181-security";
import { ensurePermanentBlacklist } from "./securityRules";
vi.mock("@/api/gb28181-security", () => ({
  createSecurityAccessRule: vi.fn(),
  listSecurityAccessRules: vi.fn(),
  updateSecurityAccessRule: vi.fn()
}));
const item = { source: "192.0.2.1", reason: "test" };
const rule: SecurityAccessRule = {
  id: 71,
  listType: "blacklist",
  matchType: "ip",
  matchValue: item.source,
  scope: "all_sip",
  status: "enabled",
  note: "manual",
  createdBy: "1",
  createdAt: "",
  updatedAt: ""
};
const page = (items: SecurityAccessRule[]) => ({
  code: 0,
  message: "",
  data: { items, total: items.length, page: 1, pageSize: 1 }
});
beforeEach(() => vi.resetAllMocks());
it.each([{ status: "disabled" as const }, { expiresAt: "2020-01-01T00:00:00Z" }])(
  "reactivates an existing rule and verifies the result",
  async old => {
    vi.mocked(listSecurityAccessRules)
      .mockResolvedValueOnce(page([{ ...rule, ...old }]))
      .mockResolvedValueOnce(page([rule]));
    vi.mocked(updateSecurityAccessRule).mockResolvedValue({ code: 0, message: "", data: rule });
    await ensurePermanentBlacklist(item);
    expect(listSecurityAccessRules).toHaveBeenCalledWith(
      "blacklist",
      expect.objectContaining({ exactValue: item.source, matchType: "ip" })
    );
    expect(updateSecurityAccessRule).toHaveBeenCalledWith(
      rule.id,
      expect.objectContaining({ status: "enabled", note: "manual" })
    );
    expect(vi.mocked(updateSecurityAccessRule).mock.calls[0][1].expiresAt).toBeUndefined();
    expect(createSecurityAccessRule).not.toHaveBeenCalled();
  }
);
it("rejects failed writes and missing readback", async () => {
  vi.mocked(listSecurityAccessRules).mockResolvedValue(page([]));
  vi.mocked(createSecurityAccessRule)
    .mockResolvedValueOnce({ code: 1, message: "write failed", data: rule })
    .mockResolvedValueOnce({ code: 0, message: "", data: rule });
  await expect(ensurePermanentBlacklist(item)).rejects.toThrow("write failed");
  await expect(ensurePermanentBlacklist(item)).rejects.toThrow("未确认");
});
it("keeps a permanent rule unchanged", async () => {
  vi.mocked(listSecurityAccessRules).mockResolvedValue(page([rule]));
  await ensurePermanentBlacklist(item);
  expect(updateSecurityAccessRule).not.toHaveBeenCalled();
  expect(createSecurityAccessRule).not.toHaveBeenCalled();
});
