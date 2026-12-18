# DJI4SIM 开发手册

本手册描述当前仓库的代码结构、运行接口和扩展方式。项目 Windows 适配、云端与授权部分由 **云桥信息技术工作室** 开发。版权和许可见根目录 `COPYRIGHT`、`LICENSE` 与 `THIRD_PARTY_NOTICES.md`。

> 平台支持：Windows 支持本机控制端、云端服务端和设备代理；Linux x86_64 支持云端服务端和设备代理（systemd）；macOS Apple Silicon 提供原生本机客户端。详见 [PLATFORMS.md](../PLATFORMS.md)。

## 1. 组件和目录

```text
cmd/dji4sim/         Windows/macOS 主服务
  main.go                   启动、HTTP 路由、状态、短信、AT
  calls.go                  呼叫控制（CPAS/CLCC/ATD/ATA/ATH）
  license_gate.go           本地授权验签和 API 门禁
  local_guard.go            环回监听、Origin/Fetch-Site 和本地安全策略
  deviceinfo.go             设备信息、Clash/Wi-Fi API 与适配
  usbat_*.go                USB AT / eSIM / 平台适配
  web/                      本地控制台 HTML/CSS/JS

cmd/dji4sim-cloud/         云端服务端管理 CLI（Windows/Linux）
cmd/dji4sim-agent/         设备端代理（Windows/Linux）

internal/modem/             AT / QMI / MBIM 模块抽象
  manager.go                设备状态、调度、短信发送
  commands.go               AT 查询命令
  at_parse.go               状态解析（含 AT+CNUM）
  calls 相关解析目前放在主服务 calls.go

internal/esim/              eUICC/eSIM 管理、LPA client、AID 扫描
internal/cloud/             HTTP 服务端、代理、协议、存储、授权管理
internal/netproxy/          mihomo/Clash 进程、配置校验与状态
internal/hostwifi/          主机 Wi-Fi 探测与 Windows AP 尝试
internal/license/           Ed25519 token、Claims、密钥工具
internal/simaid/            SIM 应用 AID 解析
pkg/smscodec/               短信 PDU 编解码（发送地址类型修复在此）
third_party/                上游依赖源码
docs/                       维护、开发、云端、固件评估
deploy/                      全新部署、防火墙和 Clash 模板
scripts/                     构建与 mihomo 安装脚本
```

主服务统一使用 `cmd/dji4sim` 入口，Windows 与 macOS 共用这个包；模块路径现为 `dji4sim`。

## 2. 构建与测试

```powershell
$env:Path = "C:\path\to\go\bin;$env:Path"
Set-Location C:\path\to\DJI4SIM
$env:GOPROXY = "https://goproxy.cn,direct"
$env:GOTOOLCHAIN = "local"

gofmt -w cmd internal pkg
go test ./...

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -trimpath -ldflags="-s -w" -o ..\dist\dji4sim.exe .\cmd\dji4sim
go build -trimpath -ldflags="-s -w" -o ..\dist\dji4sim-cloud.exe .\cmd\dji4sim-cloud
go build -trimpath -ldflags="-s -w" -o ..\dist\dji4sim-agent.exe .\cmd\dji4sim-agent

$env:GOOS = "linux"
go build -trimpath -ldflags="-s -w" -o ..\dist\dji4sim-cloud-linux-amd64 .\cmd\dji4sim-cloud
go build -trimpath -ldflags="-s -w" -o ..\dist\dji4sim-agent-linux-amd64 .\cmd\dji4sim-agent
```

前端 JS 至少做语法检查：

```powershell
node --check cmd\dji4sim\web\app.js
node --check internal\cloud\web\app.js
```

## 3. 本机 API（主服务）

默认监听 `127.0.0.1:7575`，未授权时允许的接口见 `license_gate.go`。

| 接口 | 说明 |
| --- | --- |
| `GET /api/health` | 主服务健康、串口、eSIM manager 可用性 |
| `GET /api/status` | 模块完整状态；含 `phone_number` |
| `GET /api/license` | 本地授权状态 |
| `GET/POST /api/sms*` | 短信收发和模块存储 |
| `GET /api/calls` | 当前通话快照 |
| `POST /api/calls/dial` | `{"number":"..."}` 语音拨号 |
| `POST /api/calls/answer` | 接听当前来电 |
| `POST /api/calls/hangup` | 挂断当前语音通话 |
| `POST /api/at` | 直接 AT 调试 |
| `GET/POST /api/esim*` | eUICC Profile 下载、切换、改名、删除 |

