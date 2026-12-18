# DJI4SIM 使用说明

本文档描述 DJI4SIM 在 Windows、Linux 和 macOS 上的安装、首次启动、授权流程和功能操作。平台支持范围见 [PLATFORMS.md](../PLATFORMS.md)，当前已知问题见 [KNOWN-ISSUES.md](KNOWN-ISSUES.md)。

## 1. 适用范围

- 本机控制端：Windows 10/11 x64、macOS Apple Silicon。
- 云端服务端和设备代理：Windows 10/11 x64、Linux x86_64。
- 本机 USB/AT 控制需要接入大疆第一代 4G 模块；Linux 版本只提供云端服务端和设备代理，不提供本机 USB/AT 控制端。
- eSIM Profile 管理需要兼容的实体 eUICC/eSIM 卡。普通实体 SIM 只能使用短信和移动数据等普通 SIM 功能。
- 电话功能当前只包含呼叫控制，不包含双向语音音频。

## 2. 准备条件

### 2.1 硬件

- 大疆第一代 4G 模块，主机侧需能访问模块的 AT 串口和 USB 网络接口。
- 可用的实体 SIM；如需 eSIM Profile 操作，需插入兼容的实体 eUICC/eSIM 卡。
- 支持数据传输的 USB-C 线缆。
- eUICC/eSIM 操作需要运营商提供的 SM-DP+ 激活信息。

### 2.2 软件

- Windows 本机端需要 Windows 10/11 x64。
- Linux 云端部署需要 systemd、OpenSSL 和 nginx 或 Caddy；HTTPS 证书由部署者提供。
- 从源码构建时需要 Go 1.26.3 或更高版本。
- 云端控制台需要浏览器访问 HTTPS 地址；管理口令只应通过可信渠道保存。

## 3. 安装

### 3.1 Windows 本机端

使用干净的 Windows 发布包，不要把任何真实 `agent.json`、`server.json`、license 私钥或日志放进公开仓库。

1. 将 `bin/dji4sim.exe`、`bin/dji4sim-cloud.exe`、`bin/dji4sim-agent.exe` 和 `dji4sim.cmd`、`dji4sim.ps1`、`dji4sim-cloud.cmd`、`dji4sim-cloud.ps1` 放到 `C:\Program Files\DJI4SIM`。
2. 将 `docs`、`LICENSE`、`COPYRIGHT`、`THIRD_PARTY_NOTICES.md` 和 `README-Windows.md` 放入安装目录。
3. 以管理员权限执行：

   ```powershell
   & 'C:\Program Files\DJI4SIM\dji4sim.cmd' install-autostart
   ```

   需要本机测试用云端时，再执行：

   ```powershell
   & 'C:\Program Files\DJI4SIM\dji4sim-cloud.cmd' install-autostart
   ```

4. 运行 `status` 检查主程序和计划任务状态：

   ```powershell
   & 'C:\Program Files\DJI4SIM\dji4sim.cmd' status
   ```

5. 运行防火墙加固脚本，阻止本地服务端口的入站访问：

   ```powershell
   & 'C:\Program Files\DJI4SIM\deploy\windows\Harden-Windows-Firewall.ps1'
   ```

   如果脚本报告 `MpsSvc` 未运行，说明本机 Windows Defender Firewall 被禁用；确认远程管理端口后使用 `-EnableFirewall`，或先不要强行启用防火墙。

6. 如需 Clash 源头代理，准备 mihomo 核心与配置：

   ```powershell
   & 'C:\Program Files\DJI4SIM\scripts\install-clash-windows.ps1'
   ```

   也可以手动把 `mihomo.exe`、`wintun.dll` 和 `config.yaml` 放到 `C:\ProgramData\DJI4SIM\proxy`。细节见 [deploy/clash/README.md](../deploy/clash/README.md)。

Windows 端的详细路径、任务名、网络和故障处理见 [README-Windows.md](../README-Windows.md)。

