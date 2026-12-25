# HomeLab OS v3

基于 [imetn/homelab-os](https://github.com/imetn/homelab-os) 演进而来的自托管**全栈 Homelab 统一控制面（Whole-Homelab Control Plane）**。用一个零外部数据库的 Go Hub 网关程序 + 内嵌 React 19 控制台，搭配双活 Go Spoke、纯 Go 命令行工具 `hl`、macOS 菜单栏伴侣和原生 40 工具 AI MCP 网关，在一个控制面里统一观测与受控运维 OpenWrt、Linux、macOS、Windows、K3s、双 NAS 与多路出口。

中文 | [English](README.en.md)

![电脑和手机上的概览页，图中均为虚构数据](docs/images/overview-zh.png)

## 架构总览

```text
  Web Console (React 19)    hl CLI (14 subcmds)    HomelabBar (macOS)    AI MCP Clients (40 tools)
            \                       |                      |                       /
             +----------------------+----------------------+----------------------+
                                                   |
                                           HTTPS / JSON-RPC
                                                   v
                +-------------------------------------------------------------------+
                |  HomelabOS Hub (Go single binary on OpenWrt / Linux gateway)      |
                |  - ActionBus (L0 / L1 / L2 allowlist + scoped tokens + audit)     |
                |  - Live Telemetry + 24h Ring History (zero DB, JSON state)        |
                |  - Gateway Network / nftables / Proxy / Guardian Rollback (:4443) |
                +-------------------------------------------------------------------+
                                                   |
                                   Priority Failover Poll / Push
                                                   v
                     +-----------------------------+-----------------------------+
                     |  Primary Spoke (P10)        |  Secondary Spoke (P20)      |
                     |  homelab-spoke (flock)      |  homelab-spoke (flock)      |
                     +-----------------------------+-----------------------------+
                                                   |
               +----------------+------------------+------------------+---------------+
               |                |                  |                  |               |
               v                v                  v                  v               v
         OpenWrt Routers   Linux & VPS        macOS Hosts       Windows Hosts    K3s & Dual NAS
        (opkg/uci/init.d) (systemd/apt/dnf)  (launchctl/pmset/  (PowerShell      (k3s/Longhorn/
                                              brew/AppleSMC)     UTF-8/WSL2)      Velero/fnos-cli)
```

## 核心组成

- **Go Hub 网关核心**：单二进制 + 内嵌 React 19 Web UI，部署在 OpenWrt 或 Linux 网关上，无外部数据库依赖；网络变更先备份再应用，未确认由独立守护进程自动回滚，并保留 `:4443` 救援页。
- **双活无状态 Go Spoke（`homelab-spoke`）**：轻量边缘执行守护进程，基于 `flock` 单实例防重与优先级主备接管，并发采集跨平台遥测并执行 ActionBus 下发的 L0/L1/L2 动作。
- **四平台原生运维（4-OS Native Ops）**：
  - **OpenWrt**：`logread` 日志、`/etc/init.d` 服务控制、`opkg` 可更新检查、脱敏 `uci` 巡检。
  - **Linux / VPS / NAS**：`journalctl` 日志、`systemctl` 启停重启、`apt`/`dnf` 更新与发行版信息。
  - **macOS**：`~/Library/Logs` 与 `log show`、`launchctl kickstart`（仅限用户 LaunchAgent）、`brew outdated`、`pmset` 电源状态与 AppleSMC 硬件温控。
  - **Windows**：UTF-8 / UTF-16LE `-EncodedCommand` PowerShell 执行、`Get-WinEvent` 日志、Windows 服务控制、WSL2 实例状态与系统信息。
- **统一纯 Go CLI（`hl`）**：14 个子命令（`status`、`ls`、`ps`、`logs`、`svc`、`os`、`power`、`egress`、`k3s`、`nas`、`thermal`、`ai`、`run`、`history`），支持对齐表格与 `--json` 脚本/AI 输出，以及本地 L2 `--confirm` 闸门。
- **原生 40 工具 AI MCP 网关（`/mcp`）**：标准 JSON-RPC 2.0，支持作用域令牌（Read / Ops）、L0/L1/L2 权限分级与全链路 ActionBus 审计日志，详见 [`docs/AI_ADAPTATION.md`](docs/AI_ADAPTATION.md)。
- **全量基础设施观测模块**：
  - **整机总控（Command Center）**：实时健康分、根因诊断建议、24 小时多指标趋势（温度 / 负载 / 内存 / 延迟）与一键控制面动作。
  - **机器矩阵（Machine Matrix）**：卡片视图 + 可排序排行表 + 单机专属状态页（服务列表、实时日志面板、二段确认重启、OS 原生巡检、`always-on` / `on-demand` 电源模式与本机工作站页）。
  - **K3s 容器与存储**：节点/命名空间/异常 Pod 诊断、Pod 日志、Longhorn 分布式卷、Velero 备份状态与白名单滚动重启。
  - **双 NAS 与存储中心**：对接 `fnos-cli` 展示存储池/RAID、单盘 SMART 健康、Docker 容器控制、应用更新与 AI 记忆服务探活。
  - **出口情报与多路分流（Egress Lab）**：三路出口纯净度画像、AI 服务分流探测、WebRTC 泄露检测、sing-box / Mihomo 节点快切与 VPS 维护台账。
  - **知识库与记忆库遥测**：只读聚合展示 QMD、LanceDB、Qdrant 与 memfw 计数与健康状态（不传输私密正文）。
  - **macOS 菜单栏伴侣（`macos/HomelabBar`）**：原生 SwiftUI 菜单栏常驻应用，快速查看全网态势与打开控制台。

## 快速开始

完整部署、配置与回滚步骤见 [`docs/INSTALL.md`](docs/INSTALL.md) 和 [`agent/SITE_CONFIG.md`](agent/SITE_CONFIG.md)。

### 1. 部署 Hub（OpenWrt / Linux 网关）

```bash
# 准备 site.json（按实际网络填写，仅用保留示例值提交到 Git）
cp agent/site.example.json agent/site.json

# 构建前端并打包部署到网关
pnpm install && pnpm build
./deploy/deploy-from-mac.sh router-primary
```

### 2. 启动双活 Spoke（macOS / Linux 控制端）

```bash
cd agent
go build -o ~/bin/homelab-spoke ./cmd/homelab-spoke

# 通过 ~/.config/homelab-os/mcp.env 配置 Hub 地址与令牌
# HOMELAB_MCP_URL=https://hub.example.ts.net:8443/mcp
# HOMELAB_API_TOKEN=<scoped-token>
~/bin/homelab-spoke --spoke-id mac-mini --priority 10
```

### 3. 安装并使用 `hl` CLI

```bash
cd agent
go build -o ~/bin/hl ./cmd/hl

hl status
hl ls --group k3s --sort load
hl ps k3s-01
hl logs k3s-01 k3s -n 20
hl os win-box wsl
hl os mac-mini pmset
hl egress --json
```

### 4. 构建 macOS 菜单栏伴侣（可选）

```bash
cd macos/HomelabBar
./build-app.sh
```

### 5. 接入 AI MCP 客户端（40 工具）

在支持 Streamable HTTP MCP 的客户端中配置 `/mcp` 端点与作用域令牌（详见 [`docs/AI_ADAPTATION.md`](docs/AI_ADAPTATION.md)）：

```json
{
  "mcpServers": {
    "homelab-os": {
      "url": "https://hub.example.ts.net:8443/mcp",
      "headers": {
        "Authorization": "Bearer YOUR_SCOPED_TOKEN"
      }
    }
  }
}
```

## 安全与运维护栏

- **三层权限分级**：`L0`（只读查询）、`L1`（受控可逆操作，如非关键服务重启、温控策略、容器启停）、`L2`（高危操作如远程重启，强制校验 `confirm: true` 与命令行 `--confirm`）。
- **关键服务硬阻断**：控制面与 Spoke 双端强制保护 `sshd`、`ssh`、`tailscaled`、`tailscale`、`dropbear`、`dnsmasq`、`network`、`winmgmt`、`rpcss`、`systemd-*` 及所有 macOS `com.apple.*` 系统服务，防止远程失联。
- **主机隔离与最小暴露**：支持按策略硬隔离指定高敏主机；Hub 仅部署在局域网或可信 Tailscale VPN 内，严禁直接暴露到公网。详见 [`SECURITY.md`](SECURITY.md)。
- **独立守护回滚**：网关网络改动均通过备份-应用-确认事务，超时未确认由独立进程自动回滚，`:4443` 救援页始终可用。

## 开发与测试

```bash
pnpm install
pnpm dev          # 启动前端开发服务器
pnpm lint         # ESLint 检查
pnpm test         # 运行全部前端架构/i18n/卫生测试 + Go 全量测试
pnpm build        # TypeScript 类型检查 + 生产构建
```

目录结构、代码约定与提交流程见 [`CONTRIBUTING.md`](CONTRIBUTING.md)。

## 许可证与致谢

- 许可证：[MITNC-1.0](LICENSE)（MIT + NO CLAUDE）。版权所有 (c) 2026 HomeLab OS contributors。条款与 MIT 相近，可使用、修改、分发和商用，须保留许可证全文；不授权给 Anthropic 及其关联方。你自己使用 AI 编程工具安装和修改本项目不受限制。它属于源码可用许可证，不是 OSI 认可的开源许可证。
- 上游致谢：本项目基于 [`imetn/homelab-os`](https://github.com/imetn/homelab-os) 持续演进，并沿用其网关核心、事务回滚与前端设计体系。
- 第三方组件：包含 [Liquid Glass UI](vendor/liquid-glass)（MIT）和 Natural Earth 地图数据（公有领域）。产品名称与标志归各自所有者，仅用于识别。
