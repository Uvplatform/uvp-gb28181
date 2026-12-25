import pathlib
import re
import subprocess
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[2]
CONTROL_SCRIPT = ROOT / "deploy/standalone/uvp-gb28181-ctl.sh"
WINDOWS_SCRIPT = ROOT / "deploy/standalone-windows/uvp-gb28181-ctl.ps1"
COMPOSE_INSTALL = ROOT / "deploy/compose/install.sh"
COMPOSE_FILE = ROOT / "deploy/compose/compose.yml"


class SnapshotUploadDefaultTests(unittest.TestCase):
    def test_ctl_generates_public_listener_by_default_and_keeps_custom_file(self):
        source = CONTROL_SCRIPT.read_text(encoding="utf-8")
        # 函数体里有 heredoc 的顶格 `}`，必须按「函数结束行 + 下一个注释块」定位。
        function = re.search(
            r"(?ms)^ensure_snapshot_upload_conf\(\) \{.*?^\}\n(?=\n# render_nginx_conf)", source
        ).group()
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            script = "\n".join([
                "set -eu", f'ROOT="{root}"', "SNAPSHOT_UPLOAD_PORT=51065",
                'log() { :; }', 'fail() { exit 1; }', function,
                "ensure_snapshot_upload_conf",
            ])
            result = subprocess.run(["bash", "-c", script], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            conf = root / "config/nginx.d/snapshot-upload.conf"
            text = conf.read_text(encoding="utf-8")
            self.assertIn("listen 0.0.0.0:51065;", text)
            self.assertIn("proxy_pass http://uvp_backend;", text)
            self.assertNotIn("@SNAPSHOT_UPLOAD_PORT@", text)

            conf.write_text("custom listener\n", encoding="utf-8")
            result = subprocess.run(["bash", "-c", script], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(conf.read_text(encoding="utf-8"), "custom listener\n")

    def test_ctl_skips_generation_when_equivalent_conf_uses_another_filename(self):
        source = CONTROL_SCRIPT.read_text(encoding="utf-8")
        function = re.search(
            r"(?ms)^ensure_snapshot_upload_conf\(\) \{.*?^\}\n(?=\n# render_nginx_conf)", source
        ).group()
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            nginx_d = root / "config/nginx.d"
            nginx_d.mkdir(parents=True)
            legacy = nginx_d / "snapshot-upload-62.conf"
            legacy.write_text(
                "limit_req_zone $binary_remote_addr zone=uvp_snapshot_per_address:1m rate=10r/s;\n"
                "server {\n    listen 0.0.0.0:51065;\n    server_name uvp-snapshot-upload;\n}\n",
                encoding="utf-8",
            )
            script = "\n".join([
                "set -eu", f'ROOT="{root}"', "SNAPSHOT_UPLOAD_PORT=51065",
                'log() { :; }', 'fail() { exit 1; }', function,
                "ensure_snapshot_upload_conf",
            ])
            result = subprocess.run(["bash", "-c", script], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertFalse((nginx_d / "snapshot-upload.conf").exists())

    def test_windows_skips_generation_when_equivalent_conf_uses_another_filename(self):
        source = WINDOWS_SCRIPT.read_text(encoding="utf-8")
        self.assertIn("检测到已有的抓拍上传入口配置", source)
        self.assertIn("zone=uvp_snapshot_per_address", source)
        self.assertIn("Select-String -LiteralPath $_.FullName", source)

    def test_compose_skips_generation_when_equivalent_conf_uses_another_filename(self):
        install = COMPOSE_INSTALL.read_text(encoding="utf-8")
        guard = install.index("SNAPSHOT_UPLOAD_EXISTING")
        generate = install.index("if [ -n \"$SNAPSHOT_UPLOAD_EXISTING\" ]")
        self.assertLess(guard, generate)
        self.assertIn("检测到已有的抓拍上传入口配置", install)

    def test_ctl_defaults_public_upload_port_for_automatic_mode(self):
        source = CONTROL_SCRIPT.read_text(encoding="utf-8")
        self.assertIn("SNAPSHOT_UPLOAD_PORT_DEFAULT=51065", source)
        self.assertIn('export UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT="$SNAPSHOT_UPLOAD_PORT"', source)
        self.assertIn("ensure_snapshot_upload_conf", source)

    def test_windows_generates_public_listener_and_default_port(self):
        source = WINDOWS_SCRIPT.read_text(encoding="utf-8")
        self.assertIn("$SnapshotUploadPortDefault = 15565", source)
        self.assertIn("function Ensure-SnapshotUploadConf", source)
        self.assertIn("listen 0.0.0.0:@SNAPSHOT_UPLOAD_PORT@;", source)
        self.assertIn("$env:UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT = [string]$SnapshotUploadPortDefault", source)

    def test_compose_derives_snapshot_port_from_segment_base(self):
        install = COMPOSE_INSTALL.read_text(encoding="utf-8")
        self.assertIn('SNAPSHOT_UPLOAD_PORT="${UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT:-$((HTTPS_PORT + 65))}"', install)
        self.assertIn("UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT=${SNAPSHOT_UPLOAD_PORT}", install)
        self.assertIn("config/nginx.d/snapshot-upload.conf", install)
        compose = COMPOSE_FILE.read_text(encoding="utf-8")
        self.assertIn("UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT: ${UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT:-51065}", compose)


if __name__ == "__main__":
    unittest.main()
