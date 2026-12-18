# DJI4SIM

**面向大疆第一代 4G 模块的跨平台管理与云端授权系统**

| 项目 | 内容 |
| --- | --- |
| 维护者 | 云桥信息技术工作室 |
| 支持平台 | Windows 10/11 x64、Linux x86_64、macOS Apple Silicon |
| 服务端版本 | 1.1.0（Cloud 服务端） |
| 设备代理版本 | 1.1.0（Agent） |
| 客户端版本 | 1.1.0（本机控制端） |
| 云端协议版本 | 1.1.0（设备签名身份 + 全自动接管命令 + 多设备切换 + Clash 订阅） |
| 许可证 | PolyForm Noncommercial License 1.0.0 |
| 项目状态 | 开发中；生产部署前请阅读 [已知问题与缺陷](docs/KNOWN-ISSUES.md) |

> [!IMPORTANT]
> DJI4SIM 是非官方第三方项目，与 DJI、Quectel、运营商及 eSIM 卡片厂商不存在隶属、授权或合作关系。

## 1. 项目概述

DJI4SIM 通过模块现有的 USB 接口和 AT 命令完成设备管理，不修改模块固件。项目包含以下组件：

- **本机控制端**：运行在 Windows 或 macOS 主机上，提供短信、电话呼叫控制、eSIM Profile 管理、网络诊断、流量统计、设备信息、全自动接管开关、Clash 源头代理开关、Clash 订阅自动更新、Wi-Fi 能力探测和 Web 控制台。
- **云端服务端**：运行在 Windows 或 Linux 主机上，提供管理员登录、设备遥测、设备授权、设备签名密钥绑定、电话/eSIM/短信/AT/代理/全自动接管远程命令队列和 Web 控制台。
- **设备代理**：运行在 Windows 或 Linux 设备上，主动轮询云端命令、上报遥测，并在本机授权通过后调用 DJI4SIM 本机接口。

本仓库不包含任何真实部署配置、真实设备标识、电话号码、私钥、token 或生产域名。部署模板统一使用 `example.com`、示例设备码和占位值。

## 2. 平台支持

Windows 和 Linux 都是正式支持平台。各平台支持范围如下：

| 组件 | Windows 10/11 x64 | Linux x86_64 | macOS Apple Silicon |
| --- | --- | --- | --- |
| 本机控制端 | 支持 | 暂不提供本机 USB/AT 控制端 | 支持 |
| 云端服务端 | 支持 | 支持（systemd + nginx/Caddy） | — |
| 设备代理 | 支持 | 支持（systemd） | — |

- Windows 可同时运行本机控制端、云端服务端和设备代理。
- Linux 是云端服务端和设备代理的正式运行平台，推荐用于 VPS；发布包提供 `dji4sim-cloud-linux-amd64` 和 `dji4sim-agent-linux-amd64`。
- 本机 USB/AT 控制端由 Windows 和 macOS 客户端提供。Linux 不提供本机 USB 电话、eSIM 和短信控制端。
- macOS 预编译客户端面向 Apple Silicon；Intel Mac 版本尚未发布。
- 完整矩阵和构建命令见 [PLATFORMS.md](PLATFORMS.md)。

## 3. 仓库组成

| 路径 | 说明 |
| --- | --- |
| `cmd/dji4sim/` | Windows/macOS 本机控制端、HTTP API、内置 Web 页面 |
| `cmd/dji4sim-cloud/` | Windows/Linux 云端服务端命令行程序 |
| `cmd/dji4sim-agent/` | Windows/Linux 设备代理 |
| `internal/cloud/` | 云端协议、认证、授权、存储、代理逻辑 |
| `internal/netproxy/` | mihomo/Clash 进程管理与安全配置校验 |
| `internal/hostwifi/` | 主机 Wi-Fi 能力探测与 Windows AP 尝试 |
| `internal/modem/` | AT/QMI/MBIM 模块抽象与状态解析 |
| `internal/esim/` | eUICC/eSIM Profile 管理 |
| `internal/license/` | Ed25519 设备授权 token |
| `deploy/` | 全新 Windows/Linux 部署模板 |
| `docs/` | 使用、云端、维护、开发与问题文档 |
| `third_party/` | 当前构建使用的第三方源码及原始许可证 |

