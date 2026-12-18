# 安全说明

更新：2026-12-15

DJI4SIM 处理的是可接收短信、拨打电话、管理 eSIM、切换网络和运行本地代理的设备。安全目标不是“绝对无法被入侵”——任何联网系统都不能作出这种保证——而是减少可被利用的入口、限制凭据泄露的影响范围，并在每层留下可检查的边界。

## 1. 信任边界

| 层 | 主要职责 | 当前边界 |
| --- | --- | --- |
| 本机控制端 | `dji4sim` Web API 与 USB/AT 模块控制 | 默认仅监听环回地址，无登录界面 |
| 云端服务端 | 管理员会话、设备授权、命令队列、遥测 | 管理员口令、Ed25519 授权私钥、agent token |
| 设备代理 | 轮询云端、上报遥测、调用本机 API | 设备 Ed25519 签名密钥、agent token、本地 API 地址 |
| Clash/mihomo | 可选的主机网络代理 | 外部 YAML、代理订阅/节点凭据、TUN 驱动 |
| 网络设备 | 宿主网卡、Wi-Fi、4G 模块 | 本机管理员权限、模块 AT 串口 |

管理员、设备本机的 SYSTEM/Administrator，以及能够接触 `server.json`、`agent.json`、`agent.key` 或 Clash 配置的人，均属于高权限主体。本项目的隔离不能替代操作系统权限隔离、主机防火墙和凭据管理。

## 2. 云端认证与握手

### 2.1 共享接入 token

代理访问云端 `/api/agent/*` 时需要 `agent_token`。该 token 用于阻止未持有部署凭据的设备接入云端端点，不能单独作为设备身份。

### 2.2 每设备 Ed25519 签名身份

每次安装生成独立设备密钥文件：

- Windows 默认：`C:\ProgramData\DJI4SIM\cloud\agent.key`
- Linux 默认：`/var/lib/dji4sim/agent.key`
- 也可由 `agent.json` 的 `agent_key_file` 指定。

私钥只保存在设备端，不发送给云端。设备在握手中发送 Ed25519 公钥，并对握手内容签名：

- 握手内容包含 `device_id`、规范化设备码、公钥、时间戳和随机 nonce；
- 云端验证时间戳窗口、签名、公钥绑定关系和 nonce 重放；
- 未授权设备不会绑定公钥；
- 首次授权成功握手后，设备公钥被绑定；之后同一设备必须使用该密钥签名；
- 后续轮询和命令结果请求带 `X-DJI4SIM-Agent-Timestamp`、`X-DJI4SIM-Agent-Nonce`、`X-DJI4SIM-Agent-Signature`，签名覆盖方法、路径、时间戳、nonce 和请求体 SHA-256；
- 推送/轮询请求使用 nonce 缓存防重放，时间窗口为 5 分钟。

旧版代理兼容开关 `allow_legacy_agent` 默认关闭。仅在迁移窗口期间临时打开：

```json
{
  "allow_legacy_agent": true
}
```

即使打开该开关，已经绑定设备公钥的设备仍拒绝未签名请求；绑定后不能降级到旧认证方式。正式部署应关闭该开关并要求服务端与代理均为 1.1.0 或更高版本。

### 2.3 云端授权 token

- 云端使用 Ed25519 私钥签发短期设备授权 token；
- 默认租约约 5 分钟，设备每 30 秒左右复查授权；
- 未授权、已过期或已停用时，本机行为受本机门禁限制；
- 授权 token 由本机主程序验证，代理不能自行伪造授权。

### 2.4 管理员控制台

- 口令使用 PBKDF2-HMAC 派生并进行恒定时间比较；
- 登录有来源 IP 限速和失败锁定；
- 会话使用 `HttpOnly`、`SameSite=Strict` cookie；新生成配置默认启用 `secure_cookies`，必须通过 HTTPS 使用；
- 状态修改请求要求 CSRF token；
- 服务端返回 CSP、`X-Frame-Options: DENY`、HSTS、`Permissions-Policy` 和同源资源策略；
- 服务端默认只应监听 `127.0.0.1`，由 nginx/Caddy 终止 TLS；
- 反向代理示例使用 TLS 1.2/1.3、关闭 session ticket、限制请求体大小。

管理员口令、agent token 和授权私钥必须在新部署时生成，不得复用公开示例或旧部署值。

## 3. 设备密钥管理

- `agent.key` 是设备身份凭据。读取它或整个 `ProgramData\DJI4SIM` 目录即可冒充该设备；
- 目录和文件应限制为本机 SYSTEM、Administrators 等最小必要主体；
- 不要把 `agent.key`、`agent.json`、`server.json`、Clash 配置或日志提交到仓库、网盘或 Issue；
- 如果怀疑密钥泄露，先停用/删除云端该设备授权，再调用 `POST /api/devices/{id}/reset-key`，并在设备上删除旧密钥文件后重新握手；
- 设备密钥不会自动轮换。计划更换主机镜像或重装系统时，应把删除旧授权和重置密钥作为一个步骤。

云端设备详情会显示“设备签名：已绑定/未绑定”和短指纹，用于快速判断代理是否已切换到签名协议。

## 4. 本机控制端

