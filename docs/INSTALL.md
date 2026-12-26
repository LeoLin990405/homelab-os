# 安装与部署指南（HomelabOS v3）

中文 | [English](INSTALL.en.md)

HomelabOS v3 由四个可按需组合的组件构成：

1. **Hub 控制面**（`homelab-agent` + `homelab-guardian`）：单二进制 Go 服务 + 内嵌 React 19 Web 控制台，运行在 OpenWrt / Linux 网关（x86-64 / arm64），零外部数据库，自带 `:4443` 守护回滚。
2. **双活 Go Spoke 节点守护进程**（`homelab-spoke`）：轻量无状态边缘代理（`flock` 单实例锁 + 优先级主备故障转移），采集多 OS（Linux / OpenWrt / macOS / Windows）遥测并执行 ActionBus 动作。
3. **统一纯 Go 控制面 CLI**（`hl`）：20 个子命令覆盖整网状态、4-OS 原生运维、内存/存储治理、AI 诊断、K3s、NAS、温控与出口审计，同时支持终端表格与 `--json`。
4. **macOS 菜单栏伴侣**（`macos/HomelabBar`，可选）：原生 SwiftUI 菜单栏状态面板。

---

## 环境要求

构建机需要：
- **Go 1.26+**
- **Node.js 26+** 与 **pnpm**
- **python3**
- 已配置到网关 `root` 的 SSH 密钥登录

---

## 1. 部署 Hub（OpenWrt / Linux 网关）

### 1.1 准备持久化目录与 `site.json`

在网关上准备持久化目录（示例使用 `/mnt/nvme-docker/apps/hl-home`，也可用 `/overlay/apps/hl-home` 等挂载路径）：

```sh
ssh root@router-primary mkdir -p /mnt/nvme-docker/apps/hl-home
```

从合成模板生成你的 `site.json`（参见 [site.example.json](../agent/site.example.json) 与 [配置参考](../agent/SITE_CONFIG.md)）：

```sh
cp agent/site.example.json site.json    # 按实际拓扑编辑；site.json 已被 .gitignore 忽略
scp -O site.json root@router-primary:/mnt/nvme-docker/apps/hl-home/
ssh root@router-primary chmod 600 /mnt/nvme-docker/apps/hl-home/site.json
```

### 1.2 首次安装与初始化管理密码

```sh
pnpm install --frozen-lockfile
./deploy/deploy-from-mac.sh router-primary --init
```

安装脚本会自动完成：
- 运行前端与 Go 测试并构建前端静态资源与目标架构二进制（`GOOS=linux`，支持 `amd64` / `arm64`）；
- 安装 `procd`（OpenWrt `/etc/init.d/homelab-agent`、`/etc/init.d/homelab-guardian`）或 `systemd` 服务，并启用 `:4443` 独立救援与自动回滚守护；
- 交互式初始化管理员密码（写入 `<DataDir>/auth.json`，权限 `0600`）。

如需自定义安装路径，在每次部署命令前显式指定 `HL_APP_DIR` 和 `HL_DATA_MOUNT`：

```sh
HL_DATA_MOUNT=/overlay HL_APP_DIR=/overlay/apps/hl-home \
  ./deploy/deploy-from-mac.sh router-primary --init
```

### 1.3 开启 HTTPS（Caddy / Tailscale HTTPS）

**方式 A：网关本地 Caddy TLS**

在网关的 `<HL_APP_DIR>/deploy` 目录中复制 `.env.example` 为 `.env`，填入域名、网关 IP 与 `HL_PROXY_SECRET` 后启动：

```sh
docker compose up -d caddy-tls
```

**方式 B：Tailscale HTTPS（推荐用于跨网安全访问）**

在运行 Tailscale 的网关上使用 `tailscale serve` 将 Hub 暴露为受信任的 Tailscale HTTPS 端点（例如 `https://hub.example.ts.net:8443`），并在 `site.json` 的 `allowedHosts` 中加入该域名。

---

## 2. 创建控制面 API Token 与共享环境文件

登录 Web 控制台，进入 **设置 -> AI 与 API**（需要重新输入管理员密码）：

1. 开启 **MCP 网关**（如需要 AI 助手接入）。
2. 按最小权限原则签发 Token：
   - **Spoke Token**：授予 `spoke` 权限，仅用于 Spoke 上报遥测和轮询 ActionBus。
   - **CLI / AI 运维 Token**：授予 `read` + `ops`（如需注册服务可加 `registry:write`）。