### 3.2 Linux 云端服务端与设备代理

Linux 部署建议使用独立域名，例如 `https://dji4sim.example.com`。不要使用示例域名和示例凭据。

1. 解压公开的 Cloud VPS 发布包，将服务端安装到 `/usr/local/bin/dji4sim-cloud`，将代理安装到 `/usr/local/bin/dji4sim-agent`。
2. 创建 `dji4sim` 系统用户和运行目录。
3. 执行初始化，生成管理员口令、agent token 和 Ed25519 授权密钥：

   ```bash
   sudo install -d -o dji4sim -g dji4sim /etc/dji4sim-cloud /var/lib/dji4sim-cloud
   sudo -u dji4sim /usr/local/bin/dji4sim-cloud init \
     -config /etc/dji4sim-cloud/server.json \
     -listen 127.0.0.1:8090 \
     -data-dir /var/lib/dji4sim-cloud \
     -log-file /var/lib/dji4sim-cloud/cloud.log
   ```

4. 安装 systemd 单元，配置 nginx 或 Caddy 反向代理，并验证 HTTPS。新生成配置默认启用 `secure_cookies`，必须使用 HTTPS。
5. 运行防火墙加固脚本，只放行 SSH、80、443：

   ```bash
   sudo env SSH_PORT=22 bash ./deploy/linux/harden-firewall.sh
   ```

6. 使用 `agent-config` 生成设备配置，再将配置放到设备端。设备第一次握手会在 `license_file` 同目录生成 `agent.key`，也可用 `-agent-key-file` 指定。
7. 在云端管理员界面中启用设备码，等待代理完成签名握手并绑定设备公钥。

完整步骤、systemd 单元和反向代理模板见 [deploy/README.md](../deploy/README.md) 与 [CLOUD.md](CLOUD.md)。

### 3.3 macOS 本机端

macOS 客户端只支持 Apple Silicon 预编译发行包。安装、首次启动、系统权限和详细操作见 [MACOS-USAGE.md](../MACOS-USAGE.md)。

## 4. 首次启动和授权

1. 启动本机主程序。Windows 使用 `dji4sim.cmd start`；macOS 使用 `dji4sim start`。
2. 打开本机控制台：<http://127.0.0.1:7575>。
3. 如果尚未配置云端授权，页面可能只开放网络和状态接口，并显示未授权或过期提示。
4. 启动设备代理并确认它成功访问本机 API：

   ```text
   http://127.0.0.1:7575/api/status
   ```

5. 云端管理员在“设备授权”中启用该设备的能力。设备码优先使用模块 IMEI。
6. 等待代理握手成功。授权 token 通常有约 5 分钟有效期，代理约每 30 秒复检并重新握手。
7. 本机控制台的 `/api/license` 返回 `authorized=true` 后，短信、电话控制、eSIM 和 AT 功能才会解锁。

授权属于主机/应用层门禁。拥有本机管理员权限、直接 AT 访问或刷机能力的用户可以绕过它。

从 0.3.0 开始，云端默认要求签名握手与签名请求；设备代理必须先完成握手并绑定 Ed25519 公钥。`agent.key` 是设备身份凭据，务必限制文件权限并备份到受保护位置。

## 5. 本机控制台操作

### 5.1 短信

1. 打开“短信”页面。
2. “发送”：填写接收号码和短信内容，提交发送。国际号码需填写完整国际格式。
3. “读取短信”：读取模块短信存储并显示到页面；收到的短信取决于 SIM、运营商注册、短信中心和模块固件。
4. “清空模块旧短信”：清理模块内部旧短信。该操作不可恢复。
5. 模块自动模式开启时，页面可显示 URC 自动接收状态；不要在没有确认 SIM 套餐和运营商配置的情况下批量发送。

短信 PDU 已处理国内号码的目标地址类型，但发送仍受运营商、短信中心和套餐限制。

### 5.2 电话

