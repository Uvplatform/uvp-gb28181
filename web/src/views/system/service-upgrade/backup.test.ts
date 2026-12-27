import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import type { UpgradeBackup, UpgradeTask } from "@/api/service-upgrade";
import UpgradeProgress from "./UpgradeProgress.vue";
import { backupParts, backupFor, backupPlanText, backupTime, formatBytes, pagePercent } from "./backup";

const plan: UpgradeBackup = {
  task_id: "one",
  stage: "planned",
  dialect: "sqlite",
  planned_files: 12,
  planned_file_bytes: 1048576,
  planned_database_bytes: 2147483648,
  files: 0,
  file_bytes: 0,
  database_bytes: 0,
  elapsed_ms: 0,
  database_ms: 0
};
const task: UpgradeTask = {
  task_id: "one",
  idempotency_key: "id",
  actor: "admin",
  target_digest: "digest",
  phase: "awaiting_confirmation",
  committed: false,
  backup: plan
};
describe("绿色包备份详情", () => {
  it("仅关联同一任务；旧助手、未准备好和过期记录不带预估", () => {
    expect(backupFor(task)).toBe(plan);
    expect(backupFor({ ...task, backup: undefined })).toBeUndefined();
    expect(backupFor({ ...task, task_id: "other" })).toBeUndefined();
    expect(backupFor({ ...task, phase: "cancelled" })).toBeUndefined();
    expect(backupFor({ ...task, backup: { ...plan, database_bytes: -1 } })).toBeUndefined();
    expect(backupFor({ ...task, backup: { ...plan, stage: "files" } })).toBeUndefined();
    expect(backupPlanText(plan)).toContain("SQLite 约 2 GiB");
    expect(backupPlanText(undefined)).toBe("");
    expect(backupPlanText({ ...plan, dialect: "mysql" })).toContain("实际导出量");
  });
  it("配置、其他数据和 Windows 旧程序分开列出，旧助手和不完整字段可以省略", async () => {
    const p = { planned_files: 5, planned_bytes: 2048, files: 4, bytes: 1024, elapsed_ms: 2000 };
    const backup: UpgradeBackup = { ...plan, config: p, data: p, program: p };
    const wrapper = mount(UpgradeProgress, {
      props: { title: "准备", detail: "备份", steps: ["准备"], state: "waiting", current: 0, backup }
    });
    const detail = () => wrapper.get(".backup-parts").text();
    expect(detail()).toContain("5 个 · 2 KiB");
    expect(detail()).toContain("旧版程序");
    expect(detail()).not.toContain("2 秒");
    await wrapper.setProps({ backup: { ...backup, stage: "complete", program: undefined } });
    expect(detail()).toContain("4 个 · 1 KiB · 2 秒");
    expect(detail()).not.toContain("旧版程序");
    expect(backupParts({ ...plan, config: { ...p, planned_files: -1 } })).toHaveLength(0);
    expect(backupParts(plan)).toHaveLength(0);
  });
  it("按页进度以数据库总量为分母；压实和外置导出不虚构百分比", async () => {
    const wrapper = mount(UpgradeProgress, {
      props: { title: "升级", detail: "备份", steps: ["备份"], state: "active", current: 0, backup: plan }
    });
    expect(wrapper.text()).toContain("默认录像和截图留在原目录");
    const db: UpgradeBackup = { ...plan, stage: "database", database_bytes: 536870912, method: "pages", elapsed_ms: 63000 };
    await wrapper.setProps({ backup: db });
    expect(wrapper.get('[aria-label="SQLite 快照复制进度"]').attributes("aria-valuenow")).toBe("25");
    expect(wrapper.text().replace(/\s+/g, " ")).toContain("512 MiB / 2 GiB");
    expect(wrapper.text()).toContain("1 分 3 秒");
    for (const method of ["compact", "dump"] as const) {
      await wrapper.setProps({ backup: { ...db, method } });
      expect(wrapper.find('[role="progressbar"]').exists()).toBe(false);
      expect(wrapper.text()).toContain("512 MiB");
    }
    await wrapper.setProps({ backup: { ...db, stage: "complete", database_ms: 52000, files: 12, file_bytes: 1048576 } });
    expect(wrapper.text()).toContain("12 个文件");
    expect(wrapper.text()).toContain("52 秒");
    expect(wrapper.text()).not.toContain("升级成功");
    await wrapper.setProps({ backup: { ...db, stage: "failed" } });
    expect(wrapper.text()).toContain("备份未完成");
    wrapper.unmount();
  });
  it("文件大小和毫秒耗时有边界", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(1086603264)).toBe("1.01 GiB");
    expect(formatBytes(1024 ** 4)).toBe("1 TiB");
    expect(backupTime(15)).toBe("15 毫秒");
    expect(pagePercent({ ...plan, stage: "database", method: "pages", planned_database_bytes: 0 })).toBeUndefined();
  });
});