完整目录说明见 [SOURCE_STRUCTURE.md](SOURCE_STRUCTURE.md)。

## 4. 功能概览

| 功能 | 状态 | 说明 |
| --- | --- | --- |
| 模块识别与状态 | 已实现 | 识别模块、SIM、运营商、信号、注册状态和 USB 工作模式 |
| 短信 | 已实现 | 接收、发送、自动轮询、验证码提取、旧短信清理 |
| 电话呼叫控制 | 部分实现 | 支持拨号、接听、挂断、通话状态查询；当前参考硬件没有双向语音音频 |
| eSIM Profile | 条件支持 | 支持读取、下载、启用、改名和删除；需要兼容的实体 eUICC/eSIM 卡 |
| Windows 本机端 | 已实现 | 主机管理、Web 控制台、守护脚本和云端代理 |
| Linux 云端部署 | 已实现 | 云端服务端与设备代理，systemd/nginx/Caddy 部署方式 |
| 4G USB 上网 | 已实现 | Windows/macOS 主机上的 USB 网卡模式切换、出口检测和流量统计 |
| 网络诊断 | 已实现 | USB 网卡、默认路由、代理连通性、实时速率和会话流量 |
| AT 调试 | 已实现 | 本机页面和云端远程命令中的受控 AT 执行 |
| 设备状态与设备信息 | 已实现 | 主机名、系统、CPU/运行时长、模块信息、主机网络接口、代理与 Wi-Fi 状态 |
| Clash 源头代理 | 条件支持 | 托管外部 mihomo/Clash 核心，支持 TUN 配置、Clash 订阅自动下载/定时更新和本地/云端开关；macOS 发行包已内置 mihomo v1.19.35 核心，用户只需提供 YAML 配置或订阅 URL |
| 全自动接管模式 | 已实现 | 持久化开关；自动切 usbnet=1、保持短信自动轮询，并在配置可用时保持 TUN 代理运行；带状态步骤与冲突保护 |
| Wi-Fi / AP | 探测支持 | 模块 Wi-Fi AT 探测与 Windows 主机 Wi-Fi/AP 尝试；当前硬件不支持 AP |
| 云端管理 | 已实现 | 设备列表、遥测、设备授权、设备信息、短信、AT、网络、代理命令和远程电话/eSIM 操作 |
| 设备签名握手 | 已实现 | 每设备 Ed25519 密钥、签名请求、时间戳/nonce 防重放；旧代理兼容开关默认关闭 |
| 本地授权门禁 | 已实现 | 设备码授权、短期 token、未授权时限制本机管理功能 |

详细使用步骤见 [docs/USAGE.md](docs/USAGE.md)。

## 5. 系统架构

```text
Windows / macOS 主机
  ├─ DJI4SIM 本机控制端（127.0.0.1:7575）
  │     ├─ 本机 Web 控制台
  │     ├─ USB AT / ECM 接口
  │     ├─ 短信 / 电话 / eSIM / 网络诊断
  │     ├─ 设备信息 / 全自动接管 / Wi-Fi 探测
  │     └─ 可选 Clash/mihomo（TUN 源头代理）
  └─ DJI4SIM Agent ── 出站 HTTPS 轮询 ──> DJI4SIM Cloud（Linux / Windows）
                                               ├─ 设备列表与遥测
                                               ├─ 设备授权
                                               ├─ 远程命令队列
                                               └─ 管理员 Web 控制台
```

设备代理主动向云端发起连接，不需要为 4G 或内网设备配置入站端口映射。

## 6. 安装与启动

### 6.1 Windows

使用干净的 Windows 发布包或按源码构建：

- 运行文件：`dji4sim.exe`、`dji4sim-cloud.exe`、`dji4sim-agent.exe`。
- 安装目录：推荐 `C:\Program Files\DJI4SIM`；数据目录为 `C:\ProgramData\DJI4SIM`。
- 启动方式：使用 `dji4sim.cmd`、`dji4sim-cloud.cmd` 管理脚本；脚本支持 `install-autostart`、`start`、`stop`、`status`、`logs`。
- 本机页面：<http://127.0.0.1:7575>。
- 安全加固：运行 `deploy\windows\Harden-Windows-Firewall.ps1`，阻止 7575/8090/7890/9090/1053 的入站访问。如果 `MpsSvc` 被禁用，先确认远程管理端口，再使用 `-EnableFirewall`。
- Clash 核心：以管理员运行 `scripts\install-clash-windows.ps1`，脚本会下载并校验 mihomo 与 Wintun；配置示例见 [deploy/clash](deploy/clash/README.md)。

