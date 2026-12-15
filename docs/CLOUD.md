# DJI4SIM Cloud 远程管理（Windows / Linux）

> 本云管理系统、Windows 适配与设备授权系统由 **云桥信息技术工作室** 开发。

> 平台支持：服务端支持 Linux x86_64（推荐，systemd）和 Windows；设备代理支持 Windows 和 Linux x86_64。Linux 是云端服务端与代理的正式支持平台。

> 当前协议版本：**0.4.0**。云端控制台在设备详情顶部显示“快捷接管”开关、图标化操作按钮和接管步骤。

## 1. 组成

- `dji4sim-cloud.exe` / `dji4sim-cloud-linux-amd64`：云端管理服务端。提供管理员登录、设备列表、遥测查看、远程命令排队，以及嵌入式 Web 控制台。
- `dji4sim-agent.exe` / `dji4sim-agent-linux-amd64`：设备端代理。轮询云端命令、采集本机 DJI4SIM 遥测、按白名单调用本机 DJI4SIM API。
- `dji4sim-cloud.ps1/.cmd`：Windows 上的启停、状态、日志、任务管理脚本。
- 设备端授权文件：云服务端签发 Ed25519 授权 token，代理写入 `license.json`，本机 DJI4SIM 用 `license-public.key` 验签。

当前数据流：

```text
管理员浏览器 ──HTTPS/HTTP──> dji4sim-cloud 服务端
                                  │
                    出站 HTTPS 轮询（设备主动发起）
                                  │
                           dji4sim-agent（设备端）
                                  │ 127.0.0.1:7575
                             DJI4SIM 本机控制服务
                                  │ AT / USB
                              Quectel 4G 模块
```

设备端是主动出站连接，所以不需要在 4G/内网设备上做端口映射，适合 CGNAT。

## 2. 已在本机 Windows 验证的内容

- 服务端与代理均为 Go 纯标准库实现。
- 管理控制台登录（PBKDF2 口令哈希、服务端会话、CSRF 保护）。
- 设备每 5 秒轮询云端，遥测默认 30 秒上报；`GET /api/network` 较重，设备端缓存 2 分钟，模式切换后强制刷新。
- 0.3.0 的已签名握手/请求、时间戳窗口、nonce 防重放、公钥绑定和不匹配密钥拒绝均已有单元测试；0.4.0 的 `auto_takeover_on/off/status` 已加入协议/代理路径测试；旧认证只通过显式 `allow_legacy_agent` 迁移开关开放。
- 远程命令白名单：`auto_mode`、`sms_mode`、`usbnet`、`reboot_module`、`refresh_sms`、`clear_module_sms`、`network_check`、`at`、`sms_send`、`call_status`、`call_dial`、`call_answer`、`call_hangup`、`esim_list`、`esim_download`、`esim_delete`、`esim_switch`、`esim_rename`、`proxy_status`、`proxy_on`、`proxy_off`、`wifi_probe`、`auto_takeover_on`、`auto_takeover_off`、`auto_takeover_status`。
- 已验证远程 AT（`AT+CSQ`，返回 `+CSQ: 25,99`）和远程“刷新短信”。
- 已用 headless Edge 实测登录、设备渲染、页面按钮，以及“设备授权”新增/删除临时设备码。
- 已实测授权门禁：解除授权后代理握手收到 403，本机 `/api/sms` 返回 403，`/api/network` 仍返回 200，本地 UI 显示未授权横幅并只保留网络页；重新启用后恢复。
- 设备号码识别：Windows 主程序在 `/api/status` 中通过 `AT+CNUM` 返回 `phone_number`；agent 随遥测上报，服务端设备列表/详情和“本机号码”字段显示当前 SIM/eSIM Profile 号码。VPS 需要运行包含此字段的新服务端二进制。
- 设备信息：本机 `/api/device-info` 汇总主机、模块、接口、Clash、全自动接管和 Wi-Fi 状态；agent 把它附在遥测中，云端“设备信息”卡片和“快捷接管”区域读取显示。设备签名绑定状态和指纹来自云端本身的签名验证结果。
- Windows 三个 AtStartup/SYSTEM 任务：
  - `DJI4SIM`：主 DJI4SIM 守护进程
  - `DJI4SIMCloud`：云端服务端
  - `DJI4SIMAgent`：设备端代理

