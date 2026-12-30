# Windows 便携版重启与端口同步验收

[Gitee IL73PQ](https://gitee.com/Frank-Coding/uvp-gb28181/issues/IL73PQ) 于 2026-12-30 反馈。使用 Windows 10 x64 Build 19045、Windows PowerShell 5.1、SQLite 复测。原反馈的 Windows 11 26H2 桌面交互仍待验证。

## 故障定位

- 托盘捕获 PowerShell 输出时，常驻子进程持有管道写端。对照实验中 PowerShell 在 7.3 秒后退出，两个读取任务都要等到停服才结束。重启持锁期间，托盘忽略了停止请求。
- ZLM 自带的 Windows 重启脚本按镜像名结束进程，并重新启动无参数的程序。用独立命名的测试进程复现时，接口返回成功，进程从指定配置的 37304 切换到测试默认配置的 37404。
- 修改已有安装的 ZLM HTTP 端口后，配置文件和数据库登记值不一致。旧版仍请求 37204，实际监听 37264，日志报 `zlm.node.config_converge_failed`。

## 修复后验证

使用与本地 SHA-256 一致的 v1.4.0 Windows 发行包副本，替换本次编译的托盘、后端和控制脚本。各实例使用独立数据目录、端口和进程。托盘通过 Windows 测试程序调用实际的控制窗口函数，节点管理通过登录后的 HTTP 接口验证。

| 步骤 | 结果 |
| --- | --- |
| 首次启动，读取节点列表 | API 端口 37204，RTP 端口 37214，范围 37214–37263，按需配置就绪 |
| 另起同名 ZLM，故意在本包 zlm.pid 写入另一个实例的 PID，再从节点管理重启 | 约 3.2 秒达到 ready，另一实例仍在 37304 提供服务 |
| 将 UVP_ZLM_HTTP_PORT 改为 37264，执行托盘重启 | 21.1 秒返回成功，旧端口释放，SQLite、节点列表和实际监听均为 37264 |
| 再次从节点管理重启 | 约 3.2 秒达到 ready，进程号变化，仍监听 37264，按需配置就绪 |
| 从托盘停止 | 15.3 秒返回成功，无重复停止，测试包端口全部释放，另一个实例未受影响 |
| 中文及含空格目录下运行窗口测试 | 正常退出、非零退出、提前关窗均按预期处理 |

## 回归命令

在仓库根目录执行脚本测试，在 server 目录执行 Go 测试。最后一项在 Windows 上运行，会打开临时控制台窗口。

```sh
node --test scripts/standalone-windows-*.test.mjs scripts/windows-upgrade-*.test.mjs
cd server
go test ./app/gb28181 ./app/gb28181/zlm/service ./app/gb28181/zlm/heartbeat ./cmd/uvp-setup -run 'Builtin|Restart|Converge|PortSync|PortsSync'
go test -race ./app/gb28181/zlm/service ./app/gb28181/zlm/heartbeat
go test ./cmd/uvp-tray
```
