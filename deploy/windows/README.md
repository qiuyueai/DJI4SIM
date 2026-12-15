# Windows 部署文件

这些脚本与主程序放在同一个安装目录，程序二进制位于 `bin/`：

```text
C:\Program Files\DJI4SIM\
  bin\dji4sim.exe
  bin\dji4sim-cloud.exe
  bin\dji4sim-agent.exe
  dji4sim.ps1 / dji4sim.cmd
  dji4sim-cloud.ps1 / dji4sim-cloud.cmd
```

首次部署将 `dji4sim.cmd install-autostart` 和 `dji4sim-cloud.cmd install-autostart` 分别运行一次，注册计划任务。配置文件和日志默认位于 `C:\ProgramData\DJI4SIM\cloud`。代理设备签名私钥为同目录的 `agent.key`。

`agent.json.example` 仅作字段示例；实际配置应由云端 `agent-config` 生成，或在首次初始化后手动填写。

安全加固：

```powershell
.\Harden-Windows-Firewall.ps1
```

该脚本阻止本地控制台/云端/Clash 端口的入站访问。Clash 核心由仓库 `scripts/install-clash-windows.ps1` 安装，配置示例位于 `deploy/clash/`。