### 3.1 设备状态和号码

- `internal/modem.DeviceStatus` 新增 `PhoneNumber`，JSON 字段 `phone_number`。
- Windows USB AT 路径的 `app.cachedPhoneNumber()` 调用 `AT+CNUM`，用 `modem.ParseCNUMResponse` 解析并缓存 60 秒。
- `app.status()` 在 USB AT 和 manager 两条路径都会填 `PhoneNumber`。
- 云端 agent 的 `/api/status` 遥测自动包含它；服务端 `telemetryShape.Status.PhoneNumber` → `telemetrySummary.PhoneNumber` → `deviceSummary`/`deviceDetail` → 控制台显示。

### 3.2 呼叫控制设计

主服务实现见 `cmd/dji4sim/calls.go`：

1. `GET /api/calls` 依次执行 `AT+CPAS` 和 `AT+CLCC`。
2. `parseCPASResponse` 解析 `<phone activity status>`。
3. `parseCLCCResponse` 解析 `+CLCC`；主服务仅保留 `mode=="voice"` 的条目，避免把模块上报的非语音/残留条目显示成电话。
4. `deriveCallState` 从 CLCC 的来电/等待、拨号/振铃、active/held 推导整体状态；无条目时用 CPAS。
5. `ATD<number>;`、`ATA`、`ATH` 分别对应拨号、接听、挂断；通过 `runATCommand` 共用 USB AT 与 manager 两种底层路径。
6. `callMu` 串行化动作；`dialCall` 校验号码只允许数字和可选前导 `+`。
7. 本地 UI 在授权通过后全局轮询 `/api/calls`（4 秒），顶部来电横幅和“电话”页共享状态；未授权时接口被 license middleware 拦截。

可测试项：

```powershell
Invoke-RestMethod http://127.0.0.1:7575/api/calls
Invoke-RestMethod -Method Post http://127.0.0.1:7575/api/calls/dial -ContentType application/json -Body '{"number":"abc"}'
```

`calls_test.go` 覆盖号码校验、CPAS/CLCC 解析和状态推导。真实拨号的音频能力不在本模块控制内，见第 7 节。

### 3.3 SMS 发送地址类型修复

`pkg/smscodec/pdu.go` 中 `BuildSubmitTPDUsWithOptions` 过去对所有非短号码保留库默认的 `TonInternational (0x91)`。现在规则是：

- `to` 以 `+` 开头：保持国际格式；
- 其他号码：目标地址类型改为 `TonUnknown (0x81)`，NPI 使用 ISDN。

回归测试在 `pkg/smscodec/pdu_encoding_test.go` 的 `TestBuildSubmitTPDUAddressTypes`。短信仍通过 PDU 模式发送；中文消息强制 UCS2。自发自收测试已验证到模块收件箱和 `/api/sms`。

### 3.4 本地 UI

本地页面是 `cmd/dji4sim/web/` 下静态文件，通过 `go:embed` 编入主程序。新增：

- 顶部状态栏“本机号码”；
- “电话”页和全局来电横幅；
- `loadCalls`、`setCallPolling`、`dialCall`、`answerCall`、`hangupCall`；
- 授权门禁会禁用电话页按钮和电话 tab。

如果要在其他页面显示通话状态，可直接调用 `/api/calls`；不要在未授权时调用，license middleware 会返回 403。

### 3.5 eSIM

`internal/esim` 和主程序已支持：

- eUICC/eSTK AID 扫描；
- Profile 查看、下载、启用、改名、删除、切换；
- 下载任务和通知。

当前硬件验证结果：`/api/esim` 返回“未发现任何 eUICC”，`AT+QDSIM?` 为 0，当前插入的是普通 SIM。因此 eSIM 相关界面会在没有 eUICC 时显示错误，这是预期行为。要验证下载/切换，需要插入兼容 eUICC 卡或换硬件。不要在开发中伪造 eUICC 响应。