本机页面默认只允许环回访问。只有显式传入 `-allow-lan` 才能监听非环回地址，且该模式不应在不可信网络中启用。

完整步骤见 [README-Windows.md](README-Windows.md)。

### 6.2 Linux 云端服务端与设备代理

建议在新部署中使用独立子域名和 HTTPS：

```text
https://dji4sim.example.com
```

首次部署必须运行 `dji4sim-cloud init` 生成新的管理员口令、agent token 和 Ed25519 授权密钥：

```bash
dji4sim-cloud init \
  -config /etc/dji4sim-cloud/server.json \
  -listen 127.0.0.1:8090 \
  -data-dir /var/lib/dji4sim-cloud
```

systemd、nginx/Caddy、agent 配置和初始化顺序见 [deploy/README.md](deploy/README.md)；服务端接口、授权与 HTTPS 细节见 [docs/CLOUD.md](docs/CLOUD.md)。

新生成的服务器配置默认启用 `secure_cookies` 并要求设备 Ed25519 签名握手（`allow_legacy_agent: false`）。设备端会在 `license_file` 同目录生成 `agent.key`，该文件是签名私钥，必须按机密文件保护。

### 6.3 macOS

macOS 原生客户端的安装、首次启动和使用说明见 [MACOS-USAGE.md](MACOS-USAGE.md)；构建与发行说明见 [MACOS.md](MACOS.md)。

## 7. 使用说明摘要

### 7.1 本机控制台

启动后打开 <http://127.0.0.1:7575>。页面默认显示“短信”，顶部彩色图标导航包含“短信”“电话”“eSIM/卡片”“网络”“设备”“AT 调试”。“设备”页顶部提供全自动接管与 Clash 源头代理两个 iOS 风格开关，开关会显示“已关闭 / 接管中 / 已接管 / 部分接管 / 异常”等明确状态。

- **电话**：查看通话状态、拨号、接听和挂断。
- **eSIM/卡片**：在“添加 / 下载 eSIM Profile”中填写 SM-DP+ 信息；读取到 eUICC 后，在“已安装的 Profile”中启用、改名或删除。
- **设备**：查看主机、模块、网络接口、Clash、Wi-Fi 和全自动接管状态；全自动接管开启时会锁定手动 USB 模式切换，避免自动化与手动操作冲突。
- **eSIM 条件**：必须插入兼容的实体 eUICC/eSIM 卡。普通实体 SIM 不显示 Profile 列表，也不会出现删除项。当前 UI 在检测不到 eUICC 时会隐藏添加面板。
- **网络**：切换 USB 网卡模式、检查默认出口和代理连通性、查看实时速率与会话流量。
- **设备**：查看主机名、系统、CPU/运行时长、模块 IMEI/固件/ICCID/信号、主机网络接口、代理运行状态和 Wi-Fi 能力。可上传 Clash YAML、开关代理，并尝试开启客户端 Wi-Fi 热点。
- **AT 调试**：直接发送 AT 指令。AT 指令可能改变网络注册、短信存储或 USB 模式，不了解作用时不要执行。

### 7.2 云端控制台

云端控制台提供设备授权、在线状态、遥测、设备信息、短信、AT、网络、代理、电话呼叫控制和 eSIM Profile 操作。设备代理需要配置 `server_url`、`agent_token`、`agent_key_file` 和本地 API 地址；设备先在“设备授权”中启用，签名握手成功后本机功能才会解锁。