本机验证实例：

- 服务端监听：`127.0.0.1:8080`
- 管理员初始口令和代理 token：`C:\ProgramData\DJI4SIM\cloud\data\bootstrap.json`
- 服务端配置：`C:\ProgramData\DJI4SIM\cloud\server.json`
- 设备代理配置：`C:\ProgramData\DJI4SIM\cloud\agent.json`
- 服务端公钥：`C:\ProgramData\DJI4SIM\cloud\license-public.key`
- 设备授权状态：`C:\ProgramData\DJI4SIM\cloud\license.json`
- 日志：`C:\ProgramData\DJI4SIM\cloud\cloud.log`、`agent.log`

`bootstrap.json` 包含明文初始口令，读取后请妥善保存并限制访问；修改口令可用：

```powershell
& 'C:\Program Files\DJI4SIM\bin\dji4sim-cloud.exe' passwd `
  -config 'C:\ProgramData\DJI4SIM\cloud\server.json'
```

执行后重启 `DJI4SIMCloud` 任务。

## 2.1 设备授权与握手

授权以**设备码**为单位，当前取模块 IMEI（经本机 `AT+CGSN` / `/api/status` 获取，例如 `860000000000000`）。

流程：

1. `DJI4SIMAgent` 启动时先清除旧的本地 `license.json`，确保开机后必须重新握手。
2. 代理读取本机 IMEI，向 `POST /api/agent/handshake` 提交 `device_id`、`device_code`、设备名、版本、Ed25519 公钥、时间戳、nonce 和握手签名。
3. 服务端检查设备码是否在授权表中、是否启用、是否过期。未通过返回 403。
4. 服务端验证时间窗口、nonce、签名以及公钥绑定关系；通过后服务端绑定该设备公钥，并用 Ed25519 私钥签发短期 token（默认 5 分钟租约），代理把它写入 `license.json`。
5. 本机 `dji4sim.exe` 读取并验证 token（公钥文件），验证失败/文件缺失时进入“仅上网”门禁；通过时解锁全部功能。
6. 代理默认每 30 秒重新握手；服务端停用、删除或到期后，下一次握手会被拒绝并立即清除本地授权。网络中断时，旧 token 继续有效到租约到期。
7. 云控制台“设备授权”面板可新增、编辑启用状态、设置到期日期、删除设备码。设备首次握手后设备码会显示在设备详情和授权面板中。

设备签名身份保存在 `agent.key`（默认在 `license_file` 同目录，可由 `agent_key_file` 指定）。0.3.0 默认强制签名；旧代理迁移期可在 `server.json` 临时设置 `"allow_legacy_agent": true`，该开关不允许已绑定公钥的设备降级。

### 2.2 轮询和结果签名

设备在 `/api/agent/poll` 和 `/api/agent/result` 上额外发送：

- `X-DJI4SIM-Agent-Timestamp`：Unix 秒；
- `X-DJI4SIM-Agent-Nonce`：16 字节随机数的 32 位小写十六进制；
- `X-DJI4SIM-Agent-Signature`：Ed25519 签名，覆盖请求方法、代理路径、时间戳、nonce 和请求体 SHA-256。

服务端拒绝超过 5 分钟的时间戳并缓存 nonce 10 分钟，避免重放。云端服务端代理路径带子路径前缀时，代理签名只签反向代理转发后的 `/api/...` 路径。

当前授权接口均需要管理员会话（CSRF 保护的写操作）：

- `GET /api/licenses`
- `POST /api/licenses`（按设备码新增或更新）
- `DELETE /api/licenses/{code}`
- `POST /api/devices/{id}/reset-key`（清除设备签名公钥，供设备丢失密钥或更换主机后重新绑定）

本机门禁放行：`/api/health`、`/api/status`、`/api/network`、`/api/network/traffic`、`/api/network/check-4g`、`/api/network/check-proxy`、`/api/license`。其余 `/api/*`（短信、eSIM、AT、模式切换、重启等）需要有效授权。

> 这是主机/应用层强制。物理 AT 访问、管理员权限改二进制、刷机可绕过；如果需要基带数据面不可绕过的锁定，需要受控网关/固件方案。

## 3. 管理命令（Windows）

```powershell
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' status
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' start
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' stop
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' restart
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' logs
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' open
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' install-autostart
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' uninstall-autostart
```

生成/导出服务端签名公钥（设备端主程序需要此公钥）：

```powershell
& 'C:\Program Files\DJI4SIM\bin\dji4sim-cloud.exe' public-key `
  -config 'C:\ProgramData\DJI4SIM\cloud\server.json' `
  -out 'C:\ProgramData\DJI4SIM\cloud\license-public.key'
```

服务管理脚本按 `server.json` 的 `listen` 地址推导控制台 URL。默认只监听 `127.0.0.1:8090`，所以只有本机或同主机反向代理能访问；需要管理网访问时必须通过 HTTPS 反向代理并做防火墙和白名单。

## 4. 远程部署到 VPS / Linux

### 4.1 交叉编译

在已适配的 Windows 源码目录执行：

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
go build -trimpath -ldflags='-s -w' -o dist\dji4sim-cloud-linux-amd64 ./cmd/dji4sim-cloud
go build -trimpath -ldflags='-s -w' -o dist\dji4sim-agent-linux-amd64 ./cmd/dji4sim-agent
```

将 `dji4sim-cloud-linux-amd64` 上传到 VPS 并安装：

```bash
sudo install -m 0755 dji4sim-cloud-linux-amd64 /usr/local/bin/dji4sim-cloud
```

### 4.2 初始化服务端

```bash
sudo mkdir -p /etc/dji4sim-cloud /var/lib/dji4sim-cloud
sudo /usr/local/bin/dji4sim-cloud init \
  -config /etc/dji4sim-cloud/server.json \
  -listen 127.0.0.1:8080 \
  -data-dir /var/lib/dji4sim-cloud \
  -log-file /var/lib/dji4sim-cloud/cloud.log
```

`-listen 127.0.0.1:8080` 表示服务端只监听本机，由反向代理对外提供 HTTPS；请勿把 8080 直接暴露到公网。初始化默认启用 `secure_cookies`，只有本机纯 HTTP 调试时才应显式关闭。

初始化结束会打印管理员初始口令；它同时保存在 `/var/lib/dji4sim-cloud/bootstrap.json`。请立即保存口令，并在配置完成后删除该文件。

`init` 还会生成 Ed25519 授权密钥对，并把公钥写到数据目录（通常为 `/var/lib/dji4sim-cloud/license-public.key`）；私钥和公钥都存于 `server.json`。私钥只应保存在服务端。旧版配置首次执行 `serve` 时也会自动补齐密钥并保存配置。

生成的 `server.json` 包含：

```json
{
  "secure_cookies": true,
  "allow_legacy_agent": false
}
```

旧代理迁移只能临时把 `allow_legacy_agent` 设为 `true`；当前 0.4.0 仍默认要求设备签名握手。0.4.0 的 `auto_takeover_*` 命令需要 0.4.0 代理；0.3.0 已签名代理仍可执行原有命令。signed agent identity 的详细说明见 [SECURITY.md](../SECURITY.md)。

建议目录和文件权限：

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin dji4sim
sudo chown -R dji4sim:dji4sim /etc/dji4sim-cloud /var/lib/dji4sim-cloud
sudo chmod 600 /etc/dji4sim-cloud/server.json
```

### 4.3 systemd

`/etc/systemd/system/dji4sim-cloud.service`：

```ini
[Unit]
Description=DJI4SIM Cloud server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=dji4sim
Group=dji4sim
ExecStart=/usr/local/bin/dji4sim-cloud serve -config /etc/dji4sim-cloud/server.json
Restart=always
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
PrivateDevices=true
RestrictSUIDSGID=true
LockPersonality=true
RestrictRealtime=true
CapabilityBoundingSet=
AmbientCapabilities=
ReadWritePaths=/var/lib/dji4sim-cloud

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now dji4sim-cloud
```

### 4.4 HTTPS 反向代理

使用 Caddy（自动 TLS）示例，`/etc/caddy/Caddyfile`：

```caddyfile
cloud.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

公网防火墙只放行 443（以及你的 SSH 来源），不要放行 8080。可使用 `deploy/linux/harden-firewall.sh` 收紧 UFW 规则，并确认 nginx/Caddy 只暴露 HTTPS。

如果不用域名而使用自签证书，建议直接用服务端配置里的 `tls_cert`/`tls_key`，或者在反向代理层提供可信证书；设备代理会拒绝公网明文 HTTP。

### 4.5 设备代理

在服务端生成设备配置（需要读取服务端 `agent_token`）：

```bash
/usr/local/bin/dji4sim-cloud agent-config \
  -config /etc/dji4sim-cloud/server.json \
  -out /tmp/dji-agent.json \
  -server-url https://cloud.example.com \
  -device-id dji-qdc507-site1 \
  -device-name 'DJI EG25G site 1' \
  -local-base-url http://127.0.0.1:7575
```

生成的代理配置可包含独立的 `agent_key_file`；首次握手时设备端会自动生成 `agent.key`（默认与 `license_file` 同目录）。不要把 `agent.key` 复制到多个设备或提交到仓库。

把 `/tmp/dji-agent.json` 拷到设备，作为 `dji4sim-agent` 的 `-config`。Windows 上使用带 SYSTEM 权限的计划任务运行；云服务脚本 `install-autostart` 已演示该方式。

授权相关注意点：

- `server_url` 允许带 HTTPS 路径前缀（例如挂在 nginx 子路径下的 `https://cloud.example.com/dji4sim`）；代理会在这个基础路径后拼接 `/api/agent/...`。不要带 query 或 fragment。如果旧路径重定向到新路径，必须使用 308 保留 POST；使用 301 时 Go 会把 POST 改成 GET，agent 接口返回 405。
- 每个设备必须同时拿到服务端的 `license-public.key`（放在本机 DJI4SIM 读取的路径；Windows 默认 `C:\ProgramData\DJI4SIM\cloud\license-public.key`），否则主程序会一直认为未授权。
- 设备代理会自动把握手返回的 token 写入 `license.json`。Windows 默认路径为 `C:\ProgramData\DJI4SIM\cloud\license.json`；Linux/OpenWrt 默认路径为 `/var/lib/dji4sim/license.json`。需要改路径时，生成配置时加 `-license-file`；复检间隔可用同一命令的 `-license-recheck-seconds` 设置（默认 30 秒）。
- 服务端签名 token 默认租约 300 秒（`server.json` 中 `license_lease_seconds`）。设备每次握手成功后续租；被停用、删除或过期会在下一次握手被拒绝。网络中断时旧 token 继续有效到租约到期。
- 跨平台生成代理配置时不需要写死路径：不传 `-license-file`，代理启动时会按目标系统补默认值。

### 4.6 公网部署检查

- 云服务端只监听 `127.0.0.1:8080` 或内网地址，由 HTTPS 反向代理对外。
- 设备号码识别依赖设备端 `AT+CNUM` 支持；当前 SIM 能返回本机号码，切换到其他 SIM/Profile 后最多 60 秒或重启主程序后刷新。
- `/api/login` 有登录失败限流，服务端会话带 CSRF 校验。
- `bootstrap.json` 含初始口令，部署完成后删除。
- 设备代理只允许对私网/回环地址使用 HTTP；公网 `server_url` 必须是 HTTPS。
- 每个设备配置和 `agent_token` 应限制读取权限。
- 目前所有设备共享一个 `agent_token`；较大规模部署建议后续增加每设备 token 和撤销/轮换。
- 授权检查在云端命令/轮询和本机 DJI4SIM 门禁两层生效；仅管理员可以维护授权表，删除/停用后要等设备下一次握手生效。
- 授权签名私钥在 `server.json` 内，按口令级机密保护；`license-public.key` 可以分发到设备，但不能反推出私钥。
- 服务端状态使用 JSON 文件持久化（`data/state.json`）；适合当前单机验证和小规模，生产应接入数据库与审计。

## 5. 远程命令白名单

| 类型 | 本机 DJI4SIM 调用 | 说明 |
| --- | --- | --- |
| `auto_mode` | `POST /api/network/auto` | 切到自动模式（短信 URC + 4G ECM） |
| `sms_mode` | `POST /api/network/usbnet` `{mode:0}` | 切到短信/AT 模式 |
| `usbnet` | `POST /api/network/usbnet` | 指定 `mode` 0–3 |
| `reboot_module` | `POST /api/network/reboot-module` | 重启模块（会重新枚举 USB） |
| `refresh_sms` | `POST /api/sms/refresh` | 刷新短信 |
| `clear_module_sms` | `POST /api/sms/clear-module` | 清空模块短信存储 |
| `network_check` | `POST /api/network/check-4g` | 检测 4G 出口 |
| `at` | `POST /api/at` | 执行 AT 命令（管理员权限） |
| `sms_send` | `POST /api/sms/send` | 通过模块发送短信 |
| `call_status` | `GET /api/calls` | 读取当前通话状态 |
| `call_dial` | `POST /api/calls/dial` `{number}` | 拨打电话（只支持呼叫控制） |
| `call_answer` | `POST /api/calls/answer` | 接听当前来电 |
| `call_hangup` | `POST /api/calls/hangup` | 挂断当前通话 |
| `esim_list` | `GET /api/esim` | 读取 eUICC Profile 列表 |
| `esim_download` | `POST /api/esim/download` | 下载并添加 eSIM Profile |
| `esim_delete` | `DELETE /api/esim/profile` | 删除指定 ICCID 的 Profile |
| `esim_switch` | `POST /api/esim/switch` | 启用指定 Profile |
| `esim_rename` | `PATCH /api/esim/profile` | 修改 Profile 名称 |
| `proxy_status` | `GET /api/proxy/status` | 读取设备端 Clash/mihomo 状态 |
| `proxy_on` | `POST /api/proxy/on` | 启动设备端 Clash 代理 |
| `proxy_off` | `POST /api/proxy/off` | 停止设备端 Clash 代理 |
| `wifi_probe` | `POST /api/wifi/probe` | 探测模块与主机 Wi-Fi 能力 |
| `auto_takeover_on` | `POST /api/auto-takeover` `{enabled:true}` | 开启全自动接管并触发一次立即检查 |
| `auto_takeover_off` | `POST /api/auto-takeover` `{enabled:false}` | 关闭全自动接管；不自动撤销已有网络/代理状态 |
| `auto_takeover_status` | `GET /api/auto-takeover` | 读取接管阶段、步骤和最近错误 |

命令只有管理会话可创建；设备代理每 5 秒取一次。eSIM 下载等长任务会扩展代理命令超时，但会在执行期间暂停轮询，属于已知限制。命令超过 10 分钟未送达或未回报结果会显示为过期。设备未授权、授权被停用/过期或尚未完成成功握手时，服务端拒绝排队命令；设备端本机门禁也会拒绝短信/eSIM/AT/网络模式类操作。

## 6. 迁移到 Linux / OpenWrt 的接口

服务端和代理是独立 Go 可执行文件，云端协议不依赖 Windows。后续可以把设备侧控制服务换到 Linux/OpenWrt，只要保留一个本机 HTTP API：

- `/api/health`
- `/api/status`
- `/api/network`
- `/api/network/traffic`
- `/api/license`（返回本机授权状态；未授权时仍需放行）
- `/api/sms`、`/api/sms/status`、`/api/sms/send`
- `/api/at`
- `/api/network/auto`、`/api/network/usbnet`、`/api/network/reboot-module`
- `/api/device-info`（新代理需要该接口上报设备信息）
- `/api/auto-takeover`（全自动接管开关与状态）
- `/api/proxy/status`、`/api/proxy/on`、`/api/proxy/off`（代理开关）

Windows 版作为功能验证和协议基线，云的远端部分不需要重写。当前未在当前 Windows 主机上实际运行 OpenWrt；OpenWrt 需要目标路由器/小主机和原生 WiFi 硬件。

## 7. WiFi 与固件逆向

当前主机没有 WiFi 网卡；QDC507 当前固件对 `AT+QWIFICFG?`、`AT+QWIFICFG=?`、`AT+QWIFICFG="version"`、`AT+QCFG="wifi"`、`AT+QWLAN?`、`AT+QWFW?` 均返回 `ERROR`；Windows 的 `netsh wlan show interfaces` 报告没有无线接口，`netsh wlan start hostednetwork` 也启动失败。当前版本提供 `/api/wifi/status`、`/api/wifi/probe`、`/api/wifi/ap` 和本地 UI 探测/尝试入口，但当前硬件无法开启 AP。可行性、硬件限制与固件逆向风险评估见 `docs/FIRMWARE-ASSESSMENT.md`。