### 3.6 设备信息、Clash 和 Wi-Fi

本机新增以下需要有效授权的接口：

| 接口 | 作用 |
| --- | --- |
| `GET /api/device-info` | 主机信息、网络接口、模块摘要、Clash 和 Wi-Fi 状态 |
| `GET /api/auto-takeover` | 全自动接管状态、阶段、步骤和最近错误 |
| `POST /api/auto-takeover` | `{"enabled": bool}` 开启/关闭全自动接管；持久化到 `auto-takeover.json` |
| `GET /api/proxy/status` | mihomo/Clash 进程与配置状态 |
| `POST /api/proxy/on` | 启动 mihomo |
| `POST /api/proxy/off` | 停止 mihomo |
| `POST /api/proxy/config` | 上传/替换 YAML 配置（JSON 原文或 multipart `file`） |
| `GET /api/wifi/status` | 主机 Wi-Fi/AP 状态与最近一次模块探测缓存 |
| `POST /api/wifi/probe` | 重新执行模块 Wi-Fi AT 探测和主机探测 |
| `POST /api/wifi/ap` | 尝试创建 Windows hosted network |

- `internal/netproxy` 只从 `DJI4SIM_PROXY_DIR`（默认 `ProgramData\DJI4SIM\proxy`）、核心目录、`bin/` 或 PATH 查找 `mihomo`/`clash`；不扫描任意程序目录；
- 配置中的 `allow-lan: true` 和非环回 `external-controller` 会被拒绝；
- TUN 是否接管流量取决于 YAML 的 `tun.enable`；管理器不会伪造 TUN 状态；
- 全自动接管每 20 秒检查一次；开启时若 `usbnet != 1` 会写 `AT+QCFG="usbnet",1`，等待 USB 重新枚举，再在 TUN 配置可用时启动代理；
- 全自动接管开启时 `/api/network/usbnet` 非 1 模式和 TUN `proxy/off` 返回 409，避免手动操作与自动状态互相覆盖；
- `internal/hostwifi` 在 Windows 上调用 `netsh wlan` 和 `sc`，在 macOS 上只报告不支持 AP；旧 `hostednetwork` 在部分 Windows 11 驱动上不可用；
- 本机 `serve` 默认拒绝非环回监听，除非显式 `-allow-lan`；同时校验 Host、Origin、`Sec-Fetch-Site`。

本机字段在 `cmd/dji4sim/deviceinfo.go`；代理通过 `/api/device-info` 把状态写入遥测，云端详情页的“设备信息”卡片读取 `telemetry.device_info`。全自动接管状态同时在 `device-info.auto_takeover` 和云端“快捷接管”区域显示；实现位于 `cmd/dji4sim/autotakeover.go`。

前端约定：

- 本机“设备”页用 `role="switch"` 的 `#takeover-toggle`、`#proxy-toggle`，状态标签为 `#takeover-state`、`#proxy-state`；轮询 `/api/device-info`、`/api/status` 和 `/api/auto-takeover`；
- 云端快捷开关为 `#takeover-toggle`、`#proxy-toggle`，渲染逻辑在 `renderQuickControls()`；多设备切换时清空待执行提示；
- 云端动作按钮按类型附带 `ACTION_ICONS`，`renderActions()` 使用签名缓存避免 3 秒轮询时重建按钮；
- 前端切换使用 50/48px iOS 开关、`aria-checked`、`aria-busy` 和 `prefers-reduced-motion` 降级。

## 4. 云端协议

### 4.1 云服务和代理

- 服务端监听地址/数据目录/私钥在 `server.json`。
- Agent 配置 `agent.json`：`server_url`（支持 HTTPS 路径前缀）、`agent_token`、`device_id`、`device_name`、`local_base_url`、`poll_interval_seconds`、`telemetry_interval_seconds`、`request_timeout_seconds`、`license_file`、`agent_key_file`、`license_recheck_seconds`、`log_file`。
- 代理启动生成/加载 `agent.key`，读本机 IMEI 后 POST `/api/agent/handshake`，附带公钥、时间戳、nonce 和 Ed25519 签名；服务端按设备码检查 `licenses`、验证签名并绑定公钥，成功后签发 Ed25519 授权 token。
- 代理每 5 秒 `/api/agent/poll`、每 30 秒遥测、每 30 秒握手复检；轮询和结果请求带签名头。
- 服务端按自动生成的登录/CSRF 会话保护管理接口；设备授权表可增删改。

