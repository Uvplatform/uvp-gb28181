#!/usr/bin/env python3
"""Read-only UVP SQLite space report. Prefer an independent consistent snapshot."""

import argparse
import contextlib
import json
import os
from pathlib import Path
import sqlite3
import sys
import time


# Keep aligned with server/app/logcleanup/cleaner.go. Unrecognized tables
# are never treated as expendable logs, even if their names contain "log".
FAMILIES = {
    "gb_sip_trace_message": "SIP 诊断",
    "gb_sip_trace_session_diagnosis": "SIP 诊断",
    "gb_sip_trace_capture": "SIP 诊断",
    "sys_login_logs": "登录",
    "sys_operation_logs": "操作",
    "sys_job_results": "定时任务",
    "gb_play_attempt": "播放",
    "gb_play_lifecycle_event": "播放",
    "scheduler_log": "媒体调度",
}

# One B-tree per row, including SQLite auto-indexes. Page bytes include
# overflow pages and internal fragmentation. Avoid COUNT(*) on user tables.
DETAIL_SQL = """
SELECT coalesce(s.tbl_name, d.name) AS owner,
       sum(CASE WHEN s.type = 'index' THEN 0 ELSE d.pgsize END),
       sum(CASE WHEN s.type = 'index' THEN d.pgsize ELSE 0 END)
FROM dbstat('main', 1) AS d
LEFT JOIN main.sqlite_schema AS s ON s.name = d.name AND s.rootpage > 0
GROUP BY owner
ORDER BY sum(d.pgsize) DESC, owner
"""


def size(n):
    for unit in ("B", "KiB", "MiB", "GiB", "TiB"):
        if n < 1024 or unit == "TiB":
            return f"{n:.1f} {unit}" if unit != "B" else f"{n} B"
        n /= 1024


def inspect(path, *, tables=False, top=15, timeout=60):
    path = Path(path).resolve(strict=True)
    if not path.is_file() or path.stat().st_size < 512:
        raise ValueError("需要已有的 SQLite 数据库或一致性快照")
    if top < 1 or top > 200 or timeout < 1 or timeout > 3600:
        raise ValueError("top 范围为 1–200，timeout 范围为 1–3600 秒")
    wal = Path(os.fspath(path) + "-wal")
    report = {"main_bytes": path.stat().st_size}
    try:
        report["wal_bytes"] = wal.stat().st_size
    except FileNotFoundError:
        report["wal_bytes"] = 0
    deadline = time.monotonic() + timeout
    # Never use immutable=1 here: the input may still have a live WAL.
    with contextlib.closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=1)) as conn:
        conn.execute("PRAGMA query_only=ON")
        conn.execute("PRAGMA trusted_schema=OFF")
        conn.set_progress_handler(lambda: int(time.monotonic() >= deadline), 1000)
        conn.execute("BEGIN")
        page_size, n, free, mode = (
            conn.execute("PRAGMA " + key).fetchone()[0]
            for key in ("page_size", "page_count", "freelist_count", "auto_vacuum")
        )
        report.update(page_size=page_size, logical_bytes=n * page_size,
                      reusable_bytes=free * page_size, auto_vacuum=mode)
        if not tables:
            return report
        if sqlite3.sqlite_version_info < (3, 33, 0) or not conn.execute(
            "SELECT sqlite_compileoption_used('ENABLE_DBSTAT_VTAB')"
        ).fetchone()[0]:
            raise ValueError("按表统计需要 Python 链接 SQLite 3.33+，并启用 DBSTAT。去掉 --tables 可查总量。")
        if conn.execute("SELECT 1 FROM main.sqlite_schema WHERE lower(name)='dbstat'").fetchone():
            raise ValueError("检测到同名 dbstat 对象，已停止按表查询")
        families = {}
        details = []
        accounted = 0
        for name, body, indexes in conn.execute(DETAIL_SQL):
            total = body + indexes
            accounted += total
            family = FAMILIES.get(name.lower())
            if family:
                families[family] = families.get(family, 0) + total
            if len(details) < top:
                details.append(dict(table=name, table_bytes=body, index_bytes=indexes,
                                    total_bytes=total, log_family=family))
        report.update(log_families=families, known_log_bytes=sum(families.values()),
                      accounted_tree_bytes=accounted, tables=details)
    return report


def display(report):
    used = report["logical_bytes"] - report["reusable_bytes"]
    print("SQLite 文件大小和页分配，均为检查时的读数")
    print("主文件", size(report["main_bytes"]), "  WAL", size(report["wal_bytes"]))
    print("逻辑容量", size(report["logical_bytes"]), "  非空闲页", size(used),
          "  可复用页", size(report["reusable_bytes"]))
    print("自动回收模式", {0: "未启用", 1: "FULL", 2: "INCREMENTAL"}.get(report["auto_vacuum"], "未知"))
    if "tables" not in report:
        print("需要看表与索引时，请优先对独立一致性快照加 --tables 运行。")
        return
    logs = report["known_log_bytes"]
    print("六类已知日志表及索引合计", size(logs),
          f"  占非空闲页 {logs / max(1, used):.1%}")
    for family, n in sorted(report["log_families"].items(), key=lambda p: -p[1]):
        print(" ", family, size(n))
    print("按分配页排行，索引已归入所属表")
    print(f"{'合计':>10}   {'表':>10}   {'索引':>10}   表名")
    for row in report["tables"]:
        safe_name = "".join(c if c.isprintable() else "?" for c in row["table"])
        print(f"{size(row['total_bytes']):>12} {size(row['table_bytes']):>12} "
              f"{size(row['index_bytes']):>12}   {safe_name}")
    print("表大小包括页内未用空间，不等于删除后能立即归还操作系统的字节数。")


def main():
    parser = argparse.ArgumentParser(description="只读诊断绿色包 SQLite 占用，不打印业务行，不删除数据")
    parser.add_argument("database", type=Path, help="uvp.db 或备份中的 database.sqlite")
    parser.add_argument("--tables", action="store_true", help="扫描 B 树，推荐对独立一致性快照运行")
    parser.add_argument("--top", type=int, default=15, help="展示最大的几张表，默认 15")
    parser.add_argument("--timeout", type=int, default=60, help="SQL 进度回调超时秒数，默认 60")
    parser.add_argument("--json", action="store_true", help="输出 JSON")
    args = parser.parse_args()
    try:
        report = inspect(args.database, tables=args.tables, top=args.top, timeout=args.timeout)
    except (OSError, sqlite3.Error, ValueError) as exc:
        if isinstance(exc, sqlite3.OperationalError) and "interrupted" in str(exc).lower():
            print("统计超时，已中止查询。请改用独立快照或增加 --timeout。", file=sys.stderr)
        else:
            print("容量检查失败", exc, file=sys.stderr)
        return 1
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        display(report)
    return 0


if __name__ == "__main__":
    sys.exit(main())
