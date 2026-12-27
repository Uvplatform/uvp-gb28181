#!/usr/bin/env python3
"""Build an isolated Docker context from verified, pristine Linux releases."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil
import tarfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
APP = "uvp-gb28181"


def replace_one(text, pattern, replacement):
    result, count = re.subn(pattern, replacement, text, flags=re.MULTILINE)
    if count != 1:
        raise ValueError(f"expected one match for {pattern}, got {count}")
    return result


def sanitize(app):
    # Remove deployment credentials BEFORE sending the context to the builder.
    yaml = app / "config/config.yml"
    text = yaml.read_text()
    for key, marker in (("jwttokensignkey", "JWT"), ("secret", "ZLM_SECRET"),
                        ("mediaserverid", "ZLM_ID")):
        text = replace_one(text, rf"^([ \t]*{key}:).*", rf'\1 "@UVP_{marker}@"')
    text = re.sub(r'(?m)^([ \t]+(?:pass|password|access_key|secret_key|active_key|previous_key):).*',
                  r'\1 ""', text)
    yaml.write_text(text)
    env = app / "config/config.env"
    text = env.read_text()
    for key in ("SIP_TRACE_ENCRYPTION_KEY", "OPENAPI_MASTER_KEY"):
        text = replace_one(text, rf"^UVP_{key}=.*", f"UVP_{key}=@UVP_{key}@")
    env.write_text(text)
    ini = app / "vendor/zlm/config.ini"
    text = replace_one(ini.read_text(), r"^secret=.*", "secret=@UVP_ZLM_SECRET@")
    text = replace_one(text, r"^mediaServerId=.*", "mediaServerId=@UVP_ZLM_ID@")
    ini.write_text(text)


def prepare(release, out, version, arch):
    archive = release / f"{APP}-linux-{arch}-{version}.tar.gz"
    expected = archive.with_suffix("").with_suffix(".sha256").read_text().split()
    if expected != [hashlib.sha256(archive.read_bytes()).hexdigest(), archive.name]:
        raise ValueError(f"checksum mismatch: {archive}")
    app = out / arch
    app.mkdir()
    with tarfile.open(archive) as tar:
        for member in tar:
            if not member.isfile():
                continue
            prefix, _, name = member.name.partition("/")
            if prefix != APP or ".." in name.split("/") or name.startswith("/"):
                raise ValueError(f"invalid archive path: {member.name}")
            if not (name in ("bin/uvp-server", "bin/uvp-setup", "bin/uvp-firewall-agent", "version.json",
                             "config/config.yml", "config/config.env",
                             "vendor/zlm/MediaServer", "vendor/zlm/config.ini", "vendor/zlm/bin/ffmpeg",
                             "vendor/zlm/www/logo.ico", "vendor/zlm/www/logo.png",
                             "vendor/zlm/www/ZLMRTCClient.js", "vendor/nginx/sbin/nginx",
                             "vendor/nginx/conf/mime.types", "vendor/nginx/conf/nginx.conf.template",
                             "vendor/redis/redis-server", "vendor/redis/redis-cli")
                    or name.startswith(("vendor/zlm/lib/", "vendor/zlm/www/webrtc/",
                                        "vendor/zlm/www/webassist/", "vendor/zlm/www/swagger/",
                                        "vendor/zlm/www/readme/", "resource/public/",
                                        "resource/ipdb/", "resource/baseline/"))):
                continue
            if (name.startswith(("resource/cert/", "resource/public/gb-channel-snapshot/"))
                    or (name.startswith("resource/public/uploads/") and name != "resource/public/uploads/seed/admin.png")
                    or any(part.startswith(".") for part in name.split("/"))
                    or name.lower().endswith((".key", ".pem", ".pfx", ".p12", ".crt", ".m3u8",
                                              ".ts", ".mp4", ".db", ".sqlite", ".log"))):
                continue
            path = app / name
            path.parent.mkdir(parents=True, exist_ok=True)
            with path.open("xb") as output:
                shutil.copyfileobj(tar.extractfile(member), output)
            path.chmod(0o755 if member.mode & 0o111 else 0o644)
    info = json.loads((app / "version.json").read_text())
    if info["version"] != version or info["name"] != APP:
        raise ValueError(f"release metadata mismatch: {archive}")
    for name in ("bin/uvp-server", "bin/uvp-setup", "bin/uvp-firewall-agent", "vendor/nginx/sbin/nginx",
                 "vendor/redis/redis-server", "vendor/redis/redis-cli",
                 "vendor/zlm/MediaServer", "vendor/zlm/bin/ffmpeg"):
        with (app / name).open("rb") as stream:
            header = stream.read(20)
        if header[:6] != b"\x7fELF\x02\x01" or header[18:20] != {"amd64": b">\0", "arm64": b"\xb7\0"}[arch]:
            raise ValueError(f"wrong ELF architecture: {arch}/{name}")
    # Export-only tools. The in-container supervisor never launches the host agent.
    tools = app / "host-tools"
    tools.mkdir()
    (app / "bin/uvp-firewall-agent").rename(tools / "uvp-firewall-agent")
    shutil.copy2(HERE.parent / "compose/uvp-firewall.sh", tools)
    sanitize(app)
    shutil.copyfile(HERE.parent / "standalone/uvp-gb28181-ctl.sh", app / f"{APP}-ctl.sh")
    print(f"{arch}: {info['build_id']}")
    return info["build_id"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="new directory for the Docker context")
    parser.add_argument("--version", default=(ROOT / "VERSION").read_text().strip())
    parser.add_argument("--release", type=Path)
    parser.add_argument("--arch", choices=["amd64", "arm64", "both"], default="both")
    args = parser.parse_args()
    if not re.fullmatch(r"\d+\.\d+\.\d+", args.version):
        parser.error("expected a release version such as 1.2.14")
    release = args.release or ROOT / "release-output" / args.version
    args.output.mkdir(mode=0o700)
    archs = ["amd64", "arm64"] if args.arch == "both" else [args.arch]
    builds = {prepare(release, args.output, args.version, arch) for arch in archs}
    if len(builds) != 1:
        raise ValueError("different build IDs across architectures")
    for file in ("entrypoint.sh", "Dockerfile"):
        shutil.copyfile(HERE / file, args.output / file)


if __name__ == "__main__":
    main()