- **电话**：输入被叫号码拨打，或执行接听、挂断和读取通话状态。
- **eSIM**：读取 Profile 列表、填写 SM-DP+ 激活信息添加 Profile、删除指定 ICCID 的 Profile。
- **设备信息**：显示主机/操作系统、代理、TUN、Wi-Fi、设备签名绑定状态和密钥指纹。
- **快捷接管**：顶部的两个 iOS 风格开关用于开启/关闭全自动接管和 Clash 源头代理；状态会自动刷新，下方显示接管步骤。
- **远程命令**：保留带图标的“自动模式”“短信模式”“读取 Clash 状态”“探测 Wi-Fi”等按钮；全自动接管开启时，“短信模式”会自动禁用。
- 云端通过设备代理调用本机接口，不直接访问 USB/APDU。电话音频和 eSIM 的硬件限制仍然存在。
- 云端远程电话/eSIM/代理/全自动接管/签名握手需要服务端和设备代理同时升级到 1.1.0 或更高版本。

> GitHub 仓库首页仅展示文档，不是程序界面；实际设备操作在云端控制台或本机控制台执行。

### 7.3 完整操作文档

- 跨平台操作步骤、接口前提、首次运行和故障处理：[docs/USAGE.md](docs/USAGE.md)
- 云端部署与授权：[docs/CLOUD.md](docs/CLOUD.md)
- 运维与故障排查：[docs/MAINTENANCE.md](docs/MAINTENANCE.md)
- 开发、接口与扩展：[docs/DEVELOPER.md](docs/DEVELOPER.md)

## 8. 已知问题、缺陷与限制

项目当前定位为开发中的预览版本。以下问题已经确认存在或属于明确的当前边界，详细说明和规避方式见 [docs/KNOWN-ISSUES.md](docs/KNOWN-ISSUES.md)：

- 电话仅提供呼叫控制，当前 QDC507 原厂固件无法输出可用双向语音；真实拨号和接听尚未完成硬件验证。
- 当前参考环境的 SIM 为普通实体 SIM，eSIM Profile 添加、启用和删除未在真实 eUICC 上完成验证。
- Linux 支持云端服务端和设备代理，不提供本机 USB/AT 控制端。
- 云端 eSIM 下载是同步长任务，下载期间代理暂时停止轮询，设备可能短暂显示离线。
- 旧版设备代理不支持签名握手；1.1.0 新增的 `auto_takeover_*` 命令需要 1.1.0 代理。默认配置会拒绝未签名代理，迁移期只能临时设置 `allow_legacy_agent: true`。
- 旧路径使用 301 重定向时，Go 客户端可能把 POST 转为 GET，导致代理收到 `405 Method Not Allowed`；应改用 308 或更新 `server_url`。
- 本机控制台无登录认证且只监听本机；设备授权门禁属于主机/应用层控制，具备管理员权限或直接 AT 访问的设备可以绕过。
- 当前云端实现使用本地 JSON 存储；虽然已增加每设备签名身份，仍缺少多租户、审计和数据库级隔离，不适合直接作为未经加固的公网多租户平台。
- macOS 预编译包仅支持 Apple Silicon；Intel 版本尚未发布。
- 已实际探测：QDC507 固件对 `AT+QWIFICFG*` 返回 ERROR，当前 Windows 主机没有无线网卡，`netsh wlan start hostednetwork` 失败；WiFi AP 在当前硬件上不可用。
- Clash 功能依赖配置和 TUN 驱动；Windows 由脚本安装核心，macOS 发行包内置 mihomo v1.19.35；mihomo v1.19.35 的 TUN auto-route 已用 DIRECT 规则验证网络接管，但真实代理订阅/外部节点分流尚未验证。
- 全自动接管的状态持久化、冲突保护和 demo/云端 UI 已验证；真实模块从 usbnet=0 切到 1 的完整枚举恢复和云端端到端切换仍待硬件验收。
- 项目尚未提供自动升级/OTA 机制。

## 9. 安全与隐私

