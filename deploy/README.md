# DJI4SIM 全新部署模板

本目录只包含部署模板，不包含任何真实服务器、设备、管理员口令、agent token、授权私钥或部署状态。

## 1. 云端初始化

1. 安装 `dji4sim-cloud` 二进制，创建 `dji4sim` 系统用户和目录。
2. 执行初始化，生成新的管理员口令、agent token 和 Ed25519 授权密钥：

   ```bash
   sudo install -d -o dji4sim -g dji4sim /etc/dji4sim-cloud /var/lib/dji4sim-cloud
   sudo -u dji4sim /usr/local/bin/dji4sim-cloud init \
     -config /etc/dji4sim-cloud/server.json \
     -listen 127.0.0.1:8090 \
     -data-dir /var/lib/dji4sim-cloud \
     -log-file /var/lib/dji4sim-cloud/cloud.log
   ```

   保存初始化打印的口令和 `bootstrap.json` 信息，完成管理员口令设置后删除 bootstrap 文件。

3. 安装 systemd 单元（见 `linux/dji4sim-cloud.service`），安装并配置 HTTPS 反向代理。最简单的方式是使用独立子域名，例如：

   ```text
   https://dji4sim.example.com
   ```

   `linux/nginx-dji4sim.conf.example` 和 `linux/Caddyfile.example` 是通用模板。

4. 执行防火墙加固（只放行 SSH、80、443，阻止 8080/8090/7890/9090 等入站）：

   ```bash
   sudo env SSH_PORT=22 bash ./linux/harden-firewall.sh
   ```

5. 不要将 `/etc/dji4sim-cloud/server.json`、`/var/lib/dji4sim-cloud/`、授权私钥或 bootstrap 文件提交到公开仓库。`init` 生成的新配置默认启用 `secure_cookies`，并要求签名代理；旧代理迁移只能临时设置 `allow_legacy_agent: true`。

## 2. 设备代理

Windows 设备使用 `windows/agent.json.example`，Linux 设备使用 `linux/agent.json.example`。将示例中的服务端地址和 token 替换为新部署生成的值。

```bash
dji4sim-cloud agent-config \
  -config /etc/dji4sim-cloud/server.json \
  -out /tmp/agent.json \
  -server-url https://dji4sim.example.com \
  -device-id dji-device-001
```

将生成的配置文件放到设备上，不要把真实 token 发到公开 Issue 或提交到仓库。

设备第一次成功授权握手后会生成 `agent.key`（默认与 `license_file` 同目录），也可通过 `-agent-key-file` 指定。它是设备签名私钥：不要删除、不要跨设备复制、不要上传。当前 1.0.0 服务端继续默认拒绝未签名代理。

## 3. Windows 主机

`windows/` 包含 `dji4sim.ps1/.cmd` 和 `dji4sim-cloud.ps1/.cmd`。构建后将二进制放入安装目录的 `bin/`，脚本放在同一安装目录，再按 `README-Windows.md` 操作。

Windows 主机另有两个可选加固脚本：

```powershell
& .\windows\Harden-Windows-Firewall.ps1
& .\scripts\install-clash-windows.ps1
```

防火墙脚本阻止本地服务端口入站；Clash 脚本会下载并校验 mihomo 与 Wintun，配置示例在 `clash/config.example.yaml`。
如果 Windows 防火墙服务 `MpsSvc` 被禁用，先确认远程管理端口，再给防火墙脚本追加 `-EnableFirewall`。

## 4. 首次授权

设备启动后，代理会以设备码（优先模块 IMEI）向云端握手。管理员在云端“设备授权”里启用该设备码；未授权时，本机只保留状态/网络功能。

## 5. 安全要求

- 首次部署必须生成新的管理员口令、agent token 和授权密钥；
- 反向代理必须使用 HTTPS；
- 服务端默认要求设备 Ed25519 签名握手和请求签名；不要长期打开 `allow_legacy_agent`；
- `agent.key`、`server.json`、Clash 订阅/配置和日志均按机密文件保护；
- 旧路径重定向必须使用 308 保留 POST，不要使用 301；
- 运行 Windows/Linux 防火墙加固脚本，并限制 SSH/管理面板来源；
- 日志、截图和 Issue 中不要带真实手机号、IMEI、ICCID、EID、IP、域名、token、agent_key 或授权私钥。
