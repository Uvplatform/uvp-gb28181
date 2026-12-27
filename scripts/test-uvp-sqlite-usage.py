#!/usr/bin/env python3
import os
from pathlib import Path
import runpy
import sqlite3
import subprocess
import sys
import tempfile
import unittest

TOOL = Path(__file__).with_name("uvp-sqlite-usage.py")
inspect = runpy.run_path(str(TOOL))["inspect"]


class TestUsage(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.path = Path(self.tmp.name) / "绿色 库#1.db"
        self.db = sqlite3.connect(self.path)
        self.addCleanup(self.db.close)
        self.db.executescript("""
            PRAGMA auto_vacuum=INCREMENTAL;
            PRAGMA journal_mode=WAL;
            PRAGMA wal_autocheckpoint=0;
            CREATE TABLE gb_sip_trace_message(id INTEGER PRIMARY KEY,payload BLOB);
            CREATE INDEX sip_1 ON gb_sip_trace_message(id,payload);
            CREATE TABLE sys_operation_logs(id INTEGER PRIMARY KEY,body TEXT);
            CREATE TABLE business_log(id INTEGER PRIMARY KEY,label TEXT UNIQUE);
            INSERT INTO business_log(label) VALUES ('sensitive-device-address');
            INSERT INTO sys_operation_logs(body) VALUES ('sensitive-operation');
            WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 150)
              INSERT INTO gb_sip_trace_message SELECT i,zeroblob(2700) FROM n;
            DELETE FROM gb_sip_trace_message WHERE id >= 100;
        """)

    def test_live_and_readonly(self):
        wal = Path(os.fspath(self.path)+"-wal")
        before = self.path.read_bytes(), wal.read_bytes()
        data = inspect(self.path)
        self.assertEqual(before, (self.path.read_bytes(), wal.read_bytes()))
        self.assertGreater(data["wal_bytes"], 0)
        self.assertEqual(data["auto_vacuum"], 2)
        self.assertGreater(data["reusable_bytes"], 0)
        self.assertNotIn("tables", data)
        self.assertGreater(data["logical_bytes"], data["main_bytes"])
        self.assertEqual(self.db.execute("SELECT COUNT(*) FROM gb_sip_trace_message").fetchone()[0], 99)

    def test_detail(self):
        if sqlite3.sqlite_version_info < (3, 33, 0) or not self.db.execute(
                "SELECT sqlite_compileoption_used('ENABLE_DBSTAT_VTAB')").fetchone()[0]:
            self.skipTest("DBSTAT unavailable")
        report = inspect(self.path, tables=True, top=1)
        self.assertEqual(len(report["tables"]), 1)
        top = report["tables"][0]
        self.assertEqual(top["table"], "gb_sip_trace_message")
        self.assertGreater(top["index_bytes"], top["table_bytes"])
        self.assertEqual(top["total_bytes"], top["table_bytes"]+top["index_bytes"])
        self.assertEqual(set(report["log_families"]), {"SIP 诊断", "操作"})
        self.assertGreater(report["known_log_bytes"], top["total_bytes"])
        self.assertLess(report["known_log_bytes"], report["accounted_tree_bytes"])
        self.assertLessEqual(report["accounted_tree_bytes"]+report["reusable_bytes"], report["logical_bytes"])
        for flag in ([], ["--json"]):
            out = subprocess.check_output([sys.executable, str(TOOL), str(self.path), "--tables", *flag])
            self.assertNotIn(b"sensitive-", out)
            self.assertIn(b"gb_sip_trace_message", out)
        self.db.execute("CREATE TABLE dbstat(value)")
        with self.assertRaises(ValueError):
            inspect(self.path, tables=True)

    def test_missing_database_is_not_created(self):
        missing = self.path.parent / "missing.db"
        with self.assertRaises(OSError):
            inspect(missing)
        self.assertFalse(missing.exists())
        with self.assertRaises(ValueError):
            inspect(self.path, top=0)
        with self.assertRaises(ValueError):
            inspect(self.path, timeout=0)
        empty = self.path.parent / "empty.db"
        empty.touch()
        with self.assertRaises(ValueError):
            inspect(empty)


if __name__ == "__main__":
    unittest.main()
