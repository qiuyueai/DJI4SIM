# DJI4SIM 版本矩阵

当前发布：**v1.1.0**

| 组件 | 版本 | 可执行文件 | 主要运行平台 |
| --- | --- | --- | --- |
| 服务端（Cloud） | 1.1.0 | dji4sim-cloud | Linux x86_64（VPS 推荐）；Windows x64 |
| 设备代理（Agent） | 1.1.0 | dji4sim-agent | Linux x86_64；Windows x64 |
| 客户端（本机控制端） | 1.1.0 | dji4sim | Windows 10/11 x64；macOS Apple Silicon |
| 云端协议 | 1.1.0 | — | 服务端与设备代理/客户端通信协议 |

## 版本对应关系

- **服务端 1.1.0** 对应设备代理 **1.1.0**、客户端 **1.1.0**、云端协议 **1.1.0**。
- 1.1.0 新增 Clash 订阅 URL 自动下载与定时更新（本机页与云端控制台均可配置）；1.0.0 引入云端设备页多设备切换、macOS 发行包内置 mihomo/Clash 核心、macOS 支持 Quectel EG25-G ECM 联网标识。
- 升级时应先升级服务端，再升级设备代理和客户端；迁移期间如确有必要，才临时打开服务端的 allow_legacy_agent，升级完成后立即关闭。

## 发布包

- **服务端包**：DJI4SIM-Server-v1.1.0-Linux.zip，包含 Linux Cloud 服务端 1.1.0 和 Linux Agent 1.1.0。
- **客户端包**：DJI4SIM-Client-v1.1.0-Windows.zip，包含 Windows 本机控制端 1.1.0，并附带同版本的 Windows Agent 和 Cloud 组件。
- **macOS 包**：DJI4SIM-macOS-arm64-v1.1.0.zip，包含 Apple Silicon 本机控制端、libusb、mihomo 核心和 Clash 示例配置。
