# Clash / mihomo 源头代理

DJI4SIM 的“设备”页支持托管一个外部 mihomo（Clash.Meta）核心。代理只有在本地配置了核心与 YAML 配置后才能启用；关闭开关会终止该进程。

## Windows 安装核心

以管理员 PowerShell 运行：

```powershell
.\scripts\install-clash-windows.ps1
```

脚本会下载并校验：

- mihomo Windows amd64 核心；
- Wintun 驱动 DLL（TUN 模式需要）。

并安装到：

```text
C:\ProgramData\DJI4SIM\proxy\mihomo.exe
C:\ProgramData\DJI4SIM\proxy\wintun.dll
C:\ProgramData\DJI4SIM\proxy\config.yaml
```

也可以手动把 `mihomo.exe` 和 `wintun.dll` 放到该目录。

## 配置

1. 在“设备”页上传一份 Clash/mihomo YAML 配置，或编辑 `C:\ProgramData\DJI4SIM\proxy\config.yaml`。
2. 配置必须保持：

   ```yaml
   allow-lan: false
   external-controller: 127.0.0.1:9090
   ```

   管理器会拒绝 `allow-lan: true` 或非环回的 `external-controller`。
3. 使用 TUN 模式时配置需包含：

   ```yaml
   tun:
     enable: true
     stack: system
     auto-route: true
     auto-detect-interface: true
   ```

   这样才能接管主机网络栈流量，即“源头级”代理。未启用 TUN 时只会开放本地 mixed-port，不能保证所有程序都走代理。
4. 不要把真实订阅、密码、token 或私钥提交到仓库或 Issue。生产环境应限制 `C:\ProgramData\DJI4SIM\proxy` 的 ACL。

`config.example.yaml` 是可启动的默认直连示例（`PROXY` 组默认选择 `DIRECT`）。替换 `proxies` 中的示例节点后，在 Clash 控制 API/其他客户端中切换代理组，或改写配置中的组选择。

## 订阅地址自动更新

Windows 和 macOS 的“设备”页都提供“Clash 配置订阅”：

1. 填写订阅地址、自动更新间隔（1–168 小时，默认 6 小时）和可选 User-Agent；
2. 点击“保存并更新”会立即下载，写入 `config.yaml` 并校验；
3. 之后按间隔自动更新；如果代理正在运行，会重启以应用新配置；
4. “立即更新订阅”用于手动刷新，“移除订阅”不会删除已下载的 `config.yaml`。

订阅返回内容必须是 Clash/Mihomo YAML（包含 `proxies` 或 `proxy-providers`），同样必须满足 `allow-lan: false` 和环回 `external-controller` 限制。Base64/HTML 响应会被拒绝并提示切换订阅格式。订阅地址保存在本机代理目录的 `subscription.json`（权限 600），不会通过 `/api/device-info` 上报；`GET/PUT/DELETE /api/proxy/subscription` 与 `POST /api/proxy/subscription/refresh` 提供本机管理接口。

## 节点、模式和规则

- 启动代理后，`GET /api/proxy/options` 返回可手动选择的 `Selector` 节点组、当前节点、自动选择组、代理模式、规则数量和规则来源；
- `POST /api/proxy/selection` 选择节点/地区，`POST /api/proxy/mode` 切换 `rule/global/direct`；
- `POST /api/proxy/rules/update`：有订阅时重新下载订阅（内嵌规则一并更新）；没有订阅且配置含 `rule-providers` 时通过 Clash 控制接口更新规则集；
- `POST /api/proxy/tun` 保存 TUN 开关。开启后，所有后续手动上传和订阅下载都会在写入 `config.yaml` 前叠加 `tun`、DNS 和直连规则；原始配置保存在 `config.base.yaml`，关闭后可恢复。

TUN 覆盖默认写入 `stack: system`、`auto-route: true`、`dns-hijack: any:53`，并启用 HTTP/TLS/QUIC sniffer，使系统 DNS 结果被网关缓存时仍能按域名匹配规则。覆盖还从 `tun-direct-rules.txt` 读取直连规则（每行一条 Clash 规则）。形如 `IP-CIDR,154.36.178.113/32,DIRECT,no-resolve` 的规则同时会加入 `tun.route-exclude-address`。云管理域名或代理服务器流量应加入该文件以保持可管理性。

macOS 上创建 utun 需要 root 权限；普通用户运行内核会报 `configure tun interface: Connect: operation not permitted`。仓库的 `scripts/install-macos-privileged.sh` 会把本机控制端安装为 root LaunchDaemon，TUN 才能正常启动。Windows 上则需要以管理员/SYSTEM 服务账户运行。

## 开关和远程控制

- 本地：`设备`页的“启动代理 / 停止代理”。
- 云端：“远程操作”里的“启动 Clash 代理 / 停止 Clash 代理 / 读取 Clash 状态”。
- 启用后，`/api/device-info` 会向云端上报代理运行状态、TUN 配置状态和日志尾部。

TUN 会改变主机默认路由，可能短暂影响云端管理连接。建议在本地或受控维护窗口启用，并确认配置中的代理节点可用。
