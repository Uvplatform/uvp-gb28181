#!/usr/bin/env python3
"""Linux 绿色包 | 在安装根目录执行 python3 -I -B check-uvp-mysql.py
也可在脚本路径后传入安装根目录。只读，不连接数据库，不输出账号、密码或环境变量值。
"""
import json
import os
import re
import sys
from pathlib import Path


def check(root, proc=Path("/proc")):
    reg = root / "config/updater-registration.json"
    try:
        backup = json.loads(reg.read_bytes().decode("utf-8")).get("database_backup")
    except (OSError, ValueError, AttributeError):
        print("无法读取或解析 config/updater-registration.json，请核对安装目录和读取权限。")
        return 2
    if not isinstance(backup, dict) or backup.get("dialect") != "mysql":
        print("当前注册文件没有 MySQL 备份登记，请核对安装目录、config.yml 和助手注册状态。")
        return 2
    key = backup.get("password_env")
    if not isinstance(key, str) or not re.fullmatch("[A-Za-z_][A-Za-z0-9_]*", key):
        print("注册文件中的 password_env 无效。")
        return 2
    print("MySQL 备份口令变量名", key)
    if not all(backup.get(field) for field in ("host", "database", "user")):
        print("MySQL 注册信息缺少主机、库名或用户名。")
        return 2
    prefix = key.encode("ascii") + b"="
    try:
        lines = (root / "config/config.env").read_bytes().split(b"\n")
        matches = [line[len(prefix):] for line in lines if line.startswith(prefix)]
        configured = matches[-1] if matches else b""
        print("config/config.env", "已填写" if configured else "未找到有效值")
        if len(matches) > 1:
            print("存在重复配置，绿色包脚本使用最后一条。")
        if configured.endswith(b"\r"):
            print("值尾含回车，请检查文件是否使用了 Windows 换行。")
    except OSError:
        configured = None
        print("config/config.env 不存在或当前检查账号无法读取。")
    try:
        pid = (root / "run/updater.pid").read_bytes().strip()
        if not re.fullmatch(b"[1-9][0-9]{0,9}", pid):
            raise ValueError()
        folder = proc / pid.decode("ascii")
        argv = (folder / "cmdline").read_bytes().split(b"\0")
        if (os.path.basename(argv[0]) != b"uvp-updater" or argv[1:2] != [b"serve"]
                or argv[argv.index(b"--registration")+1] != os.fsencode(str(reg))):
            raise ValueError()
        env = dict(item.split(b"=", 1) for item in (folder / "environ").read_bytes().split(b"\0") if b"=" in item)
    except PermissionError:
        print("当前账号无法读取助手进程，请由助手运行账号或管理员检查。")
        return 2
    except (OSError, ValueError, IndexError):
        print("无法确认该安装目录的助手进程，请核对 run/updater.pid 和助手运行状态。")
        return 2
    value = env.get(key.encode("ascii"))
    print("助手进程", "口令变量非空" if value else "未加载口令或值为空，符合本次报错")
    if configured and value and configured != value:
        print("进程值与文件末条配置不同，请核对启动环境覆盖和重启时间。")
    paths = [os.fsdecode(p) for p in env.get(b"PATH", b"").split(b":") if p.startswith(b"/")]
    found = any(os.path.isfile(os.path.join(p, "mysqldump")) and os.access(os.path.join(p, "mysqldump"), os.X_OK) for p in paths)
    print("助手 PATH 中的 mysqldump", "已找到" if found else "未找到可执行文件，请核对 MySQL 客户端和 PATH")
    print("仅检查配置和工具可见性，未验证数据库密码、导出权限或实际备份。")
    return 0 if value and found else 1


if __name__ == "__main__":
    sys.exit(check(Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()))
