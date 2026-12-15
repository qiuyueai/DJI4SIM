# DJI4SIM 维护手册

维护对象：Windows 本机端 DJI4SIM（Baiwang QDC507 / EG25G-QDC507）+ Linux/Windows 云端服务端与设备代理。

本手册由 **云桥信息技术工作室** 维护。使用说明见 `docs/USAGE.md`，已知问题见 `docs/KNOWN-ISSUES.md`，开发接口和代码结构见 `docs/DEVELOPER.md`。

## 1. 推荐部署拓扑

```text
Windows 主机
  ├─ DJI4SIM（127.0.0.1:7575）── USB AT / ECM ── QDC507 4G 模块
  └─ DJI4SIMAgent ── HTTPS ──> VPS 云端（/dji4sim/ 反向代理前缀）
                                      │
                                 管理浏览器
```

实际部署时请使用自己的域名、设备 ID 和设备码，不要复用示例值。VPS 服务建议只监听 `127.0.0.1:8090`，由 HTTPS 反向代理对外提供。Windows 计划任务使用 SYSTEM 身份运行。

## 2. 文件与目录

### Windows

```text
C:\Program Files\DJI4SIM\bin\dji4sim.exe          主服务
C:\Program Files\DJI4SIM\bin\dji4sim-agent.exe    云端代理
C:\Program Files\DJI4SIM\bin\dji4sim-cloud.exe    可选的本机测试用云端
C:\Program Files\DJI4SIM\dji4sim.cmd              主服务管理入口
C:\Program Files\DJI4SIM\dji4sim-cloud.cmd        本机云端管理入口
C:\Program Files\DJI4SIM\docs\                    维护 / 开发 / 云端文档

C:\ProgramData\DJI4SIM\logs\app.out.log            主程序标准输出
C:\ProgramData\DJI4SIM\logs\app.err.log            主程序标准错误
C:\ProgramData\DJI4SIM\logs\supervisor.log         主守护日志
C:\ProgramData\DJI4SIM\cloud\agent.json            代理配置（含设备 token）
C:\ProgramData\DJI4SIM\cloud\agent.key             每设备 Ed25519 签名私钥
C:\ProgramData\DJI4SIM\cloud\agent.log             代理日志
C:\ProgramData\DJI4SIM\cloud\license-public.key    VPS 授权签名公钥
C:\ProgramData\DJI4SIM\cloud\license.json          代理写入的短期授权状态
C:\ProgramData\DJI4SIM\proxy\mihomo.exe            可选 Clash/mihomo 核心
C:\ProgramData\DJI4SIM\proxy\wintun.dll            TUN 模式驱动
C:\ProgramData\DJI4SIM\proxy\config.yaml           Clash 配置（含节点/订阅凭据）
C:\ProgramData\DJI4SIM\proxy\clash.log             Clash 日志
```

`agent.json`、`agent.key`、`license-public.key`、`license.json`、`proxy/config.yaml` 属于敏感运行数据。`license.json` 可重新握手生成；`agent.json` 里的 `agent_token`、`agent.key` 和代理节点凭据不要发到公共渠道。

### VPS

```text
/usr/local/bin/dji4sim-cloud
/etc/dji4sim-cloud/server.json
/var/lib/dji4sim-cloud/state.json
/var/lib/dji4sim-cloud/bootstrap.json
/var/lib/dji4sim-cloud/license-public.key
```

服务管理：

```bash
systemctl status dji4sim-cloud
journalctl -u dji4sim-cloud -f
nginx -T
```

nginx 站点文件：`/etc/nginx/sites-enabled/dji4sim`。`/dji4sim/` 必须把路径改写为服务端根路径；代理地址应为 `https://cloud.example.com/dji4sim`（不带末尾 `/`）。

## 3. 正常巡检

### 3.1 Windows

```powershell
& 'C:\Program Files\DJI4SIM\dji4sim.cmd' status
& 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' status

Invoke-RestMethod 'http://127.0.0.1:7575/api/health'
Invoke-RestMethod 'http://127.0.0.1:7575/api/status'
Invoke-RestMethod 'http://127.0.0.1:7575/api/license'
Invoke-RestMethod 'http://127.0.0.1:7575/api/calls'
```