1. 打开“电话”页面。
2. 输入被叫号码并点击“拨打”。可在页面查看 `AT+CPAS`/`AT+CLCC` 对应的状态。
3. 来电时顶部横幅会显示来电信息和“接听”“挂断”按钮。
4. 通话状态可通过“刷新通话状态”重新读取。

当前边界：

- 电话功能只提供呼叫控制，QDC507 原厂固件的 UAC 音频输出未打开。
- 双向语音需要额外的 ADB、内核驱动和 PCM/UAC 运行时，不在当前 Build 内。
- 实际能否呼叫还取决于 SIM 的 CS/IMS 注册和运营商配置。
- 当前验证只覆盖空闲状态、`AT+CPAS`/`AT+CLCC` 查询和挂断控制；真实拨号/接听需要额外硬件和运营商验证。

### 5.3 eSIM / 卡片

1. 插入兼容的实体 eUICC/eSIM 卡；普通实体 SIM 不显示 Profile 列表。
2. 打开“eSIM/卡片”页面。页面检测到 eUICC 后，才会显示 Profile 操作。
3. 添加 Profile：展开“添加 / 下载 eSIM Profile”，填写 SM-DP+ 地址；按需填写 Matching ID、确认码、模块 IMEI 和目标 eUICC AID，然后点击“开始下载”。
4. 下载完成后读取已安装 Profile，在列表中执行启用、改名或删除。
5. 删除 Profile 通常不可撤销；写入过程中不要拔出模块。

eSIM 操作要求兼容卡片和有效运营商激活信息。当前参考硬件使用普通实体 SIM，因此 eSIM 下载、启用和删除尚未在真实 eUICC 上完成验证。

### 5.4 网络和流量

- “网络”页面显示 USB 网卡、蜂窝注册、默认出口和连通性检测结果。
- 4G 网卡模式下，Windows/macOS 的系统流量可能经 SIM 卡发送；使用前确认套餐和资费。
- 流量统计只统计当前 DJI4SIM 进程运行期间的数据，不等同于运营商账单。

### 5.5 AT 调试

AT 调试页面支持向模块发送任意文本 AT 指令，例如：

```text
AT
AT+CSQ
AT+COPS?
AT+CPIN?
AT+CNUM
```

AT 指令可能改变 USB 模式、网络注册、PDP、短信存储或 SIM 状态。不了解作用的指令不要执行，不要照搬来源不明的刷机或写入命令。

### 5.6 设备状态与设备信息

“设备”页显示：

- 主机名、操作系统/架构、Go 版本、CPU 逻辑核心、PID、运行时长和本机界面地址；
- 模块 IMEI、固件、ICCID、IMSI、运营商、本机号码、网络、信号、注册状态、APN 和 USB 工作模式；
- 主机网络接口、MAC、IPv4/IPv6 地址、接口标志；
- Clash 代理运行状态、TUN 配置状态、进程 PID、配置路径和日志尾部；
- Wi-Fi 主机适配器状态和模块 Wi-Fi 探测结果。

接口为 `GET /api/device-info`；全自动接管状态也可通过 `GET /api/auto-takeover` 读取；代理和 Wi-Fi 状态也可分别通过 `/api/proxy/status`、`/api/wifi/status` 读取。未授权设备只开放网络相关接口，“设备”页会被锁定。

“设备”页顶部有两个带颜色图标的 iOS 风格开关：“全自动接管模式”和“Clash 源头代理”。开关右侧显示当前状态（已关闭、接管中、已接管、部分接管、异常），操作时会显示切换中状态和确认提示。

全自动接管模式：

- 开启后后台循环确保模块处于 `usbnet=1`（短信 + 4G ECM），并保持短信自动轮询；
- Clash 配置存在、启用 TUN 且核心可用时，自动启动并保持代理运行；
- 在模块重新枚举、服务重启或配置变化后自动重试；
- 接管期间锁定手动 USB 模式切换和 TUN 代理停止，避免状态冲突；
- 关闭接管不会自动切回 USB 模式或停止已有代理；
- 状态保存在 `auto-takeover.json`（通常与 `license_file` 同目录）。

