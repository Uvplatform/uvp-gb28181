"""Run with python3 scripts/test-zlm-storage.py /path/to/MediaServer (requires Go and ffmpeg)."""
import json
import os
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from contextlib import contextmanager
from pathlib import Path


def run(binary, root):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    exe_dir = root / "bin"
    exe_dir.mkdir()
    exe = shutil.copy2(binary, exe_dir)
    ini = root / "config.ini"
    secret = secrets.token_hex(16)
    old, new, snap = root / "old", root / "disk" / "new", root / "snap"
    old.mkdir()
    video = old / "old.mp4"
    ffmpeg = shutil.which("ffmpeg")
    subprocess.run([ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=size=64x64",
                    "-frames:v", "1", "-an", "-c:v", "mpeg4", str(video)], check=True)
    ini.write_text(f"""[general]
listen_ip=127.0.0.1
[api]
apiDebug=0
secret={secret}
downloadRoot={old}
snapRoot={old}/snap
[protocol]
mp4_save_path={old}
[http]
port={port}
sslport=0
[ffmpeg]
bin={ffmpeg}
log={root}/ffmpeg.log
[rtsp]
port=0
sslport=0
[rtmp]
port=0
sslport=0
[rtp_proxy]
port=0
[srt]
port=0
[rtc]
port=0
tcpPort=0
[onvif]
port=0
[shell]
port=0
""")

    def get(api, **args):
        query = urllib.parse.urlencode(dict(secret=secret, **args))
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/index/api/{api}?{query}", timeout=10) as res:
            return res.read()

    def api(method, **args):
        return json.loads(get(method, **args))

    def config():
        return api("getServerConfig")["data"][0]

    @contextmanager
    def server():
        with (root / "log.txt").open("ab") as log:
            proc = subprocess.Popen([exe, "-c", ini, "-t", "2"], cwd=root, stdout=log, stderr=log)
            try:
                for _ in range(100):
                    if proc.poll() is not None:
                        raise RuntimeError("MediaServer exited during startup")
                    try:
                        config()
                        break
                    except urllib.error.URLError:
                        time.sleep(0.1)
                else:
                    raise TimeoutError("MediaServer startup timed out")
                yield
            finally:
                if proc.poll() is None:
                    proc.terminate()
                    proc.wait(timeout=15)

    def check(path, create=0):
        return api("checkDir", path=path, create=create)["data"]

    def verify():
        cfg = config()
        assert cfg["api.downloadRoot"].split(";") == [str(old), str(new)]
        assert cfg["protocol.mp4_save_path"] == str(new) and cfg["api.snapRoot"] == str(snap)
        assert get("downloadFile", file_path=video) == video.read_bytes()
        assert get("downloadFile", file_path=new / "new.mp4") == video.read_bytes()
        assert not check(snap)["in_download_root"]
        assert not list(root.rglob(".uvp-write-test-*"))

    with server():
        assert check(new)["can_create"] and not new.parent.exists()
        assert check(snap)["can_create"] and not snap.exists()
        assert not check(str(new) + ";other", 1)["ok"]
        assert not check(exe_dir / "sub", 1)["ok"] and not (exe_dir / "sub").exists()
        assert not check(video, 1)["ok"]
        if os.geteuid() != 0:
            old.chmod(0o555)
            try:
                assert "权限不足" in check(old / "missing", 1)["reason"]
                assert "权限不足" in check(old)["reason"]
            finally:
                old.chmod(0o755)
        assert check(new, 1)["created"] and check(snap, 1)["created"]
        link = root / "link"
        link.symlink_to(new)
        assert not check(link)["can_add_download_root"]
        change = {"protocol.mp4_save_path": new, "api.snapRoot": snap}
        assert api("setServerConfig", **change)["code"] != 0
        assert config()["api.snapRoot"] == str(old / "snap")
        change["uvp.addRecordingRoot"] = 1
        hidden = new / ".existing"
        hidden.touch()
        assert not check(new)["can_add_download_root"]
        assert api("setServerConfig", **change)["code"] != 0
        hidden.unlink()
        assert api("setServerConfig", **{**change, "api.snapRoot": new})["code"] != 0
        assert config()["api.downloadRoot"] == str(old)
        if os.geteuid() != 0:
            before = ini.read_bytes()
            root.chmod(0o555)
            try:
                assert api("setServerConfig", **change)["code"] != 0
                assert ini.read_bytes() == before
                assert config()["protocol.mp4_save_path"] == str(old)
                assert config()["api.downloadRoot"] == str(old)
                assert config()["api.snapRoot"] == str(old / "snap")
            finally:
                root.chmod(0o700)
        # Exercise the actual Go client and configuration service for the successful switch.
        new.rmdir()
        snap.rmdir()
        subprocess.run(["go", "test", "./app/gb28181/zlm/service", "-run", "^TestStoragePathIsolatedNode$", "-count=1"],
                       cwd=Path(__file__).resolve().parents[1] / "server", check=True,
                       env=dict(os.environ, UVP_TEST_STORAGE_PORT=str(port), UVP_TEST_STORAGE_TMP=str(root),
                                UVP_TEST_STORAGE_SECRET=secret))
        assert api("setServerConfig", **{"api.downloadRoot": snap})["changed"] == 0
        shutil.copy2(video, new / "new.mp4")
        assert api("setServerConfig", **change)["code"] == 0
        verify()
        image = get("getSnap", url=video, timeout_sec=5, expire_sec=10)
        assert image.startswith(b"\xff\xd8") and any(p.read_bytes() == image for p in snap.rglob("*.jpeg"))
        # A link below an authorized root must not expose files from other directories.
        outside = root / "outside.mp4"
        shutil.copy2(video, outside)
        (new / "alias.mp4").symlink_to(outside)
        for blocked in [new / "alias.mp4", outside, next(snap.rglob("*.jpeg"))]:
            try:
                get("downloadFile", file_path=blocked)
            except urllib.error.HTTPError as err:
                assert err.code == 401
            else:
                raise AssertionError("unexpected download outside the permitted storage tree")
        print("PASS: preview, permissions, storage switch, old/new downloads, JPEG cache")
    with server():
        verify()
        print("PASS: config and download roots survive restart")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        run(Path(sys.argv[1]).resolve(), Path(tmp).resolve())