### 4.1.1 签名请求

- 握手签名：`dji4sim-agent-handshake-v1` + `device_id`、规范化设备码、公钥、Unix 秒时间戳、32 位小写十六进制 nonce；
- 请求签名：`dji4sim-agent-request-v1` + 方法、路径、时间戳、nonce、请求体 SHA-256；
- 服务端接受时间戳偏差 ±5 分钟，nonce 缓存 10 分钟；
- 公钥绑定后，设备密钥不匹配或未签名请求会被拒绝；
- `allow_legacy_agent` 默认 false；即使用 true，也只能让尚未绑定公钥的设备使用旧认证；
- 反向代理会去掉 `server_url` 路径前缀，代理签名只签转发后的 `/api/...` 路径（`Agent.endpointPath`）。

### 4.2 遥测摘要

`internal/cloud/server.go` 的 `summarizeTelemetry` 把 agent 遥测映射到 `telemetrySummary`。本次新增：

```go
telemetryShape.Status.PhoneNumber string
telemetrySummary.PhoneNumber
deviceSummary.PhoneNumber
deviceDetail.PhoneNumber
```

控制台设备列表和详情使用 `phone_number` 显示“本机号码”。Agent 不需要另外发送字段，因为 `/api/status` 已包含它。

`collectTelemetry` 还会读取 `/api/device-info` 并写入 `telemetry.device_info`；云端设备详情直接读取该对象，不在服务端保存额外结构。设备签名绑定状态来自 `deviceDetail.agent_key_bound` / `agent_key_fingerprint`，不来自遥测。

### 4.3 远程命令白名单

`internal/cloud/protocol.go` 的 `ValidateCommand` 和服务端 `handleDeviceCommand` 都会校验命令类型/参数；agent 也会再次校验。当前白名单：`auto_mode`、`sms_mode`、`usbnet`、`reboot_module`、`refresh_sms`、`clear_module_sms`、`network_check`、`at`、`sms_send`、`call_status`、`call_dial`、`call_answer`、`call_hangup`、`esim_list`、`esim_download`、`esim_delete`、`esim_switch`、`esim_rename`、`proxy_status`、`proxy_on`、`proxy_off`、`wifi_probe`、`auto_takeover_on`、`auto_takeover_off`、`auto_takeover_status`。新增命令时三处都要改，并补测试。

电话/eSIM 远程命令由设备代理调用本机接口执行。eSIM 下载最长可能持续约 5 分钟，代理为 `esim_download` 提供 6 分钟命令超时，`esim_switch` 提供 3 分钟，`esim_list`/`esim_delete`/`esim_rename` 提供 2 分钟；执行期间代理停止云端轮询，这是当前已知限制。代理的本地请求使用单独的 `localClient`，避免云端请求的 30 秒超时提前取消 eSIM 长任务。

## 5. Windows 进程与守护

- `DJI4SIM` 计划任务 → `dji4sim.ps1` 守护 → `dji4sim.exe`。
- `DJI4SIMAgent` 计划任务 → `dji4sim-agent.exe -config agent.json`。
- `dji4sim.ps1` 负责错误页、日志、端口/进程检测；改动进程参数时要同步检查它。

## 6. 测试和发布

推荐验证矩阵：

1. `go test ./...`；
2. `node --check` 两个前端；
3. 构建 Windows/Linux 二进制；
4. 在 Windows 上检查 `/api/status`（phone_number）、`/api/calls`（idle）、短信自收发；
5. 重启 `DJI4SIMAgent`，确认启动签名握手成功、设备公钥已绑定且 VPS 显示 online/authorized；
6. 云端 UI 用 headless Edge 登录，检查设备列表/详情、设备信息、快捷接管开关、图标化操作按钮和授权面板；
7. 检查本机 `/api/device-info`、`/api/auto-takeover`、`/api/proxy/status`、`/api/wifi/status`，以及代理开关和接管开关的失败/冲突路径；
8. 在隔离主机上用真实订阅验证 Clash TUN 外部节点和云端连通性（TUN auto-route + DIRECT 已实测）；在模块支持 `AT+QWIFICFG` 或宿主有 Wi-Fi 网卡的硬件上验证 AP；
9. 更新 `dist/deploy`、`DJI4SIM-public-source.zip`、`DJI4SIM-Cloud-VPS-public.zip`、`DJI4SIM-Windows-public.zip`。
10. 在 GitHub Release 中明确列出**服务端版本、设备代理版本、客户端版本和云端协议版本**，并分别上传服务端包和客户端包。