开启/关闭使用 `POST /api/auto-takeover`，请求体为 `{"enabled": true|false}`。该接口受本机授权门禁保护。

### 5.7 Clash 源头代理

1. 运行管理员脚本安装 mihomo 与 Wintun，或手动放置二进制：

   ```text
   C:\ProgramData\DJI4SIM\proxy\mihomo.exe
   C:\ProgramData\DJI4SIM\proxy\wintun.dll
   C:\ProgramData\DJI4SIM\proxy\config.yaml
   ```

2. 在“设备”页的“Clash 配置订阅”中填写订阅地址、自动更新间隔（1–168 小时，默认 6）和可选 User-Agent，点击“保存并更新”。订阅会立即下载 Clash YAML、写入 `config.yaml`，之后按间隔自动更新；代理正在运行时更新会自动重启代理以应用新配置。
3. 也可以在“Clash 配置文件上传”上传本地 YAML，或直接编辑 `config.yaml`。
4. 订阅内容必须返回 Clash/Mihomo YAML（包含 `proxies` 或 `proxy-providers`），并同样受 `allow-lan: false` 与环回 `external-controller` 的安全限制。订阅地址保存在本机代理目录的 `subscription.json`（权限 600），不会写入设备遥测；可通过 `GET/PUT/DELETE /api/proxy/subscription` 和 `POST /api/proxy/subscription/refresh` 读取、保存、移除或立即更新订阅。
5. 配置必须保持 `allow-lan: false`，`external-controller` 只能监听环回地址；管理器会拒绝 `allow-lan: true` 和非环回 controller。
6. 如需“源头级”接管，在配置中启用：

   ```yaml
   tun:
     enable: true
     stack: system
     auto-route: true
     auto-detect-interface: true
   ```

7. 点击“Clash 源头代理”开关启动或停止代理。开关旁会显示“已开启/已关闭/接管中/核心缺失”等状态；运行期间 `device-info` 会显示 PID、订阅更新状态和日志尾部。运行中手动上传新配置后，需要先停止再启动代理才会应用新配置。
8. 代理运行后，“Clash 节点与规则”区域可以选择 `Selector` 节点组中的节点/地区，切换 `规则模式 / 全局模式 / 直连模式`，并点击“更新规则”。订阅配置中的内嵌规则会随订阅重新下载；使用 `rule-providers` 的配置会通过本机 Clash 控制接口更新规则集。
9. 勾选“启用 TUN 源头接管”后，控制器会把 `tun`、DNS 和 HTTP/TLS/QUIC sniffer 设置写入 `config.yaml`，并添加 `tun-direct-rules.txt` 中的直连规则；订阅更新后仍会保持该覆盖。macOS 创建 TUN 需要管理员权限；当前仓库提供 `scripts/install-macos-privileged.sh` 将本机控制端安装为 root LaunchDaemon，之后全自动接管才能自动启动 TUN 代理。

本机主程序以服务账户运行时需要具备创建 TUN 的权限；如果不是管理员/SYSTEM，TUN 可能启动失败。未启用 TUN 的配置只开放本地端口，不等同于主机全流量代理。启动 TUN 可能影响云端管理连接，建议在本地维护窗口中操作。

### 5.8 Wi-Fi 与 AP

1. 在“设备”页点击“探测 Wi-Fi”，读取主机网卡与模块 `AT+QWIFICFG` 支持情况。
2. 点击“尝试开启 AP”，填写 SSID 和至少 8 位的 WPA2 密码。当前实现使用 Windows `hostednetwork`，仅在主机有可用无线网卡且驱动支持时才有意义。

本次在参考硬件上实际执行过：

