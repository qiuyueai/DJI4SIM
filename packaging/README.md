# DJI4SIM for macOS（Apple Silicon）

适用于搭载 Apple M 系列芯片的 Mac，以及大疆一代 4G 模块（USB `2ca3:4006`）。

## 安装（推荐）

1. 将下载的 ZIP 完整解压，不要只单独拖出其中某个文件。
2. 打开“终端”，输入 `cd `（后面留一个空格），把解压得到的文件夹拖入终端，然后按回车。
3. 执行一次安装命令：

   ```sh
   ./install
   ```

   安装过程可能要求输入 Mac 管理员密码。输入密码时终端不会显示圆点或星号，这是正常现象。

安装完成后，可以在终端的任意目录执行：

```sh
dji4sim start
```

程序会自动打开 `http://127.0.0.1:7575`。启动程序的终端需要保持打开；按 `Control+C` 即可停止。

也可以在另一个终端的任意目录执行：

```sh
dji4sim stop
```

## 免安装使用

如果不想安装，也可以一直保留解压后的文件夹，在该目录执行：

   ```sh
   ./dji4sim start
   ```

## 常用命令

```sh
dji4sim status       # 查看状态
dji4sim logs         # 查看实时日志
dji4sim open         # 重新打开管理网页
dji4sim start --demo # 不连接硬件，打开演示界面
```

## macOS 阻止打开时

本软件目前没有 Apple Developer ID 签名。首次启动如果被 macOS 阻止，请打开“系统设置 → 隐私与安全性”，确认仍要打开。

如果系统仍提示文件损坏，可在当前目录执行：

```sh
xattr -dr com.apple.quarantine ./dji4sim ./bin ./lib
./dji4sim start
```

请只对从可信发布页面下载并核对过 SHA-256 的文件执行该命令。

## 日志

程序日志保存在：

```text
~/Library/Logs/DJI4SIM/dji4sim.log
```

终端只显示启动、停止和错误摘要，不会持续刷出底层 USB 日志。

## Clash 代理

发行包已内置 mihomo 核心，无需另行安装。打开“设备”页上传 Clash/mihomo YAML 配置后即可启动代理；示例配置在解压目录的 proxy/config.example.yaml。

## 当前限制

- 支持 macOS 13 Ventura 至 macOS 26 Tahoe；当前发行包仅支持 Apple Silicon，不支持 Intel Mac。
- 仅监听本机地址，局域网中的其他设备无法直接访问管理网页。
- 本项目为非官方工具，与 DJI、Quectel、运营商及 eSIM 卡片厂商无隶属或授权关系。
- 使用短信、蜂窝数据和 eSIM 前，请确认运营商资费、漫游规则及当地法律要求。

## 版权与许可

DJI4SIM 由 **云桥信息技术工作室** 维护。DJI4SIM 的新增与修改部分：

```text
Copyright (C) 2026 云桥信息技术工作室
Required Notice: Copyright 2026 云桥信息技术工作室 (DJI4SIM modifications)
```

项目基于 DJOneHub / VoHive 演进，原始代码保留原版权，并继续按 PolyForm Noncommercial License 1.0.0 发布。完整说明见发行包内的 `LICENSE`、`COPYRIGHT` 和 `THIRD_PARTY_NOTICES.md`。
