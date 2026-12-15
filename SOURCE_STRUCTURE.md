# DJI4SIM 源码结构

DJI4SIM 由云桥信息技术工作室维护，基于上游 DJOneHub/VoHive 演进。Windows 与 Linux 均为正式支持平台：Windows 支持本机控制端、云端服务端和设备代理，Linux x86_64 支持云端服务端和设备代理。完整开发说明见 `docs/DEVELOPER.md`，维护说明见 `docs/MAINTENANCE.md`，平台矩阵见 `PLATFORMS.md`。

## 目录

```text
cmd/
  dji4sim/                    Windows/macOS 主服务、HTTP API、UI 和平台适配
    web/                      本地管理页面（go:embed）
    autotakeover.go           全自动接管状态、后台巡检和冲突保护
    deviceinfo.go             设备信息、Clash 与 Wi-Fi 接口
  dji4sim-cloud/              云端服务端 CLI
  dji4sim-agent/              设备端代理

internal/
  apduarbiter/                APDU 通道并发协调
  backend/                    AT、MBIM、QMI 后端
  cloud/                      云端协议、服务端、代理、存储、授权管理
  netproxy/                   mihomo/Clash 进程管理与配置安全校验
  hostwifi/                   Windows 主机 Wi-Fi/AP 探测
  config/                     运行配置
  esim/                       eUICC/Profile 读取、下载、切换和删除
  license/                    Ed25519 设备授权 token
  modem/                      模块发现、AT 指令和状态解析
  simaid/                     SIM 应用 AID 发现

pkg/
  logger/                     日志适配
  mbim/                       MBIM 协议
  smscodec/                   SMS PDU 编解码（含国内号码 TON 修复）

docs/
  CLOUD.md                    云端部署、HTTPS、授权与接口
  MAINTENANCE.md              维护手册
  DEVELOPER.md                开发手册
  FIRMWARE-ASSESSMENT.md      QDC507 固件与 WiFi 评估
  USAGE.md                    跨平台使用说明
  KNOWN-ISSUES.md             已知问题、缺陷与验证状态

deploy/
  README.md                   全新部署流程
  clash/                      Clash/mihomo 配置示例
  windows/                    Windows 管理脚本和 agent 配置示例
  linux/                      systemd、nginx/Caddy 和 Linux agent 配置示例
  windows/Harden-Windows-Firewall.ps1
  linux/harden-firewall.sh

packaging/
  dji4sim                     macOS 启动器
  install                     macOS 安装脚本
  README.md                   macOS 发行说明
  THIRD_PARTY_NOTICES.md      macOS 打包附带声明

scripts/
  build-macos.sh
  build-windows.ps1
  install-clash-windows.ps1
  package-macos-arm64.sh

third_party/                  当前构建使用的本地第三方源码
go.mod                        module dji4sim
LICENSE                       上游 PolyForm Noncommercial 1.0.0 及保留声明
COPYRIGHT                     云桥信息技术工作室版权和派生说明
THIRD_PARTY_NOTICES.md        上游及第三方组件声明
SECURITY.md                   数据流、隐私与敏感信息处理
README.md                     项目主说明
PLATFORMS.md                  支持平台与构建矩阵
MACOS-USAGE.md                macOS 客户端详细使用说明
README-Windows.md             Windows 部署说明
MACOS.md                      macOS 资产说明
```

## 命名说明

- Go module：`dji4sim`
- Windows 主程序：`dji4sim.exe`
- 云端服务端：`dji4sim-cloud.exe` / `dji4sim-cloud`
- 设备代理：`dji4sim-agent.exe` / `dji4sim-agent`
- Windows 任务：`DJI4SIM`、`DJI4SIMCloud`、`DJI4SIMAgent`

上游项目的历史说明保留在 `README.md`、`LICENSE`、`COPYRIGHT` 和 `THIRD_PARTY_NOTICES.md` 中。

## 构建验证

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go test ./...
go build -trimpath -ldflags='-s -w' -o dist\dji4sim.exe ./cmd/dji4sim
```

macOS 发行包：

```sh
./scripts/package-macos-arm64.sh v0.1.0-preview
```