期望：

- `health.ok=true`，`port` 为实际枚举到的串口。
- `status.imei` 为设备 IMEI，`status.phone_number` 为当前 SIM/Profile 号码（`AT+CNUM`）。
- `license.authorized=true`，`expires_at` 在有效期内；代理默认每 30 秒握手并在每次成功后签发约 5 分钟租约。
- `/api/calls` 返回 `available: true`；空闲时应为 `state: "idle"`、`calls: []`。

### 3.2 VPS

```bash
curl -fsS https://cloud.example.com/dji4sim/api/health
sudo systemctl status dji4sim-cloud --no-pager
sudo journalctl -u dji4sim-cloud -n 100 --no-pager
```

登录控制台后应看到：

- “设备授权”里有设备码 `860000000000000` 且处于有效状态；
- 设备列表里 `dji-win-demo` 在线、已授权；
- 设备详情里显示“设备码”“本机号码”“授权状态”。

云端设备在 30 秒无上报后会显示离线是正常行为；代理每 5 秒轮询命令、每 30 秒上报遥测。

## 4. 启停、重启与自启动

### Windows

```powershell
& 'C:\Program Files\DJI4SIM\dji4sim.cmd' restart
& 'C:\Program Files\DJI4SIM\dji4sim.cmd' stop
& 'C:\Program Files\DJI4SIM\dji4sim.cmd' start

Stop-ScheduledTask DJI4SIMAgent
Start-ScheduledTask DJI4SIMAgent
Get-ScheduledTask DJI4SIM,DJI4SIMAgent,DJI4SIMCloud
```

主服务由守护进程托管，不要只结束单个 `dji4sim.exe` 而不处理守护进程。

### VPS

```bash
sudo systemctl restart dji4sim-cloud
sudo nginx -t && sudo systemctl reload nginx
```

重启主服务后，如果同时更换了 `license-public.key`，必须重启 `DJI4SIM` 主程序重新加载公钥；主程序在进程启动时加载公钥，不会热替换。

## 5. 授权与设备接入

流程：

1. 代理启动时删除本地 `license.json`。
2. 代理读取本机 IMEI，向 `/api/agent/handshake` 发送设备码、公钥和签名。
3. VPS 检查授权记录和签名，通过后绑定设备公钥并签发短期 Ed25519 token。
4. 代理写 `license.json`，主程序验签后解锁管理功能。
5. 未授权/停用/过期/握手失败时，主程序只允许状态和网络诊断接口，本地 UI 显示未授权横幅并切换到网络页。

操作入口：云控制台“设备授权”面板。新增或重新启用后，等设备下一次握手生效（≤30 秒）。

0.3.0 新增设备签名身份：

- 每个设备的 `agent.key` 首次启动自动生成，路径见 `agent_key_file` 或 `license_file` 同目录；
- 握手、轮询和结果都要求签名；服务端验证时间戳、nonce、公钥绑定关系；
- 迁移旧代理时只能在 `server.json` 临时设置 `"allow_legacy_agent": true`，完成升级后关闭；
- 设备密钥丢失时先停用授权，再执行 `POST /api/devices/{id}/reset-key`，删除旧 `agent.key` 后重新握手。

密钥更换：

1. 在 VPS 上使用现有 `server.json` 导出公钥，或让服务端重新生成配置；
2. 替换设备端 `C:\ProgramData\DJI4SIM\cloud\license-public.key`；
3. 重启 Windows `DJI4SIM` 主程序；
4. 用新密钥重新签发授权并确认 `/api/license` 为 `authorized: true`。

**不要**把 `server.json` 的 `license_private_key` 或 `bootstrap.json` 发到不可信渠道。

## 6. 电话控制（当前边界）

本机新增接口：

```text
GET  /api/calls
POST /api/calls/dial      {"number":"13800138000"}
POST /api/calls/answer
POST /api/calls/hangup
```

