import type { UpgradeBackup, UpgradeTask } from "@/api/service-upgrade";

export const backupFor = (task?: UpgradeTask) => {
  const b = task?.backup;
  if (!task || !b || b.task_id !== task.task_id) return undefined;
  if (
    ![
      b.planned_files,
      b.planned_file_bytes,
      b.files,
      b.file_bytes,
      b.database_bytes,
      b.elapsed_ms,
      b.database_ms,
      b.planned_database_bytes ?? 0
    ].every(n => Number.isSafeInteger(n) && n >= 0)
  )
    return undefined;
  if (b.stage === "planned") return ["awaiting_confirmation", "stopping", "backing_up"].includes(task.phase) ? b : undefined;
  if (b.stage === "complete" || b.stage === "failed") return b;
  return task.phase === "backing_up" && ["files", "database", "program"].includes(b.stage) ? b : undefined;
};

export function formatBytes(bytes: number) {
  if (!Number.isFinite(bytes) || bytes < 0) return "未知";
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  while (bytes >= 1024 && i < units.length - 1) {
    bytes /= 1024;
    i++;
  }
  return `${Number(bytes.toFixed(i >= 3 ? 2 : 1))} ${units[i]}`;
}

export function backupTime(ms: number) {
  if (ms < 1000) return `${ms} 毫秒`;
  if (ms < 60000) return `${Number((ms / 1000).toFixed(1))} 秒`;
  const seconds = Math.floor(ms / 1000);
  return `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`;
}

export function backupParts(b?: UpgradeBackup) {
  if (!b || !["planned", "complete", "failed"].includes(b.stage)) return [];
  const planned = b.stage === "planned";
  const groups = [
    ["配置", b.config],
    ["数据文件", b.data],
    ["旧版程序", b.program]
  ] as const;
  return groups.flatMap(([name, part]) => {
    if (!part) return [];
    const count = planned ? part.planned_files : part.files;
    const bytes = planned ? part.planned_bytes : part.bytes;
    if (![count, bytes, part.elapsed_ms].every(n => Number.isSafeInteger(n) && n >= 0) || (!count && !bytes)) return [];
    return [{ name, count, size: formatBytes(bytes), duration: planned ? "" : backupTime(part.elapsed_ms) }];
  });
}

export function databasePlan(b: UpgradeBackup) {
  if (b.dialect === "sqlite")
    return b.planned_database_bytes ? `SQLite 约 ${formatBytes(b.planned_database_bytes)}` : "SQLite 将在停写后备份";
  return "外置数据库按实际导出量统计";
}

export function backupPlanText(b?: UpgradeBackup) {
  if (!b || b.stage !== "planned") return "";
  return `停写后将备份数据库及 ${b.planned_files} 个文件（${formatBytes(b.planned_file_bytes)}），${databasePlan(b)}。默认录像和截图原地保留。`;
}

export function pagePercent(b: UpgradeBackup) {
  if (b.stage !== "database" || b.method !== "pages" || !b.planned_database_bytes) return undefined;
  return Math.min(100, Math.floor((b.database_bytes / b.planned_database_bytes) * 100));
}
