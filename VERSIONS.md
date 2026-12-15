# DJI4SIM 版本矩阵

当前发布：**v0.4.0**

| 组件 | 版本 | 可执行文件 | 主要运行平台 |
| --- | --- | --- | --- |
| 服务端（Cloud） | 0.4.0 | `dji4sim-cloud` | Linux x86_64（VPS 推荐）；Windows x64 |
| 设备代理（Agent） | 0.4.0 | `dji4sim-agent` | Linux x86_64；Windows x64 |
| 客户端（本机控制端） | 0.4.0 | `dji4sim` | Windows 10/11 x64；macOS Apple Silicon |
| 云端协议 | 0.4.0 | — | 服务端与设备代理/客户端通信协议 |

## 版本对应关系

- **服务端 0.4.0** 对应设备代理 **0.4.0**、客户端 **0.4.0**、云端协议 **0.4.0**。
- 0.4.0 新增的 `auto_takeover_on/off/status` 命令需要 0.4.0 设备代理；0.3.0 的已签名代理仍可执行旧命令，但不能执行这些新命令。
- 升级时应先升级服务端，再升级设备代理和客户端；迁移期间如确有必要，才临时打开服务端的 `allow_legacy_agent`，升级完成后立即关闭。
- 服务端、设备代理和客户端当前共用版本号 0.4.0；后续版本可按组件分别发布，但必须在 GitHub Release 和本文件中同时写明各组件版本。

## 发布包

- **服务端包**：`DJI4SIM-Server-v0.4.0-Linux.zip`，包含 Linux Cloud 服务端 0.4.0 和 Linux Agent 0.4.0。
- **客户端包**：`DJI4SIM-Client-v0.4.0-Windows.zip`，包含 Windows 本机控制端 0.4.0，并附带同版本的 Windows Agent 和 Cloud 组件。

发布包的 SHA-256 见 GitHub Release 的 `SHA256SUMS.txt`。
