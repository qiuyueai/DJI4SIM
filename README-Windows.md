# DJI4SIM Windows 部署说明

> Windows 适配、云端管理与设备授权系统由 **云桥信息技术工作室** 开发。许可与上游声明见 [LICENSE](LICENSE)、[COPYRIGHT](COPYRIGHT) 和 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

> 平台支持：Windows 本机端、云端服务端和设备代理均支持；Linux x86_64 支持云端服务端和设备代理（systemd）。完整支持矩阵见 [PLATFORMS.md](PLATFORMS.md)。

## 1. 概述

DJI4SIM 是运行在 Windows 主机上的大疆第一代 4G 模块管理工具。它通过模块现有的 AT 串口和 ECM USB 网卡完成状态查询、短信、电话呼叫控制、eSIM Profile 管理、网络诊断和 4G 上网，不修改模块固件。Windows 主机上另外运行云端代理，用于设备授权、遥测和远程命令。

## 2. 环境

- Windows 10/11 x64
- 大疆第一代 4G 模块（USB 组合需提供 AT 串口；本仓库按 QDC507/EG25 系列验证）
- 可用的实体 SIM；如需 eSIM Profile 操作，必须使用兼容的实体 eUICC/eSIM 卡
- 如需从源码构建：Go 1.26.3 或更高版本

## 3. 构建

```powershell
$env:Path = "C:\path\to\go\bin;$env:Path"
$env:GOPROXY = "https://goproxy.cn,direct"
$env:GOTOOLCHAIN = "local"
Set-Location C:\path\to\DJI4SIM

gofmt -w cmd internal pkg
go test ./...

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -trimpath -ldflags="-s -w" -o dist\dji4sim.exe .\cmd\dji4sim
go build -trimpath -ldflags="-s -w" -o dist\dji4sim-cloud.exe .\cmd\dji4sim-cloud
go build -trimpath -ldflags="-s -w" -o dist\dji4sim-agent.exe .\cmd\dji4sim-agent
```

Linux 服务端交叉编译：

```powershell
$env:GOOS = "linux"
$env:GOARCH = "amd64"
go build -trimpath -ldflags="-s -w" -o dist\dji4sim-cloud-linux-amd64 .\cmd\dji4sim-cloud
go build -trimpath -ldflags="-s -w" -o dist\dji4sim-agent-linux-amd64 .\cmd\dji4sim-agent
```

## 4. 安装目录

推荐安装到 `C:\Program Files\DJI4SIM`，数据目录为 `C:\ProgramData\DJI4SIM`。

```text
C:\Program Files\DJI4SIM\
  bin\dji4sim.exe
  bin\dji4sim-cloud.exe
  bin\dji4sim-agent.exe
  dji4sim.ps1 / dji4sim.cmd
  dji4sim-cloud.ps1 / dji4sim-cloud.cmd
  docs\
  deploy\
  scripts\
  LICENSE / COPYRIGHT / THIRD_PARTY_NOTICES.md
```

Windows 管理脚本在仓库中位于 [deploy/windows](deploy/windows/)；发行包中直接放在安装目录根。