在运行 `homelab-spoke` 和 `hl` 的主机上创建 `~/.config/homelab-os/mcp.env`（`chmod 600`）：

```sh
mkdir -p ~/.config/homelab-os
cat > ~/.config/homelab-os/mcp.env <<'EOF'
HOMELAB_HUB_URL="https://hub.example.ts.net:8443"
HOMELAB_MCP_URL="https://hub.example.ts.net:8443/mcp"
HOMELAB_API_TOKEN="hlos_tok_replace_with_issued_token"
# 可选：fnOS NAS profiles（逗号分隔）
# HOMELAB_FNOS_PROFILES="nas-primary,nas-backup"
EOF
chmod 600 ~/.config/homelab-os/mcp.env
```

---

## 3. 部署双活 Go Spoke（`homelab-spoke`）

`homelab-spoke` 自动探测本机能力（`fnos`、`k3s`、`thermal`、`ops`、`knowledge`），通过 `flock` 保证单实例运行，并按 `--priority`（数值越小优先级越高，如主节点 `10`、备节点 `50`）实现无状态双活主备故障转移。

### 3.1 编译二进制

```sh
cd agent
# macOS Apple Silicon
GOOS=darwin GOARCH=arm64 go build -o ~/bin/homelab-spoke ./cmd/homelab-spoke

# Linux x86-64
GOOS=linux GOARCH=amd64 go build -o ./homelab-spoke-linux ./cmd/homelab-spoke
```

先单次探测验证连通性与遥测上报：

```sh
~/bin/homelab-spoke --spoke-id mac-mini --priority 10 --once
```

### 3.2 macOS 常驻（`launchd`）

在 24×7 主 Spoke（如 `mac-mini`，`--priority 10`）与交互备 Spoke（如 `mac-pro`，`--priority 50`）分别安装用户级 LaunchAgent `~/Library/LaunchAgents/com.homelabos.spoke.plist`：

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.homelabos.spoke</string>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/sh</string>
    <string>-c</string>
    <string>exec "$HOME/bin/homelab-spoke" --spoke-id mac-mini --priority 10 --interval 60</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/tmp/homelab-spoke.out.log</string>
  <key>StandardErrorPath</key>
  <string>/tmp/homelab-spoke.err.log</string>
