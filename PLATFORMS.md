# 支持平台

DJI4SIM 是跨平台项目。**Windows 10/11 x64 与 Linux x86_64 均为正式支持平台**；macOS 提供原生本机客户端。

## 组件支持范围

| 组件 | Windows 10/11 x64 | Linux x86_64 | macOS Apple Silicon |
| --- | --- | --- | --- |
| 本机控制端 `dji4sim` | 支持 | 暂不提供本机 USB/AT 控制端 | 支持 |
| 云端服务端 `dji4sim-cloud` | 支持 | 支持（systemd + nginx/Caddy） | — |
| 设备代理 `dji4sim-agent` | 支持 | 支持（systemd） | — |

说明：

- Windows 可以同时运行本机控制端、云端服务端和设备代理。
- Linux 是云端服务端和设备代理的正式运行平台，推荐用于 VPS；发布包包含 `dji4sim-cloud-linux-amd64` 与 `dji4sim-agent-linux-amd64`。
- Linux 本机 USB/AT 控制端不在当前支持范围内；需要本机 USB 电话、eSIM 和短信控制时使用 Windows 或 macOS 客户端。
- 电话目前只提供呼叫控制；QDC507 原厂固件没有 UAC 音频出口。
- eSIM Profile 添加/删除需要兼容的实体 eUICC/eSIM 卡；普通 SIM 不支持。
- macOS 预编译客户端面向 Apple Silicon；Intel Mac 版本尚未发布。
- Clash/mihomo 管理和设备信息接口由本机控制端提供；Windows 已实现 TUN 依赖脚本，macOS 上的 TUN 启动未验收。
- 全自动接管模式编入本机控制端；它依赖 USB AT 模式切换和 Clash/TUN，Windows 已做自动化/模拟测试，macOS 和真实模块的端到端验收仍未完成。
- Wi-Fi 热点探测/尝试目前只在 Windows 主机实现；当前 QDC507 固件和参考主机硬件均不支持 AP。

## 对应文档

- Windows 本机端：[README-Windows.md](README-Windows.md)
- Windows/Linux 云端服务端与代理：[docs/CLOUD.md](docs/CLOUD.md)
- 全新 Linux/Windows 部署模板：[deploy/README.md](deploy/README.md)
- 跨平台使用说明：[docs/USAGE.md](docs/USAGE.md)
- 已知问题、缺陷与验证状态：[docs/KNOWN-ISSUES.md](docs/KNOWN-ISSUES.md)
- 代码结构和构建：[docs/DEVELOPER.md](docs/DEVELOPER.md)

## 构建命令

Windows（x64）：

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -ldflags='-s -w' -o dist\dji4sim.exe ./cmd/dji4sim
go build -trimpath -ldflags='-s -w' -o dist\dji4sim-cloud.exe ./cmd/dji4sim-cloud
go build -trimpath -ldflags='-s -w' -o dist\dji4sim-agent.exe ./cmd/dji4sim-agent
```

Linux（x86_64，服务端与代理）：

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o dist/dji4sim-cloud-linux-amd64 ./cmd/dji4sim-cloud
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o dist/dji4sim-agent-linux-amd64 ./cmd/dji4sim-agent
```