- 默认强制监听环回地址。`-listen 0.0.0.0:7575` 等非环回配置必须额外传入 `-allow-lan`，否则进程拒绝启动；
- 对状态修改类 API 校验 `Origin`、`Sec-Fetch-Site`；来自其他站点的 Cookie/Origin 请求会被拒绝；
- 静态资源启用 CSP、禁止被其他站点通过 frame 嵌入；
- 本机页面没有登录，任何能访问本机回环地址的进程都可以调用 API；它只应在本机可信管理员环境中使用；
- 不要用端口映射、反向代理或隧道把本机 7575 暴露到公网；
- 局域网管理应使用云端控制台及其 HTTPS 登录，不要在未知网络打开 `-allow-lan`。

## 5. Clash/mihomo 代理

- 核心是用户自行提供或通过校验脚本下载的第三方程序；项目不包含代理订阅或节点凭据；
- 代理配置默认仅允许环回监听，管理器拒绝 `allow-lan: true` 和非环回 `external-controller`；
- TUN 模式会接管主机网络栈，需要 Wintun 驱动和管理员权限；启用前要确认节点可用，避免把云端管理连接也切到不可用代理；
- `C:\ProgramData\DJI4SIM\proxy\config.yaml` 可能包含订阅、节点密码和 controller secret，按机密文件保护；
- 代理功能只是网络转发工具，不授权本机用户访问受保护资源，也不能替代云端的认证与授权检查；
- 远程开启代理可能使当前代理连接中断，属于已知操作风险。

### 5.1 全自动接管模式

- 全自动接管是显式开启的持久化模式；开启后会周期检查 `usbnet`，必要时写入 `usbnet=1`，并在配置启用 TUN 时自动启动/保持 mihomo 代理；
- 它可能在用户不操作时切换 USB 枚举或接管主机网络，只应在专用设备或受控维护窗口启用；
- 接管开启时，手动切到 `usbnet != 1` 或停止受管 TUN 代理会被 API 拒绝（HTTP 409），防止自动化和手动操作互相覆盖；
- 关闭接管不会自动撤销已应用的 USB 模式或停止代理；需要手动恢复；
- 状态文件 `auto-takeover.json` 位于 `license_file` 同目录（或用户配置目录），不包含密钥，但会暴露接管策略和最近状态。

## 6. Wi-Fi / AP

当前项目对模块和主机的探测结果：

- QDC507 当前固件对 `AT+QWIFICFG?`、`AT+QWIFICFG=?`、`AT+QWIFICFG="version"`、`AT+QCFG="wifi"`、`AT+QWLAN?`、`AT+QWFW?` 返回 `ERROR`；
- 当前 Windows 主机没有无线网卡，`WlanSvc` 为禁用/停止状态；
- 主机 `netsh wlan` 报告没有无线接口，`netsh wlan start hostednetwork` 无法启动。

因此当前硬件的 AP 开启尝试失败，不能把这解释为配置问题。代码保留了能力探测、主机适配器检测和 Windows `hostednetwork` 尝试接口；更换带受支持 Wi-Fi 网卡的宿主或支持 `QWIFICFG` 且带 WLAN 硬件的模块后，需要重新验证。旧版 Windows `hostednetwork` 在 Windows 11 和部分驱动上不可用，这是额外的兼容性限制。

## 7. 防火墙和部署

Windows 主机可运行：

```powershell
.\deploy\windows\Harden-Windows-Firewall.ps1
```

脚本会阻止 7575、8090、7890、9090、1053 等本地服务端口的入站访问。`-SetDefaultInboundBlock` 可进一步将入站默认动作改为阻止，但会改变主机网络策略，执行前应检查远程管理端口。

如果 `MpsSvc`（Windows Defender Firewall）处于禁用/停止状态，脚本会拒绝继续；确认远程管理端口后可显式加 `-EnableFirewall`。本参考主机的防火墙服务当前处于禁用状态，因此这些 Windows 规则尚未实际写入。

Linux VPS 可运行：

```bash
sudo env SSH_PORT=22 bash ./deploy/linux/harden-firewall.sh
```

脚本使用 UFW 默认拒绝入站，只放行 SSH、80、443，并阻止 8090、7890、9090、1053 的入站访问。SSH 端口和允许来源应根据实际环境修改。

即使防火墙正确，仍需：

- 使用 HTTPS，禁止直接暴露 8090；
- 不把 `/dji4sim` 之外的管理接口开放给公网；
- 限制 SSH、面板和云服务商控制台的访问；
- 定期轮换管理员口令、agent token、TLS 证书和代理节点凭据；
- 及时更新系统、Go 二进制、Clash/mihomo 和 Wintun；
- 监控异常登录、异常命令队列和代理日志。

## 8. 数据与隐私

启用云端代理后，以下数据会发送到配置的云服务端：

- 模块标识、SIM/运营商信息、电话号码、短信缓存和短信状态；
- 网络诊断、流量和 USB/AT 状态；
- 设备信息：主机名、操作系统/架构、本机接口、Clash 状态、Wi-Fi 探测结果；
- 管理命令的参数和执行结果。

日志、截图和 Issue 中可能包含 IMEI、ICCID、EID、IMSI、手机号、短信内容、接口地址、设备域名、主机名和代理节点信息。对外提交前必须脱敏。

## 9. 报告问题

报告安全问题时不要包含真实管理员口令、agent token、`agent.key`、授权私钥、Clash 配置、代理节点或订阅 URL，也不要附带未脱敏的日志和截图。
