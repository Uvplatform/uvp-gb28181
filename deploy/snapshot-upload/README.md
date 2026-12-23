# 国标抓拍上传入口

1. 将 [Nginx 配置示例](nginx.conf.example) 复制到安装目录的 `config/nginx.d/snapshot-upload.conf`。Linux、Windows 和 Compose 的 Nginx 模板会加载该目录。把示例的回环地址改成设备能访问的内网或 VPN 地址，并选择空闲端口。
2. 重载 Nginx。在「国标服务配置 → 国标相关 → 抓拍上传地址」选择自动或手动。手动模式填写设备可达的入口，例如 `http://capture.example.internal:51065`。
3. 从配置页选一个在线的 GB/T 28181-2022 通道做测试抓拍，检查图片入库。独立端口仅接收抓拍的 POST 和 PUT。已支持 HTTPS 的设备可配置指向受信任证书的 HTTPS 收图入口。

HTTP 应运行在设备专网或 VPN 上。跨公网部署可由站点内网关接收设备的 HTTP 上传，再通过 HTTPS 转发。示例默认只监听回环地址。

自动模式优先使用部署声明的完整入口 `UVP_SNAPSHOT_UPLOAD_BASE_URL`。公网部署也可声明独立收图入口对设备开放的 HTTP 端口 `UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT`，平台会与已保存的 SIP 公网对外 IP 组成上传地址。这个端口应填写外部映射后的端口，配置项只负责下发地址。自动模式缺少公网入口时，配置页会显示原因。公网平台上的专网或 VPN 设备可通过手动模式明确使用私网入口。

Linux 和 Windows 独立安装使用 `config/config.env`，Compose 使用服务环境变量。部署参数也可写进持久化的 `config/config.yml`，分别对应 `gb28181.snapshot_upload.automatic_base_url` 和 `gb28181.snapshot_upload.public_http_port`。环境变量优先，修改部署变量后重启后端进程使其生效。
