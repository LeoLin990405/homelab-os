# Contributing

[中文](#参与开发)

1. Open an issue before a large change. For interface changes, add desktop and phone screenshots, and read the interface rules in [AGENTS.md](AGENTS.md) (in Chinese).
2. Add a test that reproduces the problem to every fix.
3. Before you submit, run `pnpm test`, `pnpm lint`, `pnpm build` and `pnpm test:backend`. Some file system tests only run on Linux, CI covers them.

Rules checked by the tests:

- Domains, addresses, device names, node names and disk paths belong in `site.json`, never in the code. Samples and tests use reserved values (`192.0.2.0/24`, `.example`, MACs starting with `02:`).
- Chinese is the source language of the interface: write `tr("共 {0} 条", n)` and add the English text to `src/i18n/en.ts`. New messages of the Go service go into `src/i18n/server-en.ts`. English speakers can open an issue for help with the Chinese text.
- Go files stay below 800 lines and functions below 155.

Rules for reviewers and authors:

- Values that were not measured are shown as "—", never as zero or a guess.
- Changes to the network go through the existing transaction: back up, apply, roll back unless confirmed.
- Do not test failures on a network people are using.

```
Browser / hl CLI / HomelabBar / AI MCP
  ── HTTPS ── Caddy ── homelab-agent Hub (127.0.0.1:4180)
                         ├─ local gateway: procfs, sysfs, nftables, Mihomo/sing-box, Docker, HA
                         ├─ ActionBus & /mcp: L0/L1/L2 allowlist, scoped tokens, audit stream
                         ├─ homelab-guard: separate process, rolls back unconfirmed network edits
                         └─ dual-active homelab-spoke: 4-OS native ops (OpenWrt/Linux/macOS/Windows), K3s, NAS
```

| Directory | Content |
| --- | --- |
| `src/` | React 19 UI. `src/engine` normalizes telemetry and calls control-plane APIs; `src/i18n` holds English texts |
| `agent/` | Go Hub service. HTTP layer at the root, gateway and control-plane features in `internal/` (`internal/controlplane`, `internal/mcp`) |
| `agent/cmd/homelab-spoke/` | Stateless dual-active Go Spoke daemon for 4-OS telemetry and native action execution |
| `agent/cmd/hl/` | Pure-Go unified control-plane CLI (`hl`) with 14 subcommands and `--json` mode |
| `macos/HomelabBar/` | Optional native SwiftUI macOS menu bar companion app |
| `deploy/` | Install script, boot services, Caddy and example apps |
| `demo/` | Live demo: the same page with a made-up home, running only in the browser. `pnpm demo` starts it. A new endpoint also needs an answer here |
| `tests/` | Tests for the page, architecture/i18n/repo-hygiene guards, and deploy scripts |

Commit titles look like `<emoji> <type>(scope): short description.` The body says what changed, how it was verified and how to roll it back. By contributing you agree to publish your work under [MITNC-1.0](LICENSE).

---

# 参与开发

1. 较大的改动先开 issue。界面改动附桌面和手机截图，并先读 [AGENTS.md](AGENTS.md) 里的界面规则。
2. 每个修复都附一条能复现问题的测试。
3. 提交前运行 `pnpm test`、`pnpm lint`、`pnpm build` 和 `pnpm test:backend`。部分文件系统测试只能在 Linux 上运行，由 CI 执行。

测试会检查的约定：

- 域名、地址、设备名、节点名和磁盘路径只放在 `site.json`，不写进代码。示例和测试用保留值（`192.0.2.0/24`、`.example`、`02:` 开头的 MAC）。
- 界面以中文为原文，写成 `tr("共 {0} 条", n)`，英文写进 `src/i18n/en.ts`；同一中文有两种意思时用 `原文##说明` 区分。Go 服务新增的提示在 `src/i18n/server-en.ts` 补英文。
- Go 文件不超过 800 行，函数不超过 155 行。

靠人把关的约定：

- 没测到的数据显示「—」，不用零或猜测值代替。
- 改动网络必须走现有事务：先备份，再应用，没确认就回滚。
- 不在有人使用的网络上做故障演练。

主要目录分工：

- `src/`：React 19 控制台前端（`src/features/` 业务模块、`src/engine/` 遥测与控制面 API、`src/i18n/` 英文词典）。
- `agent/`：Go Hub 主程序与核心模块，控制面与 MCP 网关位于 `agent/internal/controlplane/` 和 `agent/internal/mcp/`。
- `agent/cmd/homelab-spoke/`：双活无状态 Go Spoke 边缘守护进程，负责四平台遥测与原生动作执行。
- `agent/cmd/hl/`：纯 Go 统一控制面命令行工具（14 个子命令 + `--json` 输出）。
- `macos/HomelabBar/`：可选原生 macOS 菜单栏伴侣应用。
- `deploy/`、`demo/`、`tests/`：部署脚本、纯前端演示站与架构/国际化/仓库卫生测试。

提交标题格式为 `<emoji> <type>(scope): 简短描述.`，正文写改了什么、怎么验证、怎么回滚。提交贡献即表示同意以 [MITNC-1.0](LICENSE) 发布。