`C:\ProgramData\DJI4SIM` 保存运行配置、日志、驱动备份和授权文件。当前版本还会在此保存 `cloud\agent.key` 和 `cloud\auto-takeover.json`；Clash 配置/核心位于 `proxy\`。不要把这些文件提交到公开仓库。

计划任务名称为 `DJI4SIM`、`DJI4SIMCloud`、`DJI4SIMAgent`。对应的管理脚本支持 `install-autostart`、`start`、`stop`、`status`、`logs` 等命令。部署脚本以 SYSTEM 身份运行主程序和代理。

可选加固命令（管理员 PowerShell）：

```powershell
& 'C:\Program Files\DJI4SIM\deploy\windows\Harden-Windows-Firewall.ps1'
& 'C:\Program Files\DJI4SIM\scripts\install-clash-windows.ps1'
```

如果 Windows Defender Firewall 服务被禁用，脚本会明确报错；确认 SSH/RDP/远程控制端口后，可加 `-EnableFirewall` 启用服务再应用规则。

## 5. 本机控制台

启动本机主程序后打开：

```text
http://127.0.0.1:7575
```

页面顶部提供彩色图标导航，包含：

- **短信**：接收、发送、验证码提取和模块旧短信清理。
- **电话**：拨号、接听、挂断和通话状态。支持 AT 呼叫控制，但当前 QDC507 原厂固件没有 UAC 音频出口，双向语音需要额外的 ADB/内核驱动/PCM 运行时。
- **eSIM/卡片**：展开“添加/下载 eSIM Profile”填写 SM-DP+ 信息；读取到 eUICC 后，在已安装 Profile 列表中启用、改名或删除。普通实体 SIM 不会显示 Profile 列表，必须先插入兼容实体 eUICC。
- **网络**：USB 网卡、默认出口、4G 连通性和流量。
- **设备**：主机/系统、模块信息、主机网络接口、设备签名状态、全自动接管开关、Clash 开关/配置和 Wi-Fi 探测/AP 尝试。顶部两个开关会显示明确的开启/关闭状态和接管步骤。
- **AT 调试**：直接执行 AT 指令。

本机页面默认只监听 `127.0.0.1`，没有登录认证；非环回监听必须显式 `-allow-lan`。不要把它映射到局域网或公网；对外管理请使用云端控制台。

全自动接管模式开启后会：持续确保 `usbnet=1`（短信 + 4G ECM）、保持短信自动轮询，并在 Clash YAML 启用 TUN 且核心已安装时保持代理运行。接管期间手动切 USB 模式和停止该 TUN 代理会被锁定；关闭接管不会自动切回模式或停止已有代理。状态持久化在 `ProgramData\DJI4SIM\cloud\auto-takeover.json`（或与 `license_file` 同目录）。

## 6. 云端部署与代理

云端服务端、授权密钥、HTTPS 反向代理、systemd 和设备代理配置见 [docs/CLOUD.md](docs/CLOUD.md)。推荐使用独立域名并放在 HTTPS 之后，例如：

```text
https://cloud.example.com/dji4sim/
```

新部署必须执行初始化命令生成自己的管理员口令、agent token 和 Ed25519 授权密钥。不要复用任何示例或已有部署的密钥：

```bash
dji4sim-cloud init \
  -config /etc/dji4sim-cloud/server.json \
  -listen 127.0.0.1:8090 \
  -data-dir /var/lib/dji4sim-cloud
```

Windows 端 `agent.json` 中的 `server_url` 应设置为实际 HTTPS 地址，例如 `https://cloud.example.com/dji4sim`，末尾不要加 `/`。如果旧路径重定向到新路径，必须使用 308 保留 POST；301 会让 Go 客户端把 POST 改成 GET，导致 agent 接口返回 405。

设备开机后，代理主动与云端握手。未授权、停用、过期或握手失败的设备只保留本机网络/状态接口，其他功能返回 403。授权在云端“设备授权”中按设备码（IMEI）管理和启用。

## 7. 已实现能力与限制

