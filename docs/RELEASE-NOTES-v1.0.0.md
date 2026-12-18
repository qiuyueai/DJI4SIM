# DJI4SIM v1.0.0

## 发布版本

| 组件 | 版本 |
| --- | --- |
| 服务端（Cloud） | 1.0.0 |
| 设备代理（Agent） | 1.0.0 |
| 客户端（本机控制端） | 1.0.0 |
| 云端协议 | 1.0.0 |

## 发布包

- DJI4SIM-Server-v1.0.0-Linux.zip：Linux Cloud 服务端 1.0.0 + Linux Agent 1.0.0。
- DJI4SIM-Client-v1.0.0-Windows.zip：Windows 本机控制端 1.0.0，并附带同版本的 Windows Agent 和 Cloud 组件。
- DJI4SIM-macOS-arm64-v1.0.0.zip：Apple Silicon macOS 客户端 1.0.0，内置 mihomo 核心和 Clash 示例配置。

## 本版内容

- 云端控制台设备页多设备切换优化：设备列表支持标题、数量徽标、长名称省略、滚动和当前设备高亮；标题优先显示授权备注名，下方显示设备码和云端 device_id；窄屏自动改为上下布局。
- macOS 发行包内置 mihomo（Clash.Meta）v1.19.35 核心，解压后即可在“设备”页配置 YAML 并启动代理。
- macOS 本机端支持 Quectel EG25-G ECM 联网标识 2c7c:0125，补充 IMEI、CGATT、QCSQ 解析和 USB 模式显示。
- 自动接管在 USB 重新枚举期间保持 applying 状态，避免过早显示 ready。
- 公开仓库清理示例测试中的真实 IMEI，统一使用占位设备码。

## 兼容性

- 服务端、设备代理、客户端和云端协议均为 1.0.0；升级顺序为服务端 → 设备代理 → 客户端。
- 旧版设备代理会被默认拒绝；迁移期只能临时设置 allow_legacy_agent: true。

## 许可证

PolyForm Noncommercial License 1.0.0。完整版权和第三方声明见仓库中的 LICENSE、COPYRIGHT 和 THIRD_PARTY_NOTICES.md。