- 本公开版不包含真实部署配置、设备标识、电话号码、私钥、token、生产域名、模板截图和日志。
- 本机 Web 页面默认只监听 `127.0.0.1:7575`，非环回监听必须显式 `-allow-lan`；页面同时校验 Host/Origin/Sec-Fetch-Site 并启用 CSP。
- 启用设备代理后，设备会把状态、SIM/号码相关信息、短信缓存、网络和流量遥测发送到指定云服务端，并接收白名单远程命令；必须在受保护的 HTTPS 环境中部署。
- 云端默认要求每设备 Ed25519 签名握手与请求签名；agent token 之外还需要设备私钥，签名带时间戳和 nonce 防重放。
- 不要把真实 IMEI、ICCID、EID、IMSI、手机号、验证码、管理员口令、agent token、`agent.key`、`auto-takeover.json`、Clash 配置/订阅或授权私钥提交到公开仓库。
- 新生成的服务端配置默认启用 `secure_cookies`；反向代理必须使用 HTTPS，并运行 `deploy/linux/harden-firewall.sh` 或等价规则。
- 安全与数据流说明见 [SECURITY.md](SECURITY.md)；许可证和版权见 [LICENSE](LICENSE)、[COPYRIGHT](COPYRIGHT)、[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 10. 开发与验证

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go test ./...
go build -trimpath -ldflags='-s -w' -o dist\dji4sim.exe .\cmd\dji4sim
go build -trimpath -ldflags='-s -w' -o dist\dji4sim-cloud.exe .\cmd\dji4sim-cloud
go build -trimpath -ldflags='-s -w' -o dist\dji4sim-agent.exe .\cmd\dji4sim-agent
```

Linux 服务端与代理构建、前端语法检查和发布流程见 [docs/DEVELOPER.md](docs/DEVELOPER.md)。当前验证范围包括 `go test ./...`、Windows/Linux 构建、本机设备信息/代理/Wi-Fi 接口冒烟测试、真实 mihomo v1.19.35 的非 TUN 与 TUN(auto-route + DIRECT)开关、云端正/负向签名握手与重放拒绝、headless Edge 对本机“设备”页和云端“快捷接管/动作图标/设备信息”的运行时检查；未验证范围包括真实语音通话、真实 eUICC Profile 操作、真实代理订阅/外部节点分流和当前硬件的 Wi-Fi AP。

## 11. 文档索引

- [PLATFORMS.md](PLATFORMS.md)：平台支持矩阵与构建命令
- [README-Windows.md](README-Windows.md)：Windows 本机端部署说明
- [MACOS-USAGE.md](MACOS-USAGE.md)：macOS 客户端详细使用说明
- [MACOS.md](MACOS.md)：macOS 构建与发行说明
- [docs/USAGE.md](docs/USAGE.md)：跨平台使用说明
- [docs/KNOWN-ISSUES.md](docs/KNOWN-ISSUES.md)：已知问题、缺陷、限制和验证状态
- [docs/CLOUD.md](docs/CLOUD.md)：云端服务端、代理、授权和 HTTPS 部署
- [docs/MAINTENANCE.md](docs/MAINTENANCE.md)：运维、备份、升级和故障排查
- [docs/DEVELOPER.md](docs/DEVELOPER.md)：源码结构、接口、测试和扩展
- [docs/FIRMWARE-ASSESSMENT.md](docs/FIRMWARE-ASSESSMENT.md)：QDC507 固件与 WiFi 可行性评估
- [deploy/clash/README.md](deploy/clash/README.md)：Clash/mihomo 源头代理安装与配置
- [deploy/README.md](deploy/README.md)：全新部署模板
- [deploy/windows/Harden-Windows-Firewall.ps1](deploy/windows/Harden-Windows-Firewall.ps1)：Windows 入站防火墙加固
- [deploy/linux/harden-firewall.sh](deploy/linux/harden-firewall.sh)：Linux UFW 防火墙加固
- [SECURITY.md](SECURITY.md)：签名握手、密钥、防火墙、代理和隐私边界

## 12. 版权与许可

DJI4SIM 基于上游 DJOneHub（其本身基于原 VoHive 项目）继续开发。上游代码的版权和许可证要求继续适用；DJI4SIM 新增和修改部分的版权归 **云桥信息技术工作室** 所有，并继续按同一许可证发布。

本项目继续遵循 [PolyForm Noncommercial License 1.0.0](LICENSE)，不是 MIT 许可证。第三方组件继续遵循各自许可证，详情见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) 和 [COPYRIGHT](COPYRIGHT)。

必须保留的声明：

```text
Required Notice: Copyright iniwex5 (https://github.com/iniwex5/vohive)
```

```text
Required Notice: Copyright 2026 云桥信息技术工作室 (DJI4SIM modifications)
```