- 模块 `AT+QWIFICFG?`、`AT+QWIFICFG=?`、`AT+QWIFICFG="version"`、`AT+QCFG="wifi"`、`AT+QWLAN?`、`AT+QWFW?` 均返回 `ERROR`；
- 主机只有 Realtek 有线网卡和 Quectel ECM 网卡，没有无线网卡；`WlanSvc` 为禁用/停止；
- `netsh wlan show interfaces` 报告没有无线接口；`netsh wlan start hostednetwork` 启动失败。

因此当前设备不能开启 AP。代码中的探测与尝试接口保留给后续支持 Wi-Fi 的宿主或模块。

## 6. 云端控制台操作

云端控制台地址由部署者配置。管理界面包括：

- 设备列表：显示在线状态、授权状态、最近遥测和本机号码。
- 设备详情：显示网络、流量、短信缓存、设备信息、设备签名绑定状态、快捷接管开关、代理/Wi-Fi 状态和当前命令。
- 设备授权：按设备码创建设备授权、停用或删除。
- 快捷接管：顶部的两个开关可远程开启/关闭全自动接管和 Clash 代理；开关下方显示接管步骤和状态。
- 远程命令：电话呼叫控制、eSIM Profile 管理、代理状态读取、Wi-Fi 探测、短信发送、AT 执行、网络检查、短信模式/自动模式切换、USB 模式切换和设备模块重启。代理启停使用快捷开关；全自动接管开启时，短信模式按钮会自动禁用。
- 命令记录：显示远程命令的执行结果和错误。

当前远程命令白名单包括：

```text
auto_mode, sms_mode, usbnet, reboot_module, refresh_sms,
clear_module_sms, network_check, at, sms_send,
call_status, call_dial, call_answer, call_hangup,
esim_list, esim_download, esim_delete, esim_switch, esim_rename,
proxy_status, proxy_on, proxy_off, wifi_probe,
auto_takeover_on, auto_takeover_off, auto_takeover_status
```

### 6.1 云端电话操作

1. 选择在线且已授权的设备。
2. 在“电话”区域填写被叫号码并点击“拨打”。
3. 使用“接听”“挂断”“刷新状态”按钮执行对应操作。
4. 打开下方命令记录查看结果。

云端电话操作调用设备端 `dji4sim` 的 `/api/calls` 接口。当前只支持呼叫控制，QDC507 的双向语音音频限制仍然存在；实际呼叫还需要运营商的 CS/IMS 语音注册。

### 6.2 云端 eSIM 操作

1. 在“eSIM / 卡片”区域先执行“读取 eSIM”。Profiles 会显示在表单下方；若当前是普通 SIM，会提示没有 eUICC。
2. 添加 Profile：填写 SM-DP+ 地址、模块 IMEI，以及可选的 Matching ID、确认码和 AID，点击“下载 / 添加 Profile”。
3. 等待命令记录显示完成；下载完成后再次点击“读取 eSIM”刷新列表。
4. 删除 Profile：在 Profile 列表中点击“删除”，或在“删除 eSIM Profile”区域填写 ICCID 后提交。
5. 删除通常不可撤销；写入过程中不要拔出模块。

云端 eSIM 操作通过设备代理调用本机 `/api/esim` 接口，需要兼容的实体 eUICC。eSIM 下载是可长达数分钟的同步任务，下载期间设备代理暂停轮询，设备可能短暂显示离线；命令完成并重新轮询后恢复。

### 6.3 版本要求

云端命令需要服务端和设备代理同时升级到 **0.4.0 或更高版本**。0.3.0 起默认强制设备 Ed25519 签名握手与请求签名；旧代理会在握手阶段被拒绝。0.4.0 新增的全自动接管命令需要 0.4.0 代理，旧的 0.3.0 已签名代理仍可执行原有命令，但无法执行接管开关。

迁移期间如需临时允许旧代理接入，可在服务端 `server.json` 中设置：

