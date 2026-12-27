import { useEffect, useRef, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  execTerminalCommand,
  type TerminalHostItem,
} from "../../engine/api/controlPlaneApi";

interface TerminalEntry {
  id: number;
  cmd: string;
  cwd?: string;
  stdout: string;
  stderr: string;
  exitCode: number;
  durationMs: number;
  error?: string;
}

function quickCommandsForHost(host: TerminalHostItem): Array<{ label: string; cmd: string }> {
  const os = (host.os ?? "").toLowerCase();
  if (host.isOpenWrt || host.isLocalGateway || os === "openwrt") {
    return [
      { label: "uptime", cmd: "uptime" },
      { label: "ip -br a", cmd: "ip -4 -br addr" },
      { label: "iwinfo", cmd: "iwinfo" },
      { label: "logread", cmd: "logread -l 30" },
      { label: "df -h", cmd: "df -h" },
    ];
  }
  if (os === "macos" || os === "darwin") {
    return [
      { label: "uptime", cmd: "uptime" },
      { label: "vm_stat", cmd: "vm_stat" },
      { label: "pmset", cmd: "pmset -g batt" },
      { label: "df -h", cmd: "df -h /" },
    ];
  }
  if (os === "windows") {
    return [
      { label: "hostname", cmd: "hostname" },
      { label: "wsl -l -v", cmd: "wsl --list --verbose" },
      { label: "ipconfig", cmd: "ipconfig" },
    ];
  }
  return [
    { label: "uptime", cmd: "uptime" },
    { label: "free -h", cmd: "free -h" },
    { label: "df -h", cmd: "df -h" },
    { label: "failed units", cmd: "systemctl --failed --no-pager" },
  ];
}