本机 UI 的“电话”页和顶部来电横幅会轮询 `/api/calls`。底层命令：

```text
AT+CPAS   通话活动状态
AT+CLCC   当前通话列表
ATD<number>;  语音拨号
ATA       接听
ATH       挂断
```

已经验证到控制层：`AT+CPAS`、`AT+CLCC`、`ATH` 正常响应；当前无通话时为 idle。是否能在运营商侧成功建立呼叫需要一个真实测试号码。语音音频**尚未打通**：

- 当前 QDC507 USB 组合只暴露 DM/NMEA/AT/Modem/ECM 五个接口，没有 UAC 音频接口；
- 固件中 `AT+QPCMV` 写操作被裁剪，NMEA PCM/UAC 路由不能仅靠 AT 开启；
- 参考公开项目的研究，实际语音需要在模块上开启 ADB/UAC 并加载匹配内核驱动和 PCM 路由 helper，属于独立的“模块语音运行时”工程，不能通过改主机页面实现。
- 当前 SIM 的 CS 注册被拒（`AT+CREG` 0,3），IMS 状态为 0；开启 VoLTE/IMS 也需要单独变更和运营商侧测试。

因此，当前“电话”页交付的是**呼叫控制和状态显示**，不包含双向语音；不要把它当成普通手机通话来验收。

## 7. 短信

已验证：

- 短信发送：PDU 模式；
- 短信接收：URC/轮询与模块存储读取；
- 收件箱可在本机和云端显示。

本次修复了 PDU 目标地址类型：不带 `+` 的国内号码使用 `TON=0x81`；带 `+` 的号码保持国际格式 `0x91`。旧版把所有号码按国际格式编码，可能导致运营商接受但投递失败。

排查顺序：

1. 本机 `/api/sms/status`、`/api/sms`；
2. 云端命令记录中的 `sms_send` 结果（`done` 且 `sent:true` 表示模块已接受提交）；
3. 收件号码是否正确；模块本机号码用 `AT+CNUM` 查询；
4. 短信中心 `AT+CSCA?` 是否已配置；
5. `AT+CPMS?`、`/api/sms` 中是否收到回信或发送到本机号码的自测短信；
6. 若仅中国移动/联通某号收不到，使用另一个运营商号码或本机号码复测。

## 8. SIM 号码识别

- `Status.PhoneNumber` 来自 `AT+CNUM`，主服务缓存约 60 秒。
- 设备状态上报到云端后，服务端设备摘要/详情和 UI 显示 `phone_number`。
- VPS 服务端需要更新到包含该字段的新版本后才会显示；旧服务端会忽略新字段。
- 切换 SIM / eSIM Profile 后，号码会在缓存过期或主服务重新启动后刷新。

## 9. eSIM

当前设备没有检测到可用 eUICC：

```text
/api/esim  -> 未发现任何 eUICC: 打开 logical channel ERROR
AT+QDSIM?  -> +QDSIM: 0
```

当前插入的是普通实体 SIM，因此不能下载/切换 eSIM Profile。代码已具备 eUICC/eSTK 的 Profile 查看、下载、启用、改名、删除和切换功能；需要：

- 在 SIM 卡槽放入兼容的 eUICC/eSIM 卡（标准 GSMA ISD-R 或本代码支持的 eSTK 卡）；或
- 更换带 eUICC 的硬件。

在硬件到位前，UI 中“eSIM/卡片”页报错是预期行为，不代表主服务故障。

## 10. 日志与故障定位

### 10.1 设备离线 / 授权失败

1. 在 Windows 查看 `agent.log`，关键词：`cleared local license state`、`cloud handshake`、`authorized`、`403`、`405`、`dial tcp`、`context deadline`。
   - 出现 `405 Method Not Allowed` 且访问的是重定向后的旧路径：说明 agent 仍使用旧 `server_url`，POST 重定向被 Go 改成 GET；把 `agent.json` 的 `server_url` 改为当前 HTTPS 地址并重启代理。旧路径兼容跳转应使用 308，不要使用 301。