发布前不要带上 `bootstrap.json`、`server.json`、`agent.json`、`agent.key`、`state.json`、Clash 配置/订阅或真实 `license_private_key`。

## 7. 语音和 eSIM 的后续开发边界

### 7.1 语音

本机已实现的呼叫控制使用标准 27.007 AT 命令。当前 QDC507 的 USB 组合没有 UAC 音频接口，固件 AT+QPCMV 写命令被裁剪；仅靠 `AT+QCFG="usbcfg"` 不能可靠恢复语音。公开研究显示还有一条需要 ADB root、匹配内核驱动和 PCM 路由 helper 的路线（参考 [DJOneHubNative 模块研究](https://github.com/cr-zhichen/DJOneHubNative/blob/main/docs/MODULE_RESEARCH.md)）。该路线涉及模块重启、ADB 授权、内核模块加载和 Windows UAC/音频桥，属于独立的语音运行时项目，不应与呼叫控制代码混在一起。

在实现前需要：

- 准备真实测试号码和可接受测试接听的电话；
- 确认可接受模块重启和 ADB 授权风险；
- 明确当前 SIM 的 VoLTE/IMS/CS 能力；
- 单独设计音频路由和恢复/回滚。

### 7.2 eSIM

eUICC/eSIM 能力取决于 SIM 卡槽中的 eUICC，而不是主程序是否支持下载。当前普通 SIM 不能下载 Profile。云端 eSIM 命令和 UI 已经实现，但下载是同步长任务，期间代理停止轮询；真实 eUICC 验收、异步进度、失败回滚和通知仍需后续验证。

### 7.3 Clash/源头代理

`internal/netproxy` 管理外部 mihomo 进程。当前设计只接受安全配置（`allow-lan: false`、环回 controller），并由 YAML 的 `tun.enable` 决定是否接管主机网络栈。后续需要：

- 在隔离主机上用真实订阅验证外部节点分流、DNS、IPv6 和 Windows 11 驱动兼容性（TUN auto-route + DIRECT 已实测）；
- 继续增加代理组/节点切换时，必须继续保护 controller secret 与订阅凭据（订阅 URL 已保存在本机 `subscription.json`，不会进入设备遥测）；
- 远程开启代理应有失败回滚，避免把云端管理连接切到不可用节点。

### 7.4 Wi-Fi / AP

模块当前固件不支持 `AT+QWIFICFG`，主机没有无线网卡；AP 路径无法在当前硬件验证。代码保留模块 AT 探测与 Windows hostednetwork 尝试。若要继续，针对带 FC20/FC21 或其他 WLAN 硬件的模块实现 `AT+QWIFICFG="workmode",0`、SSID、channel、auth 等命令，并在独立硬件上验证 DHCP/AP 路由和 Windows ICS。不要在当前 QDC507 上反复尝试或刷不明固件。

## 8. 相关文档

- `docs/CLOUD.md`：云端部署、HTTPS、代理配置、授权和接口。
- `docs/MAINTENANCE.md`：日常巡检、故障定位、启停、备份和发布。
- `docs/FIRMWARE-ASSESSMENT.md`：QDC507 固件/音频/WiFi 可行性。
- `docs/USAGE.md`：设备信息、Clash、Wi-Fi、签名握手和云端操作。
- `deploy/clash/README.md`：Clash/mihomo 安装与配置。
- `SECURITY.md`：握手签名、密钥、防火墙和代理安全边界。
- `docs/KNOWN-ISSUES.md`：当前已知缺陷和验证状态。
- `README-Windows.md`：Windows 部署与使用。