```json
{
  "allow_legacy_agent": true
}
```

该开关只应在受控迁移窗口使用；已经绑定设备公钥的设备仍拒绝未签名请求。完成服务端与所有代理升级后应关闭它。

### 6.4 云端快捷接管、代理和 Wi-Fi

- 设备信息卡显示主机名、系统、本机界面、Clash 状态、TUN 状态、Wi-Fi 状态、设备签名绑定状态和密钥指纹。
- “快捷接管”区域用带状态标签的 iOS 开关控制全自动接管和 Clash 代理；状态来自设备遥测，命令下发后显示“下发中…”，完成后自动更新。
- 全自动接管命令调用 `/api/auto-takeover`；代理开关调用 `/api/proxy/on|off`。启动 TUN 可能短暂影响云端连接。
- 全自动接管开启时，远程“短信模式”按钮和手动代理停止会被禁用；关闭接管后恢复手动控制。
- “探测 Wi-Fi”命令调用 `/api/wifi/probe`，结果进入命令记录；云端不接收发送到设备的 Wi-Fi 密码。
- 设备丢失密钥或更换主机时，管理员可以调用 `POST /api/devices/{id}/reset-key`（需要管理员会话和 CSRF token）清除绑定的公钥，然后重新握手；更稳妥的报废流程是先停用设备授权。

## 7. 常见问题和处理

### 设备离线或授权失败

1. 查看 `agent.log`，关注 `cloud handshake`、`cleared local license state`、`authorized`、`403`、`405`、`dial tcp`、`context deadline`。
2. 检查设备端 `agent.json` 的 `server_url` 是否为 HTTPS 地址并带正确路径前缀，末尾不要加 `/`。
3. 核对云端设备授权是否启用、是否过期。
4. 核对云端公钥与设备端 `license-public.key` 是否一致；更换公钥后重启本机主服务。
5. 确认服务器时间与设备时钟偏差在合理范围内。

### 签名握手或代理请求被拒绝

- 服务端日志出现 `invalid agent handshake signature`、`invalid agent request signature` 或 `signed agent request required` 时，确认服务端与代理都是 0.4.0 或更高版本；
- 检查 `agent_key_file`（默认在 `license_file` 同目录的 `agent.key`）是否可读、可写，且没有被复制到不同设备；
- 如果设备密钥文件丢失，先停用云端设备授权，再调用 `POST /api/devices/{id}/reset-key`，删除旧 `agent.key` 后重新握手；
- 迁移窗口临时允许旧代理时，服务端 `allow_legacy_agent` 可以设为 `true`；不要在完成升级后继续保留；
- 检查两端时钟偏差是否小于 5 分钟，确认使用新生成的 nonce；不要手工重放旧请求。

### Clash 代理无法启动

1. 在“设备”页确认 `binary_found` 为 true，核心路径为 `C:\ProgramData\DJI4SIM\proxy\mihomo.exe`（或手动配置的路径）。
2. 确认 `config_exists` 为 true，配置中 `allow-lan` 为 `false`，`external-controller` 为环回地址。
3. 查看代理日志尾部；如果 TUN 失败，确认已安装 `wintun.dll` 且进程有管理员/SYSTEM 权限。

### 全自动接管显示“部分接管”或“异常”

- “部分接管”通常表示 4G/SMS 自动模式已就绪，但 Clash 配置或核心不满足条件：查看步骤中的“未配置 Clash”“未启用 TUN”或“未找到 mihomo/Clash 核心”。
- “接管中”或“等待”表示模块正在切换 `usbnet=1` 并重新枚举；等待步骤状态变为完成即可，期间不要反复切换模式。
- 如果模块持续不可读，检查 AT 串口/USB 状态；“异常”步骤会保留最近的错误。
- 关闭全自动接管后再手动处理 USB 模式或停止代理；接管开启时这些手动操作会被有意锁定。
4. 若启动 TUN 后云端掉线，检查配置中是否把云端域名/IP误路由到不可用节点；先在本地或受控窗口操作。