export function PortalTerminalPane({ host }: { host: TerminalHostItem }) {
  const [entries, setEntries] = useState<TerminalEntry[]>([]);
  const [cmdInput, setCmdInput] = useState("");
  const [cwd, setCwd] = useState("");
  const [busy, setBusy] = useState(false);
  const [histCursor, setHistCursor] = useState(-1);
  const seqRef = useRef(0);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const cmdHistory = entries.map((e) => e.cmd);
  const presets = quickCommandsForHost(host);

  useEffect(() => {
    if (scrollRef.current) {
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
    }
  }, [entries, busy]);

  const runCmd = async (raw: string) => {
    const trimmed = raw.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setCmdInput("");
    setHistCursor(-1);
    const id = ++seqRef.current;
    const t0 = Date.now();
    try {
      const res = await execTerminalCommand(host.id, trimmed, cwd);
      setEntries((prev) => [
        ...prev.slice(-49),
        {
          id,
          cmd: trimmed,
          cwd: res.cwd || cwd || undefined,
          stdout: res.stdout || "",
          stderr: res.stderr || "",
          exitCode: typeof res.exitCode === "number" ? res.exitCode : res.ok ? 0 : 1,
          durationMs: typeof res.durationMs === "number" ? res.durationMs : Date.now() - t0,
          error: res.error,
        },
      ]);
    } catch (err) {
      setEntries((prev) => [
        ...prev.slice(-49),
        {
          id,
          cmd: trimmed,
          cwd: cwd || undefined,
          stdout: "",
          stderr: "",
          exitCode: 1,
          durationMs: Date.now() - t0,
          error: err instanceof Error ? err.message : tr("命令执行失败"),
        },
      ]);
    } finally {
      setBusy(false);
      window.setTimeout(() => inputRef.current?.focus(), 0);
    }
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowUp") {
      if (cmdHistory.length === 0) return;
      e.preventDefault();
      const next = histCursor < 0 ? cmdHistory.length - 1 : Math.max(0, histCursor - 1);
      setHistCursor(next);
      setCmdInput(cmdHistory[next] ?? "");
    } else if (e.key === "ArrowDown") {
      if (histCursor < 0) return;
      e.preventDefault();
      const next = histCursor + 1;
      if (next >= cmdHistory.length) {
        setHistCursor(-1);
        setCmdInput("");
      } else {
        setHistCursor(next);
        setCmdInput(cmdHistory[next] ?? "");
      }
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col bg-[var(--u5-canvas)]">
      {/* Host meta & OS quick command chips */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
        <div className="flex flex-wrap items-center gap-2">
          <span className={`h-2 w-2 rounded-full ${host.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
          <span className="font-semibold text-[var(--u5-ink)]">{host.name}</span>
          <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{host.id}</span>
          {host.os && (
            <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{host.os}</span>
          )}
          {host.isLocalGateway && (
            <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">{tr("直连本机网关")}</span>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {presets.map((p) => (
            <button
              key={p.cmd}
              type="button"
              disabled={busy}
              onClick={() => void runCmd(p.cmd)}
              className="u5-tactile u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-40"
            >
              {p.label}
            </button>
          ))}
          <button
            type="button"
            onClick={() => setEntries([])}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
          >
            {tr("清空")}
          </button>
        </div>
      </div>

      {/* Terminal Output Stream */}
      <div
        ref={scrollRef}
        className="u5-pane-scroll flex-1 bg-[var(--u5-surface)] p-3.5 u5-mono text-[length:var(--u5-fs-xs)]"
      >
        {entries.length === 0 ? (
          <div className="flex flex-col gap-1.5 py-6 text-[var(--u5-ink-3)]">
            <span>{tr("免密 SSH 终端已就绪：{0}", host.name)}</span>
            <span>{tr("可点击上方快捷命令，或在下方输入单行命令回车执行（↑/↓ 切换历史）。")}</span>
          </div>
        ) : (
          <div className="flex flex-col gap-3">
            {entries.map((entry) => (
              <div key={entry.id} className="flex flex-col gap-1 border-b border-[var(--u5-hairline)] pb-3 last:border-b-0">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <span className="font-semibold text-[var(--u5-blue)]">$</span>
                    <span className="break-all font-medium text-[var(--u5-ink)]">{entry.cmd}</span>
                    {entry.cwd && <span className="text-[var(--u5-ink-3)]">({entry.cwd})</span>}
                  </div>
                  <div className="flex shrink-0 items-center gap-2 whitespace-nowrap">
                    <span
                      className={`u5-badge ${
                        entry.exitCode === 0
                          ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                          : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                      }`}
                    >
                      exit {entry.exitCode}
                    </span>
                    <span className="text-[var(--u5-ink-3)]">{entry.durationMs}ms</span>
                  </div>
                </div>
                {entry.stdout && (
                  <pre className="max-h-[320px] overflow-auto whitespace-pre-wrap break-all rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 text-[var(--u5-ink)]">
                    {entry.stdout}
                  </pre>
                )}
                {entry.stderr && (
                  <pre className="max-h-[200px] overflow-auto whitespace-pre-wrap break-all rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] p-2.5 text-[var(--u5-bad)]">
                    {entry.stderr}
                  </pre>
                )}
                {entry.error && !entry.stderr && (
                  <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-2.5 py-1.5 text-[var(--u5-bad)]">
                    {entry.error}
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Command Input Bar */}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void runCmd(cmdInput);
        }}
        className="flex flex-wrap items-center gap-2 border-t border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2"
      >
        <span className="u5-mono text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-blue)]">
          {host.id} $
        </span>
        <input
          ref={inputRef}
          type="text"
          value={cmdInput}
          disabled={busy}
          onChange={(e) => setCmdInput(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder={tr("输入命令并回车执行（最长 512 字符）…")}
          className="h-[30px] min-w-[200px] flex-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
        />
        <input
          type="text"
          value={cwd}
          disabled={busy}
          onChange={(e) => setCwd(e.target.value)}
          placeholder={tr("工作目录（可选）")}
          className="h-[30px] w-[140px] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
        />
        <button
          type="submit"
          disabled={busy || !cmdInput.trim()}
          className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
        >
          {busy ? tr("执行中…") : tr("执行")}
        </button>
      </form>
    </div>
  );
}
