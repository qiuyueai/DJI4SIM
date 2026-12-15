# DJI4SIM v0.4.0

## 发布版本

| 组件 | 版本 |
| --- | --- |
| 服务端（Cloud） | 0.4.0 |
| 设备代理（Agent） | 0.4.0 |
| 客户端（本机控制端） | 0.4.0 |
| 云端协议 | 0.4.0 |

## 发布包

- `DJI4SIM-Server-v0.4.0-Linux.zip`：Linux Cloud 服务端 0.4.0 + Linux Agent 0.4.0。
- `DJI4SIM-Client-v0.4.0-Windows.zip`：Windows 本机控制端 0.4.0，并附带同版本的 Windows Agent 和 Cloud 组件。

## 兼容性

- 服务端、设备代理、客户端和云端协议均为 0.4.0。
- 0.4.0 的自动接管命令需要 0.4.0 设备代理；0.3.0 已签名代理可执行旧命令。
- 升级时先升级服务端，再升级设备代理和客户端。

## 本版内容

- 设备签名身份、请求签名与防重放。
- 全自动接管模式及相关命令。
- 本机与云端控制台 UI 更新、状态胶囊与操作确认。
- 代理/Clash、Wi-Fi 探测、eSIM、短信和电话控制接口。

## 设备固件

QDC507 模块固件不属于本软件发布包；当前项目验证过的模块固件版本为 `QDC507GLEFM21_01.001.02.004`。

## 许可证

PolyForm Noncommercial License 1.0.0。完整版权和第三方声明见仓库中的 `LICENSE`、`COPYRIGHT` 和 `THIRD_PARTY_NOTICES.md`。
