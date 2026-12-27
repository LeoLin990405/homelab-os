import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  cancelManagedJob,
  fetchFleetUpdates,
  fetchManagedJobs,
  triggerFleetUpgrade,
  type FleetUpdatesResponse,
  type HostUpdateStatus,
  type ManagedJob,
} from "../../engine/api/controlPlaneApi";
import {
  countFilterBuckets,
  filterUpgradeJobs,
  formatElapsedMs,
  formatManagerLabel,
  hasRunningUpgradeJob,
  isAdvisoryTier,
  isHostReadyForBatch,
  isReadonlyTier,
  matchesUpdateFilter,
  sortHostUpdates,
  type UpdateFilterKey,
} from "./updatesHelpers";

function permissionMeta(h: HostUpdateStatus): { label: string; cls: string; dotCls: string } {
  if (!h.online) {
    return {
      label: tr("离线"),
      cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]",
      dotCls: "bg-[var(--u5-offline)]",
    };
  }
  if (isReadonlyTier(h)) {
    return {
      label: tr("只读"),
      cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]",
      dotCls: "bg-[var(--u5-offline)]",
    };
  }
  if (isAdvisoryTier(h)) {
    return {
      label: tr("仅建议"),
      cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]",
      dotCls: "bg-[var(--u5-ink-3)]",
    };
  }
  if (h.permission === "needs_sudo") {
    return {
      label: tr("需 sudo 授权"),
      cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]",
      dotCls: "bg-[var(--u5-warn)]",
    };
  }
  return {
    label: tr("已就绪"),
    cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]",
    dotCls: "bg-[var(--u5-ok)]",
  };
}

