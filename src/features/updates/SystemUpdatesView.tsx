import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { notify } from "../../components/ui/RadixPrimitives";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  KpiMetricTile,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "../../components/v5/UniFiPrimitives";
import {
  cancelManagedJob,
  fetchFleetUpdates,
  fetchManagedJobs,
  type FleetUpdatesResponse,
  type HostUpdateStatus,
  type ManagedJob,
} from "../../engine/api/controlPlaneApi";
import {
  countFilterBuckets,
  filterUpgradeJobs,
  formatManagerLabel,
  hasRunningUpgradeJob,
  isAdvisoryTier,
  isReadonlyTier,
  matchesUpdateFilter,
  sortHostUpdates,
  type UpdateFilterKey,
} from "./updatesHelpers";
import {
  formatHumanJobDuration,
  resolveJobStatus,
  resolveManagedJobSummary,
} from "../../semantic/index.ts";

function permissionMeta(h: HostUpdateStatus): { label: string; cls: string; dotCls: string } {
  if (!h.online) {
    return { label: tr("离线"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]", dotCls: "bg-[var(--u5-offline)]" };
  }
  if (isReadonlyTier(h)) {
    return { label: tr("只读受保护"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]", dotCls: "bg-[var(--u5-offline)]" };
  }
  if (isAdvisoryTier(h)) {
    return { label: tr("应用中心更新"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]", dotCls: "bg-[var(--u5-ink-3)]" };
  }
  if (h.permission === "needs_sudo") {
    return { label: tr("需免密授权"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]", dotCls: "bg-[var(--u5-warn)]" };
  }
  return { label: tr("AI 可自动升级"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]", dotCls: "bg-[var(--u5-ok)]" };
}

function UpdatesOverviewStrip({
  summary,
  protectedTotal,
}: {
  summary?: FleetUpdatesResponse["summary"];
  protectedTotal: number;
}) {
  const [showCli, setShowCli] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);

  const cliHints = [
    { label: tr("扫描全网可更新包"), cmd: "hl updates list" },
    { label: tr("批量升级全部就绪节点"), cmd: "hl updates upgrade --all-ready" },
    { label: tr("升级指定主机"), cmd: `hl action run machine.upgrade '{"host":"ha500"}'` },
  ];

  const copyCmd = (cmd: string) => {
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(cmd)
        .then(() => {
          setCopiedCmd(cmd);
          notify.success(tr("已复制升级指令，可直接粘贴给 AI 执行"));
          window.setTimeout(() => setCopiedCmd((cur) => (cur === cmd ? null : cur)), 1800);
        })
        .catch((err) => {
          console.warn("Failed to copy update CLI command", err);
          notify.error(tr("复制指令失败"));
        });
    }
  };

  const offlineHosts = summary ? Math.max(0, summary.totalHosts - summary.onlineHosts) : 0;
  const readinessSegments: CapacitySegment[] = summary
    ? [
        { id: "ready", label: tr("自动就绪"), value: summary.readyHosts, tone: "ok", displayValue: `${summary.readyHosts}` },
        { id: "sudo", label: tr("需免密授权"), value: summary.needsSudoHosts, tone: "warn", displayValue: `${summary.needsSudoHosts}` },
        { id: "protected", label: tr("受保护/应用中心"), value: protectedTotal, tone: "blue", displayValue: `${protectedTotal}` },
        ...(offlineHosts > 0
          ? [{ id: "offline", label: tr("离线"), value: offlineHosts, tone: "offline" as const, displayValue: `${offlineHosts}` }]
          : []),
      ]
    : [];

  return (
    <section className="flex flex-col gap-3">
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
        <KpiMetricTile
          label={tr("可更新节点")}
          value={summary ? `${summary.upgradableHosts}/${summary.onlineHosts}` : "—"}
          unit={summary && summary.upgradableHosts > 0 ? tr("待升级") : tr("全部最新")}
          tone={summary && summary.upgradableHosts > 0 ? "blue" : "ok"}
          detail={summary ? tr("共 {0} 个待更新软件包", summary.totalPackages) : tr("等待扫描结果")}
        />
        <KpiMetricTile
          label={tr("自动升级就绪")}
          value={summary ? summary.readyHosts : "—"}
          unit={tr("台主机")}
          tone="ok"
          detail={
            summary && summary.needsSudoHosts > 0
              ? tr("另有 {0} 台需补充免密权限", summary.needsSudoHosts)
              : tr("已就绪主机均支持免密安全升级")
          }
        />
        <KpiMetricTile
          label={tr("安全保护分级")}
          value={summary ? protectedTotal : "—"}
          unit={tr("台受保护")}
          tone="default"
          detail={tr("主路由与只读设备禁止自动静默变更")}
        />
        <KpiMetricTile
          label={tr("升级执行方式")}
          value={tr("AI 托管升级")}
          tone="blue"
          detail={
            <button
              type="button"
              onClick={() => setShowCli((v) => !v)}
              className="u5-tactile font-medium text-[var(--u5-blue)] hover:underline"
            >
              {showCli ? tr("收起 CLI 编排参考") : tr("查看 CLI 编排参考")}
            </button>
          }
        />
      </div>

      {summary && summary.totalHosts > 0 && (
        <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-3 shadow-[var(--u5-shadow-card)]">
          <SegmentedCapacityBar total={summary.totalHosts} segments={readinessSegments} unit="" heightClass="h-2" />
        </div>
      )}

      {showCli && (
        <InstrumentPanel title={tr("AI 升级编排 CLI 参考")} tone="blue">
          <div className="grid grid-cols-1 gap-2 md:grid-cols-3">
            {cliHints.map((item) => (
              <div
                key={item.cmd}
                className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-3 py-2"
              >
                <div className="min-w-0">
                  <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{item.label}</div>
                  <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">{item.cmd}</div>
                </div>
                <button
                  type="button"
                  onClick={() => copyCmd(item.cmd)}
                  className="u5-tactile shrink-0 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
                >
                  {copiedCmd === item.cmd ? tr("已复制") : tr("复制给 AI")}
                </button>
              </div>
            ))}
          </div>
        </InstrumentPanel>
      )}
    </section>
  );
}

function UpdatesHostListPanel({
  hosts,
  filterTabs,
  filter,
  query,
  loadingInitial,
  onFilterChange,
  onQueryChange,
  onResetFilters,
  onSelectMachine,
}: {
  hosts: HostUpdateStatus[];
  filterTabs: Array<{ id: UpdateFilterKey; label: string }>;
  filter: UpdateFilterKey;
  query: string;
  loadingInitial: boolean;
  onFilterChange: (next: UpdateFilterKey) => void;
  onQueryChange: (next: string) => void;
  onResetFilters: () => void;
  onSelectMachine?: (id: string) => void;
}) {
  const [expandedPkgHost, setExpandedPkgHost] = useState<string | null>(null);
  const [copiedHostId, setCopiedHostId] = useState<string | null>(null);

  const copyUpgradeForHost = (hostId: string) => {
    const cmd = `hl action run machine.upgrade '{"host":"${hostId}"}'`;
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(cmd)
        .then(() => {
          setCopiedHostId(hostId);
          notify.success(tr("已复制主机 {0} 的 AI 升级指令", hostId));
          window.setTimeout(() => setCopiedHostId((cur) => (cur === hostId ? null : cur)), 1800);
        })
        .catch((err) => {
          console.warn("Failed to copy host upgrade command", err);
          notify.error(tr("复制升级指令失败"));
        });
    }
  };

  return (
    <InstrumentPanel
      title={tr("节点软件包状态清单")}
      badge={String(hosts.length)}
      actions={
        <input
          type="search"
          value={query}
          onChange={(e) => onQueryChange(e.target.value)}
          placeholder={tr("筛选主机 / 系统 / 包管理器")}
          className="u5-input h-[28px] w-[200px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
        />
      }
    >
      <div className="flex flex-wrap items-center gap-1 border-b border-[var(--u5-hairline)] pb-2.5 text-[length:var(--u5-fs-xs)]">
        {filterTabs.map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={() => onFilterChange(t.id)}
            className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 font-medium ${
              filter === t.id
                ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {loadingInitial ? (
        <InstrumentSkeleton lines={5} minHeightClass="min-h-[160px]" />
      ) : hosts.length === 0 ? (
        <ActionEmptyState
          title={tr("当前筛选条件下无匹配节点")}
          detail={tr("可切换状态分组或清空搜索词查看全网所有节点。")}
          actionLabel={filter !== "all" || query.trim() ? tr("重置筛选") : undefined}
          onAction={filter !== "all" || query.trim() ? onResetFilters : undefined}
        />
      ) : (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {hosts.map((host) => {
            const perm = permissionMeta(host);
            const pkgs = host.packages ?? [];
            const pkgOpen = expandedPkgHost === host.id;
            const canAiUpgrade = host.online && !isReadonlyTier(host) && !isAdvisoryTier(host) && host.upgradableCount > 0;
            return (
              <div key={host.id} className="flex flex-col py-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex min-w-0 flex-1 items-center gap-2.5">
                    <span className={`h-2 w-2 shrink-0 rounded-full ${perm.dotCls}`} />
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
                        <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                          {formatManagerLabel(host.os, host.manager)}
                        </span>
                        <span className={`u5-badge ${perm.cls}`}>{perm.label}</span>
                      </div>
                      {(host.advisoryNote || host.error) && (
                        <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {host.error ? <span className="text-[var(--u5-bad)]">{host.error}</span> : host.advisoryNote}
                        </div>
                      )}
                    </div>
                  </div>

                  <div className="flex shrink-0 items-center gap-3 text-[length:var(--u5-fs-xs)]">
                    {host.online && (
                      <button
                        type="button"
                        disabled={pkgs.length === 0}
                        onClick={() => setExpandedPkgHost(pkgOpen ? null : host.id)}
                        className={`u5-mono u5-badge ${
                          host.upgradableCount > 0
                            ? "bg-[var(--u5-selected)] text-[var(--u5-blue)] hover:opacity-85"
                            : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                        } disabled:cursor-default`}
                      >
                        {host.upgradableCount > 0 ? tr("{0} 个可升级", host.upgradableCount) : tr("已是最新")}
                        {pkgs.length > 0 ? (pkgOpen ? " ▲" : " ▼") : ""}
                      </button>
                    )}
                    {canAiUpgrade && (
                      <button
                        type="button"
                        onClick={() => copyUpgradeForHost(host.id)}
                        className="u5-tactile font-medium text-[var(--u5-blue)] hover:underline"
                      >
                        {copiedHostId === host.id ? tr("已复制") : tr("复制给 AI 升级")}
                      </button>
                    )}
                  </div>
                </div>

                {pkgOpen && pkgs.length > 0 && (
                  <div className="mt-2.5 overflow-x-auto rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)]">
                    <table className="w-full border-collapse text-left text-[length:var(--u5-fs-xs)]">
                      <thead>
                        <tr className="border-b border-[var(--u5-hairline)] text-[var(--u5-ink-3)]">
                          <th className="px-3 py-1.5 font-medium">{tr("软件包")}</th>
                          <th className="px-3 py-1.5 font-medium">{tr("当前版本")}</th>
                          <th className="px-3 py-1.5 font-medium">{tr("最新版本")}</th>
                        </tr>
                      </thead>
                      <tbody className="u5-mono divide-y divide-[var(--u5-hairline)]">
                        {pkgs.slice(0, 60).map((p) => (
                          <tr key={`${host.id}-${p.name}`}>
                            <td className="px-3 py-1.5 text-[var(--u5-ink)]">{p.name}</td>
                            <td className="px-3 py-1.5 text-[var(--u5-ink-3)]">{p.current || "—"}</td>
                            <td className="px-3 py-1.5 text-[var(--u5-ok)]">→ {p.target || "—"}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}

function RecentUpgradeJobsSection({
  jobs,
  hostNameMap,
  onCancelJob,
}: {
  jobs: ManagedJob[];
  hostNameMap: Record<string, string>;
  onCancelJob: (id: string) => void;
}) {
  const [expandedJobId, setExpandedJobId] = useState<string | null>(null);
  if (jobs.length === 0) return null;

  return (
    <InstrumentPanel title={tr("近期升级执行记录")} badge={String(jobs.length)}>
      <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
        {jobs.slice(0, 10).map((job) => {
          const isRunning = job.status === "running";
          const expanded = expandedJobId === job.id;
          const st = resolveJobStatus(job.status);
          const summary = resolveManagedJobSummary(job);
          const hostLabel = job.hostName || hostNameMap[job.host.toLowerCase()] || job.host;
          return (
            <div key={job.id} className="flex flex-col gap-2 py-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`u5-badge shrink-0 ${st.badgeCls}`}>{st.label}</span>
                  <span className="shrink-0 font-medium text-[var(--u5-ink-2)]">{hostLabel}</span>
                  <span className="truncate font-medium text-[var(--u5-ink)]">{summary.title}</span>
                </div>
                <div className="flex shrink-0 items-center gap-2.5">
                  <span className="u5-mono text-[var(--u5-ink-3)]">
                    {formatHumanJobDuration(job.durationMs, job.startedAt)}
                  </span>
                  <button
                    type="button"
                    onClick={() => setExpandedJobId(expanded ? null : job.id)}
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
                <pre className="u5-mono max-h-[220px] overflow-auto whitespace-pre-wrap break-all rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 text-[var(--u5-ink)]">
                  {[job.stdout, job.stderr, job.error].filter(Boolean).join("\n") ||
                    (isRunning ? tr("升级正在后台执行中…") : tr("无输出"))}
                </pre>
              )}
            </div>
          );
        })}
      </div>
    </InstrumentPanel>
  );
}

export function SystemUpdatesView({
  onSelectMachine,
}: {
  onSelectMachine?: (id: string) => void;
  onOpenTerminal?: (id: string) => void;
}) {
  const [data, setData] = useState<FleetUpdatesResponse | null>(null);
  const [jobs, setJobs] = useState<ManagedJob[]>([]);
  const [loadPhase, setLoadPhase] = useState<"initial" | "refresh" | "idle">("initial");
  const [filter, setFilter] = useState<UpdateFilterKey>("all");
  const [query, setQuery] = useState("");
  const [errMsg, setErrMsg] = useState("");

  const loadAll = useCallback((refresh = false) => {
    setLoadPhase(refresh ? "refresh" : "initial");
    setErrMsg("");
    Promise.allSettled([fetchFleetUpdates(refresh), fetchManagedJobs()])
      .then(([updRes, jobsRes]) => {
        if (updRes.status === "fulfilled") {
          setData(updRes.value);
        } else {
          setErrMsg(updRes.reason instanceof Error ? updRes.reason.message : tr("加载系统更新列表失败"));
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
    if (!runningNow) return;
    const timer = window.setInterval(() => {
      fetchManagedJobs()
        .then((res) => setJobs(filterUpgradeJobs(res.jobs ?? [])))
        .catch((err) => console.warn("Failed to poll upgrade jobs", err));
    }, 3000);
    return () => window.clearInterval(timer);
  }, [runningNow]);

  const hosts = useMemo(() => sortHostUpdates(data?.hosts ?? []), [data?.hosts]);
  const counts = useMemo(() => countFilterBuckets(hosts), [hosts]);
  const visibleHosts = useMemo(
    () => hosts.filter((h) => matchesUpdateFilter(h, filter, query)),
    [hosts, filter, query],
  );
  const hostNameMap = useMemo(() => {
    const map: Record<string, string> = {};
    for (const h of hosts) map[h.id.toLowerCase()] = h.name || h.id;
    return map;
  }, [hosts]);

  const handleCancelJob = async (id: string) => {
    try {
      await cancelManagedJob(id);
      const res = await fetchManagedJobs();
      setJobs(filterUpgradeJobs(res.jobs ?? []));
      notify.success(tr("已发送升级作业中止指令"));
    } catch (err) {
      const msg = err instanceof Error ? err.message : tr("中止作业失败");
      setErrMsg(msg);
      notify.error(msg);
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
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("全网系统更新看板")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("自动巡检全网各系统可更新软件包，按安全分级展示，具体升级交由 AI 通过 CLI 与 MCP 执行")}
            </p>
          </div>
          <button
            type="button"
            disabled={loadPhase !== "idle"}
            onClick={() => loadAll(true)}
            className="u5-btn u5-btn-secondary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
          >
            {loadPhase === "refresh" ? tr("扫描中…") : tr("重新扫描")}
          </button>
        </header>

        <UpdatesOverviewStrip summary={s} protectedTotal={protectedTotal} />

        {errMsg && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3.5 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {errMsg}
          </div>
        )}

        <UpdatesHostListPanel
          hosts={visibleHosts}
          filterTabs={filterTabs}
          filter={filter}
          query={query}
          loadingInitial={loadPhase === "initial" && !data}
          onFilterChange={setFilter}
          onQueryChange={setQuery}
          onResetFilters={() => {
            setFilter("all");
            setQuery("");
          }}
          onSelectMachine={onSelectMachine}
        />

        <RecentUpgradeJobsSection
          jobs={jobs}
          hostNameMap={hostNameMap}
          onCancelJob={(id) => void handleCancelJob(id)}
        />
      </div>
    </div>
  );
}