2. 确认 `agent.json` 的 `server_url` 是 `https://cloud.example.com/dji4sim`，末尾不要加 `/`。
3. 确认 `/var/lib/dji4sim-cloud/license-public.key` 与 Windows 端公钥一致；更换公钥后要重启主服务。
4. 在 VPS 控制台确认授权存在且启用。
5. VPS 端 `journalctl -u dji4sim-cloud -n 200`、nginx error log、`curl .../dji4sim/api/health`。

### 10.2 云端 502/404

- `502`：本机 `dji4sim-cloud` 未监听 `127.0.0.1:8090`，或 nginx 转发地址错；
- `404`：nginx 的 `/dji4sim/` 改写规则有问题，或 agent 的 `server_url` 缺少 `/dji4sim` 前缀；
- `401`：代理 token 不一致或管理会话过期；
- `403`：设备未授权、授权停用/过期、握手尚未成功，或请求缺少 CSRF。

### 10.3 电话页无状态

1. `/api/calls` 是否 `available:true`；
2. `AT+CPAS`、`AT+CLCC` 是否能直接通过 `/api/at` 执行；
3. 若只有 `AT+CLCC` 返回数据条目但 `AT+CPAS: 0`，系统会只显示语音通话并过滤非语音条目；
4. 真实语音无声属于当前已知硬件/固件限制，见第 6 节。

### 10.4 短信送达失败

先看云端最新 `sms_send` 命令的 `output` 和 `error`，再按第 7 节排查。用模块本机号码做自发自收可以区分发送、网络投递和收信流程。

### 10.5 eSIM 报错

若错误为“未发现任何 eUICC”，先确认卡槽里是 eUICC，而不是普通 SIM。不要反复重试下载；当前没有 eUICC 时每次都会失败。

### 10.6 签名握手失败

- 云端日志若出现 `signed agent request required`，说明服务端与代理版本不一致或迁移开关未设置。升级两者到 0.4.0 后重试；
- `device signing key is not registered`：设备尚未完成授权握手；确认设备授权启用并等待下一轮握手；
- `invalid agent handshake signature` 或 `invalid agent request signature`：检查系统时间、`agent.key`、`agent_token`、请求路径前缀和代理版本；
- `agent public key mismatch`：设备换了密钥或复制了其他设备的 `agent.key`。确认旧授权停用后重置云端设备密钥并重新握手；
- 不要通过复制 `agent.key` 到多个设备来解决签名问题。

### 10.7 Clash/mihomo 启动失败

1. 查看设备页的代理状态、`last_error` 和 `clash.log`；
2. 确认 `mihomo.exe` 与 `wintun.dll` 位于 `C:\ProgramData\DJI4SIM\proxy`；
3. 确认配置中的 `allow-lan` 为 `false`、`external-controller` 为环回地址；
4. 若 TUN 启动失败，确认进程有 SYSTEM/管理员权限，并确认 Wintun 驱动已安装；
5. 启动 TUN 后云端掉线时，检查代理配置是否把云端域名/IP也分流到不可用节点。

### 10.8 Wi-Fi/AP 不可用

当前硬件的模块命令和 Windows 主机网卡探测均不支持 AP。若更换硬件后仍失败，运行设备页的“探测 Wi-Fi”，并查看 `/api/wifi/status` 的宿主适配器、`WlanSvc` 状态与原始 `netsh` 输出。旧版 `hostednetwork` 在部分 Windows 11 驱动上不可用，应改用独立 AP/OpenWrt。

## 11. 备份与恢复

重要文件：

- Windows：`agent.json`、`agent.key`、`license-public.key`、`proxy/config.yaml`（如启用）、`README` 与 `docs/`；
- VPS：`server.json`、`state.json`、`license-public.key`、`bootstrap.json`（如有）、nginx 站点配置。

建议至少保留一份离线备份，权限限制为管理员/SYSTEM 或 root。`bootstrap.json` 含初始口令和代理 token，确认不再需要后删除；已有 `bootstrap.json` 备份也要保护。

恢复后必须确认：

