# DJI/Baiwang QDC507 固件逆向与 WiFi 可行性评估

评估对象：`Baiwang QDC507`，固件 `QDC507GLEFM21_01.001.02.004`，USB `2c7c:0125`，主机 Windows 10 x64。

本评估由 **云桥信息技术工作室** 为当前 Windows/DJI 验证项目整理。

## 1. 结论摘要

1. **当前模块和当前主机都没有可用的 WiFi 硬件。** 在固件里加入 WiFi 代码不能凭空产生射频硬件。
2. 在当前固件/硬件上，`AT+QWIFICFG` 等 WiFi AT 命令返回 `ERROR`，不能通过 AT 开启 STA 或 AP。
3. EG25-G 平台的 WiFi 需要外接 FC20/FC21 类 WLAN 模块（SDIO 接口），本 QDC507 模块/USB 口没有暴露这种 WLAN 能力。
4. 对 QDC507 做固件提取、反编译、修改、重刷，技术上存在路径，但**用于当前项目继续开发 WiFi 的性价比很低**；且存在签名校验、变砖、IMEI/射频校准和 DJI 定制功能丢失风险。
5. 本项目已经实现的“云端授权 + 设备码 + 握手 + 本机功能门禁”是**主机/应用层**方案，不等同于基带固件层面不可绕过的数据面授权。

## 2. 现场证据

模块身份：

```text
ATI
Baiwang
QDC507
Revision: QDC507GLEFM21
```

WiFi 能力探测（均返回 ERROR）：

```text
AT+QWIFICFG?
AT+QWIFICFG=?
AT+QWIFICFG="version"
AT+QCFG="wifi"
AT+QWLAN?
AT+QWFW?
```

主机网络硬件：

- `Realtek Gaming 2.5GbE Family Controller`（有线）
- `Quectel ECM Adapter`（4G USB 网卡）
- 无 WLAN 适配器、无 WLAN 驱动接口，`WlanSvc` 未运行。
- `netsh wlan show interfaces` 报告没有无线接口；`netsh wlan start hostednetwork` 返回无法启动。

工作区内未发现任何 QDC507 固件包、NAND dump、EDL/firehose 镜像；`quectel-eg25g-20.0.65.5.zip` 是 Windows USB 驱动包，不是模块固件。

## 3. WiFi 硬件与固件事实

- Quectel 的 EG25-G 硬件设计提供 SDIO 3.0 WLAN 接口，但 WLAN 射频由外部 FC20/FC21 系列模块完成；EG25-G 本身不是集成 WiFi 的 AP 芯片。参考 [EG25-G Hardware Design](https://quectel.com/content/uploads/2024/04/Quectel_EG25-G_Hardware_Design_V1.5.pdf)。
- Quectel 的 EC2x/EG25-G WiFi Application Note 使用 `AT+QWIFICFG` 控制 STA/AP/扫描等；当前 QDC507 不支持这些命令。参考 [EG25-G Wi-Fi Application Note](https://quectel.com/content/uploads/2024/02/Quectel_EC2x_SeriesEG25-G_Wi-Fi_Application_Note_V1.2-1-4.pdf)。
- Quectel 论坛明确说明 `QDC507GLEFM21` 不是 Quectel 开发的版本，需要联系 DJI/Baiwang 供应商；标准 EG25-G 固件不能直接保证兼容。参考 [Quectel 论坛：Firmware request for EG25G-QDC507](https://forums.quectel.com/t/firmware-request-for-eg25g-qdc507/58093/19)。
- 更高版本的 EG25-G 标准固件曾被讨论启用 Secure Boot；本机的 `AT+QCFG="secbootstat"` 不支持，无法通过 AT 确认本模块的签名状态。参考 [Quectel 论坛：EG25G firmware/secure boot 讨论](https://forums.quectel.com/t/latest-firmware-for-eg25g-eg25ggbr07a08m2g/27257/119)。

因此，当前要“连接 WiFi / 开启 WiFi”必须二选一：

1. 在 Windows 主机上插入一个受支持的 USB WiFi 网卡（客户端连接 + Windows 移动热点/承载网络能力）；或
2. 换用带 WiFi AP 的 OpenWrt 路由器/小主机，或使用带 FC20/FC21 WLAN 接口的 EG25-G 硬件设计。

## 4. 固件逆向/反编译可行性

| 目标 | 可行性 | 说明 |
| --- | --- | --- |
| 取得 QDC507 完整固件 dump | 中低 | 需要 EDL/9008 或 JTAG/NAND 级访问，且需要可用 firehose loader；当前没有现成固件包。 |
| 反编译 modem 用户态/AMSS 代码 | 中 | MDM9607 类基带固件体积大、无源码符号；静态分析可以做，但恢复可维护源码不现实。 |
| 修改固件后重新刷入 | 低-中 | 取决于 Secure Boot 与签名链；标准 EG25-G 新固件已出现 Secure Boot，QDC507 状态未确认。即使能刷，也存在变砖、IMEI/校准丢失和 DJI 功能失效风险。 |
| 通过固件增加 WiFi | 不可行 | 没有 WLAN 射频/FC20/FC21 模块；代码不能创造硬件。 |
| 通过固件增加授权/锁定 | 高风险 | 需要修改并重新签名基带固件；现有主机/云端授权更易维护。 |
| 换标准 EG25-G 固件以启用标准功能 | 低-中 | 硬件配置、定制引脚、签名、运营商/NV 分区都可能不兼容；Quectel 对定制版本不做支持。 |

**结论**：如果目的是让当前 DJI 模块获得 WiFi，固件逆向不是正确路线；如果目的是研究 DJI 定制行为或替换为标准 EG25-G 固件，则需要先取得完整 dump、确认 Secure Boot、准备备用模块和恢复路径，进行专项可行性实验，不能在生产设备上直接试。

## 5. 授权系统边界

当前已落地的授权方案：

- 服务器按 **设备码（模块 IMEI）** 维护授权记录；
- 设备开机后代理主动向服务器 `/api/agent/handshake` 握手；
- 服务器用 Ed25519 私钥签发短期授权 token，由主程序用公钥验证；
- 未授权、被停用、已过期或握手失败时，主机控制服务只放行上网相关接口；
- 云端不向未授权/未成功握手的设备下发管理命令。

这条链路的强制点是 Windows 主机软件与云服务，**不是模块的基带数据面**。具备本机管理员权限、物理 AT 访问或刷机能力的人仍可绕过主机层门禁。若产品要求“无论怎么连接模块都只能上网”，需要专用受控网关/固件和数据面策略，并把 SIM/模块放在受控设备内；仅靠修改 Quectel 模块固件也不是风险最低的方案。

## 6. 建议

1. 保留 QDC507 作为 4G WAN 和本项目的验证模块；不要在当前唯一模块上做未验证的固件刷写。
2. WiFi 连接与热点使用 **USB WiFi 网卡**（Windows 驱动支持 STA/AP）或换用带 WiFi 的 OpenWrt 设备。
3. 授权继续采用已实现的云端白名单 + 每设备 Ed25519 签名握手（0.3.0 引入，当前 1.1.0）+ HTTPS + 本机功能门禁；防火墙、`allow_legacy_agent` 关闭、审计和主机加固应作为部署基线。
4. Clash 代理作为可选网络能力实现，但其 TUN 路径需要真实订阅与隔离主机验收；WiFi AP 在当前 QDC507 硬件上仍不可用。
5. 如果后续必须做固件工作，先单独采购一台同版本 QDC507 并完成 EDL/NAND 备份，再评估 Secure Boot 与恢复链；不要直接在现网验证模块上尝试。
