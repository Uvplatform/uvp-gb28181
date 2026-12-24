# 国标抓拍上传入口

独立包（Linux/Windows）与 Compose 安装脚本首次启动时会自动生成 `config/nginx.d/snapshot-upload.conf`（监听 `0.0.0.0:51065`，Windows 为 `15565`，Compose 为端口段基址 + 65），并把端口作为 `UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT` 交给后端。公网部署下平台会自动拼出 `http://<SIP 公网对外 IP>:<端口>` 作为上传地址，配置页无需手工填写。

1. 如需自定义监听地址或端口，参考 [Nginx 配置示例](nginx.conf.example) 修改安装目录的 `config/nginx.d/snapshot-upload.conf`，并让端口与部署声明的 `UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT` 保持一致。Linux、Windows 和 Compose 的 Nginx 模板都会加载该目录；升级不会覆盖已存在的文件。
2. 重载 Nginx（或重启服务）。在「国标服务配置 → 国标相关 → 抓拍上传地址」中，默认自动模式即可；只有需要指定私网入口时才展开「高级」切到手动模式。
3. 从配置页选一个在线的 GB/T 28181-2022 通道做测试抓拍，检查图片入库。独立端口仅接收抓拍的 POST 和 PUT。已支持 HTTPS 的设备可配置指向受信任证书的 HTTPS 收图入口。

HTTP 应运行在设备专网或 VPN 上。跨公网部署可由站点内网关接收设备的 HTTP 上传，再通过 HTTPS 转发。默认生成配置监听 `0.0.0.0`，依赖限流与后端任务令牌鉴权；只给内网/VPN 设备用时请改回对应网卡地址。

自动模式优先使用部署声明的完整入口 `UVP_SNAPSHOT_UPLOAD_BASE_URL`。公网部署也可声明独立收图入口对设备开放的 HTTP 端口 `UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT`，平台会与已保存的 SIP 公网对外 IP 组成上传地址。这个端口应填写外部映射后的端口，配置项只负责下发地址。自动模式缺少公网入口时，配置页会自动展开「高级」区显示原因。公网平台上的专网或 VPN 设备可通过手动模式明确使用私网入口。

Linux 和 Windows 独立安装使用 `config/config.env`，Compose 使用 `.env`（安装脚本会自动写入默认端口）。部署参数也可写进持久化的 `config/config.yml`，分别对应 `gb28181.snapshot_upload.automatic_base_url` 和 `gb28181.snapshot_upload.public_http_port`。环境变量优先，修改部署变量后重启后端进程使其生效。