- 电话功能目前提供的是**呼叫控制**，不包含可用的双向语音。当前硬件/固件的音频输出限制详见 [docs/MAINTENANCE.md](docs/MAINTENANCE.md) 和 [docs/DEVELOPER.md](docs/DEVELOPER.md)。
- eSIM 下载、启用和删除仅对兼容的实体 eUICC 有效；普通 SIM 卡不提供 eSIM 功能。eUICC 操作会修改卡片数据，Profile 删除通常不可撤销。
- 不修改模块固件、不修改 IMEI/ICCID。USB 模式切换可能导致模块重新枚举。
- 已实际探测：QDC507 固件不支持 `AT+QWIFICFG`，当前 Windows 主机没有无线网卡，`netsh wlan start hostednetwork` 失败；当前硬件无法开启 AP。代码仍提供探测和尝试接口。
- 0.3.0 起云端默认要求设备 Ed25519 签名握手与请求签名；0.4.0 新增全自动接管命令，需要服务端和设备代理同步升级到 0.4.0。旧代理临时迁移可设置 `allow_legacy_agent: true`。
- 设备信息页、全自动接管开关、Clash/mihomo 开关和 Wi-Fi 探测已加入本机/云端控制台；Clash 需要外部核心、YAML 配置和 TUN 驱动。
- 授权门禁属于主机/应用层控制，具备本机管理员权限或直接 AT 访问的设备仍可绕过。

## 8. 故障排查

1. 查看本机状态与日志：
   ```powershell
   & 'C:\Program Files\DJI4SIM\dji4sim.cmd' status
   & 'C:\Program Files\DJI4SIM\dji4sim.cmd' logs
   ```
2. 查看代理日志：`C:\ProgramData\DJI4SIM\cloud\agent.log`。
3. 看到 `cloud poll returned 405 Method Not Allowed`：检查 `agent.json` 的 `server_url` 是否仍指向旧路径，或反向代理是否使用了会改变 POST 方法的 301；改为新路径并重启代理。
4. 授权失败：确认设备码已在云端启用、代理正在运行，且服务器与 Windows 时钟准确。
5. eSIM 报“未发现任何 eUICC”：检查 SIM 卡槽中是实体 eUICC/eSIM 还是普通 SIM；普通 SIM 不支持此功能。
6. Web 页面打不开：确认本机主程序正在运行、端口 `7575` 未被占用、只在本机地址访问。
7. 云端日志出现 `signed agent request required` 或 `invalid agent handshake signature`：升级服务端和代理到 0.4.0 并确认 `agent.key` 存在且可读写；临时迁移才使用 `allow_legacy_agent: true`。
8. Clash 启动失败：在“设备”页检查核心/配置路径和日志；确认 `allow-lan: false`、环回 controller、已安装 `wintun.dll` 并以 SYSTEM/管理员权限运行。
9. 主机 Wi-Fi/AP 不可用：当前参考硬件没有无线网卡，模块也不支持 `AT+QWIFICFG`；这不是配置问题。

更多排障见 [docs/MAINTENANCE.md](docs/MAINTENANCE.md)。

## 9. 数据与安全

- 本仓库不包含任何实际部署的 `server.json`、`agent.json`、私钥、token、bootstrap 文件或设备日志。
- 不要提交真实手机号、IMEI、ICCID、EID、IP、域名、管理员口令、agent token、`agent.key`、Clash 配置/订阅或授权私钥。
- 本机监听默认锁定环回地址并检查 Host/Origin/Sec-Fetch-Site；运行防火墙脚本进一步阻止 7575/8090/7890/9090 入站。
- 新生成云端配置默认启用 `secure_cookies`；云端必须使用 HTTPS，并默认开启设备签名握手。
- 本地 UI 与云端控制台分别保存运行状态；公开问题报告前请先脱敏。

## 10. 许可

DJI4SIM 整体继续遵循上游要求的 [PolyForm Noncommercial License 1.0.0](LICENSE)。DJI4SIM 新增/修改部分版权归 **云桥信息技术工作室** 所有，并保留上游 Required Notice。第三方组件的版权和许可证保持原样，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

本项目不是 DJI、Quectel 或任何运营商的官方项目。

## 11. 相关文档

- [docs/USAGE.md](docs/USAGE.md)：跨平台使用说明
- [docs/KNOWN-ISSUES.md](docs/KNOWN-ISSUES.md)：已知问题、缺陷与限制
- [PLATFORMS.md](PLATFORMS.md)：平台支持矩阵
- [docs/CLOUD.md](docs/CLOUD.md)：云端服务和授权