function SudoSetupPanel({
  host,
  onClose,
}: {
  host: HostUpdateStatus;
  onClose: () => void;
}) {
  const [copiedIdx, setCopiedIdx] = useState<number | null>(null);
  const steps = host.sudoSetupSteps ?? [];

  const handleCopy = (text: string, idx: number) => {
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      navigator.clipboard
        .writeText(text)
        .then(() => {
          setCopiedIdx(idx);
          window.setTimeout(() => setCopiedIdx((cur) => (cur === idx ? null : cur)), 1800);
        })
        .catch((err) => {
          console.warn("Clipboard write failed", err);
        });
    }
  };

  return (
    <div className="mt-2.5 flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] border-l-2 border-l-[var(--u5-warn)] bg-[var(--u5-canvas)] p-3 text-[length:var(--u5-fs-xs)]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("一次性免密包管理授权命令")}</span>
          <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
            {tr("仅放行包管理器，不开放全权限")}
          </span>
        </div>
        <button type="button" onClick={onClose} className="text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]">
          {tr("收起")}
        </button>
      </div>
      {host.sshUser && (
        <div className="text-[var(--u5-ink-3)]">
          {tr("目标账户：{0}（在目标机或控制端终端执行后，点击上方「刷新检测」即可就绪）", host.sshUser)}
        </div>
      )}
      {steps.length === 0 ? (
        <div className="text-[var(--u5-ink-3)]">{tr("请为该主机的包管理器配置最小权限 sudoers 规则。")}</div>
      ) : (
        <div className="flex flex-col gap-1.5">
          {steps.map((cmd, idx) => (
            <div
              key={`${host.id}-sudo-${idx}`}
              className="flex items-start justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-2"
            >
              <code className="min-w-0 flex-1 overflow-x-auto whitespace-pre-wrap break-all u5-mono text-[var(--u5-ink)]">
                {cmd}
              </code>
              <button
                type="button"
                onClick={() => handleCopy(cmd, idx)}
                className="u5-btn u5-btn-secondary h-[24px] shrink-0 px-2 text-[length:var(--u5-fs-xs)]"
              >
                {copiedIdx === idx ? tr("已复制") : tr("复制")}
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function HostUpdateRow({
  host,
  busyHost,
  activeJob,
  pkgExpanded,
  sudoExpanded,
  confirmOpen,
  onTogglePkg,
  onToggleSudo,
  onOpenConfirm,
  onCloseConfirm,
  onTriggerUpgrade,
  onSelectMachine,
  onOpenTerminal,
}: {
  host: HostUpdateStatus;
  busyHost: string | null;
  activeJob?: ManagedJob | null;
  pkgExpanded: boolean;
  sudoExpanded: boolean;
  confirmOpen: boolean;
  onTogglePkg: () => void;
  onToggleSudo: () => void;
  onOpenConfirm: () => void;
  onCloseConfirm: () => void;
  onTriggerUpgrade: (confirm: boolean) => void;
  onSelectMachine?: (id: string) => void;
  onOpenTerminal?: (id: string) => void;
}) {
  const perm = permissionMeta(host);
  const job = activeJob ?? host.lastUpgradeJob ?? null;
  const isRunning = job?.status === "running";
  const isBusy = busyHost === host.id || busyHost === "all";
  const advisory = isAdvisoryTier(host);
  const readonly = isReadonlyTier(host);
  const guarded = host.riskTier === "guarded_confirm";
  const safe = host.riskTier === "safe_1click";
  const pkgs = host.packages ?? [];

  return (
    <div className="flex flex-col border-b border-[var(--u5-hairline)] py-3 last:border-b-0">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 items-start gap-2.5">
          <span
            className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${isRunning ? "bg-[var(--u5-blue)]" : perm.dotCls}`}
          />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              {onSelectMachine ? (
                <button
                  type="button"
                  onClick={() => onSelectMachine(host.id)}
                  className="truncate text-left text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)] hover:text-[var(--u5-blue)] hover:underline"
                >
                  {host.name || host.id}
                </button>
              ) : (
                <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {host.name || host.id}
                </span>
              )}
              <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                {formatManagerLabel(host.os, host.manager)}
              </span>
              <span className={`u5-badge ${perm.cls}`}>{perm.label}</span>
              {host.online && safe && !advisory && !readonly && (
                <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">{tr("一键安全")}</span>
              )}
              {host.online && guarded && (
                <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">{tr("需二次确认")}</span>
              )}
            </div>
            {(host.advisoryNote || host.error || job) && (
              <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {host.advisoryNote && <span>{host.advisoryNote}</span>}
                {host.error && <span className="text-[var(--u5-bad)]">{host.error}</span>}
                {job && (
                  <span className="u5-mono">
                    {tr("最近升级")}: {job.status} ({formatElapsedMs(job.durationMs, job.startedAt)})
                  </span>
                )}
              </div>
            )}
          </div>
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)]">
          {host.online && (
            <button
              type="button"
              disabled={pkgs.length === 0}
              onClick={onTogglePkg}
              className={`u5-mono u5-badge ${
                host.upgradableCount > 0
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)] hover:opacity-85"
                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
              } disabled:cursor-default`}
            >
              {host.upgradableCount > 0
                ? tr("{0} 个可升级", host.upgradableCount)
                : tr("已是最新")}
              {pkgs.length > 0 ? (pkgExpanded ? " ▲" : " ▼") : ""}
            </button>
          )}

          {isRunning ? (
            <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">{tr("升级中…")}</span>
          ) : !host.online ? (
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("离线")}</span>
          ) : readonly ? (
            <span
              title={host.advisoryNote || tr("只读节点，禁止远程写入")}
              className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
            >
              {tr("只读受保护")}
            </span>
          ) : advisory ? (
            <span
              title={host.advisoryNote || tr("建议在设备自带应用中心手动更新")}
              className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
            >
              {tr("仅建议手动")}
            </span>
          ) : host.permission === "needs_sudo" ? (
            <button
              type="button"
              onClick={onToggleSudo}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {sudoExpanded ? tr("收起授权命令") : tr("查看授权命令")}
            </button>
          ) : guarded && host.permission === "ready" ? (
            <button
              type="button"
              disabled={isBusy || !host.canUpgrade || host.upgradableCount === 0}
              onClick={onOpenConfirm}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)] disabled:opacity-45"
            >
              {tr("确认升级")}
            </button>
          ) : (
            <button
              type="button"
              disabled={isBusy || !host.canUpgrade || host.upgradableCount === 0}
              onClick={() => onTriggerUpgrade(false)}
              className="u5-btn u5-btn-primary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)] disabled:opacity-45"
            >
              {isBusy ? tr("提交中…") : tr("一键升级")}
            </button>
          )}

          {onOpenTerminal && host.online && !readonly && (
            <button
              type="button"
              onClick={() => onOpenTerminal(host.id)}
              className="u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            >
              {tr("终端")}
            </button>
          )}
        </div>
      </div>

      {confirmOpen && guarded && (
        <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] border-l-2 border-l-[var(--u5-warn)] bg-[var(--u5-warn-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
          <span className="text-[var(--u5-ink)]">
            {tr("升级路由器软件包可能短暂中断网络连接，请确认当前无关键传输。")}
          </span>
          <div className="flex shrink-0 items-center gap-2">
            <button
              type="button"
              disabled={isBusy}
              onClick={() => onTriggerUpgrade(true)}
              className="u5-btn u5-btn-primary h-[26px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {isBusy ? tr("提交中…") : tr("确认执行升级")}
            </button>
            <button
              type="button"
              onClick={onCloseConfirm}
              className="u5-btn u5-btn-secondary h-[26px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {tr("取消")}
            </button>
          </div>
        </div>
      )}

      {sudoExpanded && host.permission === "needs_sudo" && (
        <SudoSetupPanel host={host} onClose={onToggleSudo} />
      )}

      {pkgExpanded && pkgs.length > 0 && (
        <div className="mt-2.5 overflow-x-auto rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)]">
          <table className="w-full border-collapse text-left text-[length:var(--u5-fs-xs)]">
            <thead>
              <tr className="border-b border-[var(--u5-hairline)] text-[var(--u5-ink-3)]">
                <th className="px-3 py-1.5 font-medium">{tr("包名")}</th>
                <th className="px-3 py-1.5 font-medium">{tr("当前版本")}</th>
                <th className="px-3 py-1.5 font-medium">{tr("最新版本")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--u5-hairline)] u5-mono">
              {pkgs.slice(0, 60).map((p) => (
                <tr key={`${host.id}-${p.name}`}>
                  <td className="px-3 py-1.5 text-[var(--u5-ink)]">{p.name}</td>
                  <td className="px-3 py-1.5 text-[var(--u5-ink-3)]">{p.current || "-"}</td>
                  <td className="px-3 py-1.5 text-[var(--u5-ok)]">→ {p.target || "-"}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {pkgs.length > 60 && (
            <div className="border-t border-[var(--u5-hairline)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("仅显示前 60 项，共 {0} 个可升级软件包", pkgs.length)}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

function UpgradeJobsPanel({
  jobs,
  onCancelJob,
}: {
  jobs: ManagedJob[];
  onCancelJob: (id: string) => void;
}) {
  const [expandedId, setExpandedId] = useState<string | null>(null);
  if (jobs.length === 0) return null;

  return (
    <section className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("实时升级作业与执行日志")} ({jobs.length})
        </span>
        {jobs.some((j) => j.status === "running") && (
          <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">
            {tr("每 3 秒自动刷新进度")}
          </span>
        )}
      </div>
      <div className="divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
        {jobs.slice(0, 12).map((job) => {
          const isRunning = job.status === "running";
          const expanded = expandedId === job.id;
          const badgeCls =
            job.status === "ok"
              ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
              : job.status === "running"
                ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                : job.status === "cancelled"
                  ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                  : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
          return (
            <div key={job.id} className="flex flex-col gap-2 py-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`u5-mono u5-badge shrink-0 ${badgeCls}`}>{job.status}</span>
                  <span className="u5-mono shrink-0 text-[var(--u5-blue)]">{job.hostName || job.host}</span>
                  <span className="truncate u5-mono text-[var(--u5-ink)]">{job.label || job.cmd}</span>
                </div>
                <div className="flex shrink-0 items-center gap-2 u5-mono">
                  <span className="text-[var(--u5-ink-3)]">{formatElapsedMs(job.durationMs, job.startedAt)}</span>
                  <button
                    type="button"
                    onClick={() => setExpandedId(expanded ? null : job.id)}
                    className="text-[var(--u5-blue)] hover:underline"
                  >
                    {expanded ? tr("收起输出") : tr("展开输出")}
                  </button>
                  {isRunning && (
                    <button
                      type="button"
                      onClick={() => onCancelJob(job.id)}
                      className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)] hover:opacity-80"
                    >
                      {tr("中止")}
                    </button>
                  )}
                </div>
              </div>
              {expanded && (
                <pre className="max-h-[240px] overflow-auto whitespace-pre-wrap break-all rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 u5-mono text-[var(--u5-ink)]">
                  {[job.stdout, job.stderr, job.error].filter(Boolean).join("\n") ||
                    (isRunning ? tr("升级正在后台执行中…") : tr("无输出"))}
                </pre>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

interface ExpandedPanelsState {
  pkgHost: string | null;
  sudoHost: string | null;
  confirmHost: string | null;
}

export function SystemUpdatesView({
  onSelectMachine,
  onOpenTerminal,
}: {
  onSelectMachine?: (id: string) => void;
  onOpenTerminal?: (id: string) => void;
}) {
  const [data, setData] = useState<FleetUpdatesResponse | null>(null);
  const [jobs, setJobs] = useState<ManagedJob[]>([]);
  const [loadPhase, setLoadPhase] = useState<"initial" | "refresh" | "idle">("initial");
  const [filter, setFilter] = useState<UpdateFilterKey>("all");
  const [query, setQuery] = useState("");
  const [busyHost, setBusyHost] = useState<string | null>(null);
  const [banner, setBanner] = useState<{ tone: "ok" | "error"; text: string } | null>(null);
  const [panels, setPanels] = useState<ExpandedPanelsState>({ pkgHost: null, sudoHost: null, confirmHost: null });
  const hadRunningRef = useRef(false);

  const loadAll = useCallback((refresh = false) => {
    setLoadPhase(refresh ? "refresh" : "initial");
    Promise.allSettled([fetchFleetUpdates(refresh), fetchManagedJobs()])
      .then(([updRes, jobsRes]) => {
        if (updRes.status === "fulfilled") {
          setData(updRes.value);
        } else {
          const msg = updRes.reason instanceof Error ? updRes.reason.message : tr("加载系统更新列表失败");
          setBanner({ tone: "error", text: msg });
        }
        if (jobsRes.status === "fulfilled") {
          setJobs(filterUpgradeJobs(jobsRes.value.jobs ?? []));
        }
      })
      .finally(() => setLoadPhase("idle"));
  }, []);

  useEffect(() => {
    loadAll(false);
  }, [loadAll]);

  const runningNow = useMemo(() => hasRunningUpgradeJob(jobs), [jobs]);

  useEffect(() => {
    if (!runningNow) {
      if (hadRunningRef.current) {
        hadRunningRef.current = false;
        loadAll(false);
      }
      return;
    }
    hadRunningRef.current = true;
    const timer = window.setInterval(() => {
      fetchManagedJobs()
        .then((res) => setJobs(filterUpgradeJobs(res.jobs ?? [])))
        .catch((err) => console.warn("Failed to poll upgrade jobs", err));
    }, 3000);
    return () => window.clearInterval(timer);
  }, [runningNow, loadAll]);

  const hosts = useMemo(() => sortHostUpdates(data?.hosts ?? []), [data?.hosts]);
  const counts = useMemo(() => countFilterBuckets(hosts), [hosts]);
  const readyBatchCount = useMemo(() => hosts.filter(isHostReadyForBatch).length, [hosts]);
  const visibleHosts = useMemo(
    () => hosts.filter((h) => matchesUpdateFilter(h, filter, query)),
    [hosts, filter, query],
  );
  const activeJobByHost = useMemo(() => {
    const m = new Map<string, ManagedJob>();
    for (const j of jobs) {
      const key = j.host.toLowerCase();
      if (!m.has(key) || j.status === "running") m.set(key, j);
    }
    return m;
  }, [jobs]);

  const handleTrigger = async (req: { host?: string; confirm?: boolean; allReady?: boolean }) => {
    setBusyHost(req.allReady ? "all" : (req.host ?? null));
    setBanner(null);
    try {
      const res = await triggerFleetUpgrade(req);
      const started = res.jobs?.length ?? 0;
      const skipped = res.skipped?.length ?? 0;
      if (req.host) setPanels((p) => ({ ...p, confirmHost: null }));
      if (started > 0) {
        setJobs((prev) => filterUpgradeJobs([...res.jobs, ...prev.filter((p) => !res.jobs.some((n) => n.id === p.id))]));
        setBanner({
          tone: "ok",
          text: skipped > 0
            ? tr("已启动 {0} 个升级任务（跳过 {1} 台）", started, skipped)
            : tr("已启动 {0} 个升级任务", started),
        });
      } else {
        setBanner({ tone: "error", text: tr("没有可立即启动的就绪升级任务") });
      }
    } catch (err) {
      setBanner({ tone: "error", text: err instanceof Error ? err.message : tr("启动升级失败") });
    } finally {
      setBusyHost(null);
    }
  };

  const handleCancelJob = async (id: string) => {
    try {
      await cancelManagedJob(id);
      const res = await fetchManagedJobs();
      setJobs(filterUpgradeJobs(res.jobs ?? []));
    } catch (err) {
      setBanner({ tone: "error", text: err instanceof Error ? err.message : tr("中止作业失败") });
    }
  };

  const s = data?.summary;
  const protectedTotal = (s?.guardedHosts ?? 0) + (s?.advisoryHosts ?? 0) + (s?.readonlyHosts ?? 0);
  const filterTabs: Array<{ id: UpdateFilterKey; label: string }> = [
    { id: "all", label: `${tr("全部")} (${counts.all})` },
    { id: "upgradable", label: `${tr("有更新")} (${counts.upgradable})` },
    { id: "ready", label: `${tr("已就绪")} (${counts.ready})` },
    { id: "needs_sudo", label: `${tr("需授权")} (${counts.needs_sudo})` },
    { id: "protected", label: `${tr("路由与保护")} (${counts.protected})` },
  ];

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("全网系统更新与一键升级")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("跨平台检测 apt / dnf / pacman / Homebrew / winget / apk / opkg，分级执行非破坏性升级")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={loadPhase !== "idle"}
              onClick={() => loadAll(true)}
              className="u5-btn u5-btn-secondary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
            >
              {loadPhase === "refresh" ? tr("检测中…") : tr("刷新检测")}
            </button>
            <button
              type="button"
              disabled={busyHost !== null || readyBatchCount === 0}
              onClick={() => void handleTrigger({ allReady: true })}
              className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)] disabled:opacity-45"
            >
              {busyHost === "all"
                ? tr("提交中…")
                : readyBatchCount > 0
                  ? `${tr("升级全部就绪节点")} (${readyBatchCount})`
                  : tr("升级全部就绪节点")}
            </button>
          </div>
        </header>

        <section className="grid grid-cols-2 gap-px overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-hairline)] sm:grid-cols-5">
          <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("可更新节点")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {s ? `${s.upgradableHosts}/${s.onlineHosts}` : "-"}
            </span>
          </div>
          <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("待升级包")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-blue)]">
              {s ? s.totalPackages : "-"}
            </span>
          </div>
          <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("已就绪")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ok)]">
              {s ? s.readyHosts : "-"}
            </span>
          </div>
          <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("待授权")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-warn)]">
              {s ? s.needsSudoHosts : "-"}
            </span>
          </div>
          <div className="col-span-2 flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3 sm:col-span-1">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("受保护")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink-2)]">
              {s ? protectedTotal : "-"}
            </span>
          </div>
        </section>

        {banner && (
          <div
            className={`flex items-center justify-between gap-3 rounded-[var(--u5-r-xs)] px-3.5 py-2 text-[length:var(--u5-fs-xs)] ${
              banner.tone === "ok"
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
            }`}
          >
            <span>{banner.text}</span>
            <button type="button" onClick={() => setBanner(null)} className="opacity-75 hover:opacity-100">
              {tr("关闭")}
            </button>
          </div>
        )}

        <UpgradeJobsPanel jobs={jobs} onCancelJob={(id) => void handleCancelJob(id)} />

        <section className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
          <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-[var(--u5-hairline)] pb-3">
            <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
              {filterTabs.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => setFilter(t.id)}
                  className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 ${
                    filter === t.id
                      ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                      : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {t.label}
                </button>
              ))}
            </div>
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("筛选主机 / 系统 / 包管理器")}
              className="u5-input h-[28px] w-[200px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
            />
          </div>

          {loadPhase === "initial" && !data ? (
            <div className="py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("正在并发扫描全网节点软件包状态…")}
            </div>
          ) : visibleHosts.length === 0 ? (
            <div className="py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("当前筛选条件下无匹配节点")}
            </div>
          ) : (
            <div className="flex flex-col">
              {visibleHosts.map((host) => (
                <HostUpdateRow
                  key={host.id}
                  host={host}
                  busyHost={busyHost}
                  activeJob={activeJobByHost.get(host.id.toLowerCase()) ?? null}
                  pkgExpanded={panels.pkgHost === host.id}
                  sudoExpanded={panels.sudoHost === host.id}
                  confirmOpen={panels.confirmHost === host.id}
                  onTogglePkg={() =>
                    setPanels((p) => ({ ...p, pkgHost: p.pkgHost === host.id ? null : host.id }))
                  }
                  onToggleSudo={() =>
                    setPanels((p) => ({ ...p, sudoHost: p.sudoHost === host.id ? null : host.id }))
                  }
                  onOpenConfirm={() => setPanels((p) => ({ ...p, confirmHost: host.id }))}
                  onCloseConfirm={() => setPanels((p) => ({ ...p, confirmHost: null }))}
                  onTriggerUpgrade={(confirm) => void handleTrigger({ host: host.id, confirm })}
                  onSelectMachine={onSelectMachine}
                  onOpenTerminal={onOpenTerminal}
                />
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
