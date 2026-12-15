# Clash / mihomo 源头代理

DJI4SIM 的“设备”页支持托管一个外部 mihomo（Clash.Meta）核心。代理只有在本地配置了核心与 YAML 配置后才能启用；关闭开关会终止该进程。

## Windows 安装核心

以管理员 PowerShell 运行：

```powershell
.\scripts\install-clash-windows.ps1
```

脚本会下载并校验：

- mihomo Windows amd64 核心；
- Wintun 驱动 DLL（TUN 模式需要）。

并安装到：

```text
C:\ProgramData\DJI4SIM\proxy\mihomo.exe
C:\ProgramData\DJI4SIM\proxy\wintun.dll
C:\ProgramData\DJI4SIM\proxy\config.yaml
```

也可以手动把 `mihomo.exe` 和 `wintun.dll` 放到该目录。

## 配置

1. 在“设备”页上传一份 Clash/mihomo YAML 配置，或编辑 `C:\ProgramData\DJI4SIM\proxy\config.yaml`。
2. 配置必须保持：

   ```yaml
   allow-lan: false
   external-controller: 127.0.0.1:9090
   ```

   管理器会拒绝 `allow-lan: true` 或非环回的 `external-controller`。
3. 使用 TUN 模式时配置需包含：

   ```yaml
   tun:
     enable: true
     stack: system
     auto-route: true
     auto-detect-interface: true
   ```

   这样才能接管主机网络栈流量，即“源头级”代理。未启用 TUN 时只会开放本地 mixed-port，不能保证所有程序都走代理。
4. 不要把真实订阅、密码、token 或私钥提交到仓库或 Issue。生产环境应限制 `C:\ProgramData\DJI4SIM\proxy` 的 ACL。

`config.example.yaml` 是可启动的默认直连示例（`PROXY` 组默认选择 `DIRECT`）。替换 `proxies` 中的示例节点后，在 Clash 控制 API/其他客户端中切换代理组，或改写配置中的组选择。

## 开关和远程控制

- 本地：`设备`页的“启动代理 / 停止代理”。
- 云端：“远程操作”里的“启动 Clash 代理 / 停止 Clash 代理 / 读取 Clash 状态”。
- 启用后，`/api/device-info` 会向云端上报代理运行状态、TUN 配置状态和日志尾部。

TUN 会改变主机默认路由，可能短暂影响云端管理连接。建议在本地或受控维护窗口启用，并确认配置中的代理节点可用。
