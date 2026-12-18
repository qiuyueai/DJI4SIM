# DJI4SIM v1.2.0 发布说明

日期：2026-12-18

## 新增

- **Clash 订阅自动下载与定时更新**：在设备端本机页面和云端控制台都可以填写 Clash/mihomo 订阅 URL，设备会立即下载订阅配置，并按设置的间隔自动拉取更新。
- 设备端会校验订阅内容是否为可用的 Clash 配置，拒绝包含 `allow-lan: true` 或非环回 `external-controller` 的配置；订阅下载失败时保留原有 `config.yaml`。
- 订阅状态会记录最近更新时间、下次更新时间、HTTP 状态、内容大小和失败原因；订阅 URL 不回显在页面或云端，只显示主机名。
- 云端控制台新增 `proxy_subscription`、`proxy_subscription_refresh`、`proxy_subscription_clear` 命令，远程配置、立即刷新或清除设备端 Clash 订阅。

## 升级说明

- 服务端、设备代理和本机客户端需同步升级到 1.2.0，云端订阅命令才会下发到设备端。
- 设备端订阅状态保存在本机代理目录的 `subscription.json`，其中包含订阅 URL，请按机密文件保护，不要上传或分享。
- 云端服务端仍只监听环回地址，公网访问经 HTTPS 反向代理；设备端保持出站 HTTPS 轮询，无需开放入站端口。

## 已知限制

- 节点/地区切换、代理模式、规则更新和 TUN 源头接管已集成；实际节点切换依赖 Clash 配置中的 external-controller。
- macOS arm64 发行包需要 Apple Silicon Mac 运行 `scripts/package-macos-arm64.sh v1.2.0` 生成。