### 探测到主机 Wi-Fi 或无可用 AP

- 当前参考主机没有无线网卡，QDC507 当前固件不支持 `AT+QWIFICFG`，因此“探测 Wi-Fi”会返回不可用；这不是云端的授权或页面问题。
- `hostednetwork` 是旧式 Windows 热点接口，部分 Windows 11 驱动已移除该能力；需要改用带官方 AP 功能的无线网卡或独立 OpenWrt/路由器。

### 日志出现 `405 Method Not Allowed`

如果旧路径已经重定向而设备仍指向旧 `server_url`，Go 客户端可能把 POST 的 301 跟随为 GET，导致代理收到 405。应将 `agent.json` 的 `server_url` 改为当前路径，或让旧路径使用 308 保留 POST；不要使用 301。

### 本机页面没有电话或 eSIM 入口

- 本机电话页和 eSIM/卡片页位于本机控制台 `http://127.0.0.1:7575` 的顶部导航；云端控制台现在也提供“电话”和“eSIM / 卡片”表单，但需要新版服务端和代理。
- 如果窗口仍显示旧版本页面，确认已安装当前代码对应的二进制并刷新页面。
- eSIM 面板在未检测到 eUICC 时会隐藏；普通 SIM 不出现 Profile 删除项是预期行为。

### eSIM 页面提示“未发现任何 eUICC”

检查卡槽中是否为兼容的实体 eUICC/eSIM 卡，以及模块是否通过 AT/APDU 接管到卡片。普通 SIM 无法执行 eSIM Profile 操作。

### 电话页面没有可用语音

QDC507 原厂固件的语音音频输出未通过 AT 暴露。电话页只实现控制层，不能替代外部语音运行时，详见 [KNOWN-ISSUES.md](KNOWN-ISSUES.md)。

### 云端 401 / 403 / 404 / 502

- `401`：代理 token 无效或管理员会话过期。
- `403`：设备未授权、授权停用/过期、CSRF 校验失败。
- `404`：反向代理路径改写错误或 `server_url` 缺少/重复路径前缀。
- `405`：检查 POST 重定向，优先使用 308 或直接访问当前路径。
- `502`：服务端未监听、反向代理地址错误或服务端未运行。

## 8. 数据、安全与隐私

- 公开仓库不包含真实部署数据。不要上传 `server.json`、`agent.json`、`agent.key`、`bootstrap.json`、`state.json`、`auto-takeover.json`、license 私钥、Clash 配置/订阅、token 或真实设备日志。
- 本机页面默认只监听 `127.0.0.1:7575`；非环回监听必须显式使用 `-allow-lan`，且会降低安全性。页面没有登录机制，仍属于本机管理员信任模型。
- 本机请求会检查 Host/Origin/Sec-Fetch-Site，并启用 CSP；不要通过隧道或端口映射把本机 API 暴露出去。
- 启用云端代理后，状态、SIM/号码相关信息、短信缓存、设备信息、网络、代理和流量遥测会发送到配置的云服务端。云服务端必须通过 HTTPS 暴露，并限制管理员访问。
- 0.3.0 起默认要求设备 Ed25519 签名握手及请求签名；`agent_token` 不能单独冒充已绑定设备。签名密钥和 `agent.key` 需要按机密文件保护。
- 运行 `deploy/windows/Harden-Windows-Firewall.ps1` 或 `deploy/linux/harden-firewall.sh`，并保持 `secure_cookies`、HTTPS/TLS 和代理 controller 环回限制。
- 发布日志、截图或 Issue 前，隐藏 IMEI、ICCID、EID、IMSI、手机号、验证码、域名、agent token、代理节点凭据和 Clash 配置。
- 许可证和版权说明见 [LICENSE](../LICENSE)、[COPYRIGHT](../COPYRIGHT) 和 [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md)。