- nginx 语法：`nginx -t`；
- 服务 systemd active；
- 管理端登录；
- 设备在线/已授权；
- 本机 `/api/license` authorized。

## 12. 升级步骤

### 12.1 Windows 主程序

```powershell
& 'C:\Program Files\DJI4SIM\dji4sim.cmd' stop
Copy-Item .\dist\dji4sim.exe 'C:\Program Files\DJI4SIM\bin\dji4sim.exe' -Force
& 'C:\Program Files\DJI4SIM\dji4sim.cmd' start
Start-Sleep 8
Invoke-RestMethod 'http://127.0.0.1:7575/api/license'
```

### 12.2 VPS 服务端

```bash
sudo systemctl stop dji4sim-cloud
sudo install -m 0755 /tmp/dji4sim-cloud /usr/local/bin/dji4sim-cloud
sudo systemctl start dji4sim-cloud
curl -fsS http://127.0.0.1:8090/api/health
sudo journalctl -u dji4sim-cloud -n 50 --no-pager
```

不要覆盖 `/etc/dji4sim-cloud/server.json`、`/var/lib/dji4sim-cloud/state.json` 或公钥文件；否则会丢失授权和代理 token。

升级到 0.4.0 时，服务端与设备代理必须一起升级；0.4.0 新增的全自动接管命令需要 0.4.0 代理。设备端不要删除 `agent.key`；如果必须先升级服务端，可临时设置 `allow_legacy_agent: true`，所有代理升级后再关闭。升级前备份 `agent.key`，因为它不可从云端恢复。全自动接管状态保存在 `auto-takeover.json`（默认与 `license_file` 同目录），升级时一并保留。

### 12.3 设备代理

Windows 端由 `DJI4SIMAgent` 计划任务运行。替换 `dji4sim-agent.exe` 后重启任务即可；启动会清空本地 `license.json` 并重新握手。代理配置需保留 `agent_token`、`server_url`、`license_file`、`agent_key_file`（或同目录 `agent.key`）和日志路径。重启后检查代理日志中的签名握手和云端设备页的“设备签名”状态。

## 13. 安全与已知限制

- 云端管理口令至少使用 12 位随机字符；控制台在公网时不要使用短口令。
- VPS 只让 nginx 暴露 HTTPS，`127.0.0.1:8090` 不对公网开放；部署后可运行 `deploy/linux/harden-firewall.sh`。
- 本机默认强制环回监听；只有显式 `-allow-lan` 才会监听非环回地址。可运行 `deploy/windows/Harden-Windows-Firewall.ps1` 阻止本地服务端口入站。
- 当前主机的 Windows Defender Firewall 服务（`MpsSvc`）处于禁用状态，因此防火墙脚本未实际写入规则；启用前必须确认 SSH/RDP/远控端口，必要时使用 `-EnableFirewall`。
- 当前 0.4.0 继续要求每设备 Ed25519 签名握手/请求，并启用防重放；`agent.key` 按机密文件保护。
- 全自动接管开启时会自动切换 `usbnet=1` 并保持 TUN 代理；关闭接管不会自动切回模式或停止代理。开启期间手动切非 1 模式或停止 TUN 代理会被 409 拒绝，避免冲突。
- 新生成的 `server.json` 默认 `secure_cookies: true`；HTTPS 反向代理不可省略。
- 授权是主机/应用层门禁，本机管理员、AT 直接访问、刷机可以绕过；不是基带数据面不可绕过锁定。
- 已实际探测：模块不支持 `AT+QWIFICFG`，主机没有无线网卡，`hostednetwork` 启动失败；WiFi AP 在当前硬件不可用。
- Clash 代理依赖外部核心/配置/TUN 驱动；启动 TUN 可能断开云端连接，需在受控窗口验证。
- 当前 eSIM 硬件未检测到；见第 9 节。
- 当前模块音频出口被裁剪；电话功能只有呼叫控制，见第 6 节。
- 真实 AC 断电重启和 BIOS 的 `Restore on AC Power Loss` 仍需要现场验证。
