# 国标抓拍上传入口

1. 将 [Nginx 配置示例](nginx.conf.example) 复制到安装目录的 `config/nginx.d/snapshot-upload.conf`。Linux、Windows 和 Compose 的 Nginx 模板会加载该目录。把示例的回环地址改成设备能访问的内网或 VPN 地址，并选择空闲端口。
2. 重载 Nginx。在「国标服务配置 → 国标相关 → 抓拍上传地址」填入设备可达的入口，例如 `http://capture.example.internal:51065`。部署也可通过后端进程的 `UVP_SNAPSHOT_UPLOAD_BASE_URL` 环境变量提供自动模式的地址。
3. 从配置页选一个在线的 GB/T 28181-2022 通道做测试抓拍，检查图片入库。独立端口仅接收抓拍的 POST 和 PUT。已支持 HTTPS 的设备可配置指向受信任证书的 HTTPS 收图入口。

HTTP 应运行在设备专网或 VPN 上。跨公网部署可由站点内网关接收设备的 HTTP 上传，再通过 HTTPS 转发。示例默认只监听回环地址。