</dict>
</plist>
```

加载并启动：

```sh
launchctl bootstrap "gui/$(id -u)" ~/Library/LaunchAgents/com.homelabos.spoke.plist
launchctl kickstart -k "gui/$(id -u)/com.homelabos.spoke"
```

### 3.3 Linux 常驻（`systemd`）

```ini
[Unit]
Description=HomelabOS v3 Spoke Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=%h/.config/homelab-os/mcp.env
ExecStart=%h/bin/homelab-spoke --spoke-id k3s-01 --priority 20 --interval 60
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now homelab-spoke.service
```

> 跨主机原生运维（`machine.services`、`machine.service_logs`、`machine.service_control`、`machine.os_inspect`、`machine.power`）通过 Hub 下发的 `SpokePolicy`（源自网关 `site.json` 的 `controlPlane` 与 `fleetNodes` 中的 `sshAlias`/`os`/`sweep` 字段）结合 Spoke 本机 `~/.ssh/config` 别名执行，仓库源码中零硬编码主机名、IP 或凭据；也可通过 `HOMELAB_BLOCKED_HOSTS`、`HOMELAB_SWEEP_HOSTS`、`HOMELAB_NAS_PROFILES`、`HOMELAB_KNOWLEDGE_HOST` 环境变量提供本地兜底。

---

## 4. 安装统一纯 Go CLI（`hl`）

### 4.1 编译与安装

```sh
cd agent
go build -o ~/bin/hl ./cmd/hl
~/bin/hl --help
```

`hl` 自动读取以下配置（优先级从高到低）：
1. 全局参数：`--hub <url>`、`--timeout <sec>`、`--json`
2. 环境变量：`HOMELAB_HUB_URL`（或从 `HOMELAB_MCP_URL` 去掉 `/mcp` 后缀）、`HOMELAB_API_TOKEN`
3. 配置文件：`~/.config/homelab-os/mcp.env`（与 `homelab-spoke` 共用）

### 4.2 20 个子命令速查

所有命令均支持在任意位置传入 `--json` 输出机器可读 JSON（方便脚本与 AI 管道处理）：

| 命令 | 说明 | 示例 |
| --- | --- | --- |
| `hl status` | 全网健康评分、智能根因洞察、在线 Spoke、关键告警 | `hl status --json` |
| `hl ls` | 节点列表（支持分组别名、标签、在线过滤、多指标排序） | `hl ls --group k3s --sort load` |
| `hl ps <host>` | 主机 OS、服务列表、监听 TCP 端口、Top 8 进程 | `hl ps k3s-01` |
| `hl logs <host> <svc>` | 4-OS 原生服务日志（journalctl / logread / launchd / WinEvent） | `hl logs router-primary sing-box -n 20` |
| `hl svc <host> <svc> <act>` | 服务控制（`restart` / `start` / `stop`，受关键服务保护） | `hl svc k3s-01 chrony restart` |
| `hl os <host> <kind>` | 原生系统巡检（`updates` / `wsl` / `uci` / `pmset` / `info`） | `hl os win-box wsl` |
| `hl power <host> <op>` | WoL 唤醒或受保护的 L2 重启（必须显式传 `--confirm`） | `hl power win-box wake` / `hl power k3s-01 reboot --confirm` |
| `hl mem <host>` | RAM/Swap 构成、内存压力、OOM 计数、Top 内存进程与 Ollama 常驻模型 | `hl mem mac-pro` |
| `hl disk <host>` | 磁盘挂载点占用与零风险可再生缓存清单 | `hl disk mac-pro` |
| `hl unload <host> <model>` | L1 卸载 Ollama 内存/显存常驻模型（仅 `ollama stop`，绝不删权重） | `hl unload mac-pro qwen2.5:14b` |
| `hl clean <host> <target>` | L1 清理白名单可再生缓存（`ollama_kv`/`go_build`/`pnpm`/`npm`/`brew`/`docker_dangling`/`journalctl`） | `hl clean mac-pro go_build` |
| `hl kill <host> <pid> --confirm` | 受保护的 L2 进程终止（必须 `--confirm` 且 `pid > 1`，关键进程受保护） | `hl kill mac-pro 4201 --confirm` |
| `hl triage [host]` | AI 根因诊断与分层处置建议（支持 `--focus memory\|storage\|all`） | `hl triage mac-pro --focus memory` |
| `hl egress [--refresh]` | 3 通道出口纯度审计、8 个 AI/全球目标探测与防泄露护栏 | `hl egress --refresh` |
| `hl k3s <sub>` | K3s 集群巡检与运维（`overview` / `pods` / `logs` / `restart` / `velero` / `longhorn`） | `hl k3s overview` |
| `hl nas <prof> <sub>` | fnOS NAS 管理（`status` / `storage` / `docker` / `files`） | `hl nas nas-primary storage` |
| `hl thermal <sub>` | 硬件直读温控状态、根因诊断与限时策略（`status` / `diagnose` / `policy`） | `hl thermal status mac-pro` |
| `hl ai <sub>` | 控制面 Spoke 在线表、审计日志、动作目录（`spokes` / `audit` / `catalog`） | `hl ai audit` |
| `hl run <action> [k=v...]` | 通用 ActionBus 调用器（自动推导 `bool`/`int` 类型） | `hl run knowledge.status` |
| `hl history [nodeId]` | 24 小时节点遥测历史快照 | `hl history mac-pro` |

---

## 5. 可选：安装 macOS 菜单栏伴侣（`HomelabBar`）

需要 macOS 14+ 与 Xcode Command Line Tools（Swift 5.9+）：

```sh
cd macos/HomelabBar
./build-app.sh --install-launchagent
```

该脚本会编译 Release 版 `HomelabBar.app` 到 `/Applications/HomelabBar.app`（可通过 `HOMELAB_BAR_INSTALL_DIR` 覆盖），完成 ad-hoc 签名，并安装登录自启动 LaunchAgent。不加 `--install-launchagent` 则仅打包，随后运行 `open -a /Applications/HomelabBar.app`。

---

## 6. 升级与自动回滚流程

### Hub 升级

```sh
./deploy/deploy-from-mac.sh router-primary
```

部署脚本会先在本地执行完整前后端测试与交叉编译，再上传到带随机后缀的新发布目录并切换符号链接；若新版本健康检查失败，部署脚本或 `:4443` `homelab-guardian` 守护进程会自动回退到上一个可用版本。

### Spoke 与 `hl` 升级

在目标主机重新编译并替换 `~/bin/homelab-spoke` 与 `~/bin/hl`，随后平滑重启 Spoke：

```sh
# macOS
launchctl kickstart -k "gui/$(id -u)/com.homelabos.spoke"

# Linux
systemctl --user restart homelab-spoke.service
```
