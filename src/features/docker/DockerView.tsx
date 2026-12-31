import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { dockerProtection, useGuardedAction } from "../../components/tools/toolsApi";
import type { DockerContainer, NetworkSnapshot } from "../../types/network";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { IconSearch as Search } from "../../components/v5/KubaiIcons";
import {
  ActionEmptyState,
  CapsuleSeg,
  InstrumentPanel,
  KpiMetricTile,
  MobileGlassHeader,
  OutlineSeg,
  SegmentedCapacityBar,
} from "../../components/v5/UniFiPrimitives";
import { DockerContainerList } from "./DockerContainerList";
import { DockerContainerDetail } from "./DockerContainerDetail";
import { K3sClusterPanel } from "../k3s/K3sClusterPanel";

const selectDocker = (s: TelemetryState) => s.snap.docker;
const selectSpoke = (s: TelemetryState) => s.snap.spoke;
const selectFleetNodes = (s: TelemetryState) => s.snap.fleetNodes;

export interface DockerV5Props {
  snap?: NetworkSnapshot;
  initialScope?: "k3s" | "nas-docker" | "local";
  onDockerAction: (id: string, action: "start" | "stop" | "restart", confirmToken?: string) => Promise<boolean>;
}

export function DockerV5({ snap, initialScope = "k3s", onDockerAction }: DockerV5Props) {
  const storeDocker = useTelemetrySlice(selectDocker);
  const storeSpoke = useTelemetrySlice(selectSpoke);
  const storeFleetNodes = useTelemetrySlice(selectFleetNodes);
  const docker = snap ? snap.docker : storeDocker;
  const spoke = snap ? snap.spoke : storeSpoke;
  const fleetNodes = snap ? snap.fleetNodes : storeFleetNodes;
  const compact = useCompactLayout();
  const hasCluster = Boolean(spoke?.k3s || (spoke?.nas ?? []).some((n) => n.dockerAvailable));
  const [scopeMode, setScopeMode] = useState<"k3s" | "nas-docker" | "local">(initialScope);
  useEffect(() => {
    setScopeMode(initialScope);
  }, [initialScope]);
  const activeScope = hasCluster ? scopeMode : "local";
  const nasTotal = (spoke?.nas ?? []).reduce((acc, n) => acc + (n.dockerTotal ?? n.containers?.length ?? 0), 0);
  const nasRunning = (spoke?.nas ?? []).reduce((acc, n) => acc + (n.dockerRunning ?? 0), 0);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<"all" | "running" | "stopped">("all");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [armedStopId, setArmedStopId] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");
  const guard = useGuardedAction(selectedId ?? "list");

  const pendingStop = (id: string) => armedStopId === id || guard.armed === id + ":stop";
  const pendingRestart = (id: string) => guard.armed === id + ":restart";
  const busy = busyKey !== null || guard.running !== null;
  useDeferPageUpdate(busy || !!armedStopId);
  const locked = (c: DockerContainer) => dockerProtection(c.name) === "locked";
  const canStart = (c: DockerContainer) => c.status === "stopped";

  useEffect(() => {
    setArmedStopId(null);
    setActionError("");
  }, [selectedId]);

  useEffect(() => {
    if (!armedStopId) return;
    const t = window.setTimeout(() => setArmedStopId(null), 5000);
    return () => window.clearTimeout(t);
  }, [armedStopId]);

  const runningCount = docker.filter((c) => c.status === "running").length;
  const stoppedCount = Math.max(0, docker.length - runningCount);
  const totalCpu = docker.reduce((s, c) => s + (c.cpuPct || 0), 0);
  const totalMemMb = docker.reduce((s, c) => s + (c.memMb || 0), 0);
  const memDisplay = totalMemMb >= 1024 ? `${(totalMemMb / 1024).toFixed(2)} GB` : `${Math.round(totalMemMb)} MB`;

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return docker.filter((c) => {
      if (filter === "running" && c.status !== "running") return false;
      if (filter === "stopped" && c.status === "running") return false;
      if (q) {
        const hay = `${c.name} ${c.image} ${c.stack} ${c.role} ${c.ports}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [docker, query, filter]);

  const active = useMemo(
    () => (selectedId ? docker.find((c) => c.id === selectedId) ?? null : null),
    [selectedId, docker],
  );

  const runAction = async (c: DockerContainer, act: "start" | "stop" | "restart") => {
    const protection = dockerProtection(c.name);
    if (busy || (protection === "locked" && (act !== "start" || !canStart(c)))) return;
    const key = `${c.id}:${act}`;
    const fail = () => setActionError(tr("{0} 操作未完成，请重试", c.name));
    const run = async (token?: string) => {
      setBusyKey(key);
      try {
        if (!(await onDockerAction(c.id, act, token))) fail();
      } catch (err) {
        console.warn("Docker container action failed", err);
        fail();
      } finally {
        setBusyKey(null);
      }
    };
    setActionError("");
    if (act !== "start" && protection === "guarded") {
      setArmedStopId(null);
      guard.press(key, `docker.${act}`, c.name, run, fail);
      return;
    }
    guard.disarm();
    if (act === "stop" && armedStopId !== c.id) {
      setArmedStopId(c.id);
      return;
    }
    setArmedStopId(null);
    await run();
  };

  return (
    <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-3.5 px-4 py-3 lg:gap-5 lg:px-8 lg:py-6">
      {compact && (
        <MobileGlassHeader
          title={tr("容器服务")}
          right={
            <button
              type="button"
              onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
              aria-label={tr("全局搜索")}
              className="u5-glass-btn"
            >
              <Search size={17} strokeWidth={1.9} />
            </button>
          }
        />
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3 sm:gap-4">
          {!compact && (
            <span className="u5-sec-title whitespace-nowrap">
              {hasCluster ? tr("K3s 与容器") : tr("容器服务")}
            </span>
          )}
          {hasCluster && (
            compact ? (
              <OutlineSeg
                ariaLabel={tr("容器域切换")}
                value={activeScope}
                onChange={setScopeMode}
                options={[
                  { id: "k3s", label: tr("K3s 集群") },
                  { id: "nas-docker", label: `${tr("NAS 容器")} (${nasRunning}/${nasTotal})` },
                  { id: "local", label: tr("网关容器") },
                ]}
              />
            ) : (
              <CapsuleSeg
                value={activeScope}
                onChange={setScopeMode}
                options={[
                  { id: "k3s", label: tr("K3s 集群") },
                  { id: "nas-docker", label: `${tr("NAS 容器")} (${nasRunning}/${nasTotal})` },
                  { id: "local", label: tr("网关容器") },
                ]}
              />
            )
          )}
        </div>
      </div>

      {activeScope !== "local" ? (
        <K3sClusterPanel spoke={spoke} fleetNodes={fleetNodes} view={activeScope} compact={compact} />
      ) : (
        <>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <KpiMetricTile
              label={tr("网关容器")}
              value={`${runningCount}/${docker.length}`}
              unit={tr("运行中")}
              tone={runningCount > 0 ? "ok" : "offline"}
              detail={tr("{0}/{1} 运行中", runningCount, docker.length)}
            />
            <KpiMetricTile
              label={tr("CPU 占用")}
              value={totalCpu.toFixed(1)}
              unit="%"
              tone={totalCpu >= 80 ? "warn" : "blue"}
              detail={`CPU ${totalCpu.toFixed(1)}%`}
            />
            <KpiMetricTile
              label={tr("内存占用")}
              value={totalMemMb >= 1024 ? (totalMemMb / 1024).toFixed(2) : Math.round(totalMemMb)}
              unit={totalMemMb >= 1024 ? "GB" : "MB"}
              tone="blue"
              detail={tr("内存 {0}", memDisplay)}
            />
          </div>

          <InstrumentPanel
            title={tr("网关容器")}
            tone={runningCount > 0 ? "ok" : "offline"}
            badge={tr("{0}/{1} 运行中", runningCount, docker.length)}
            badgeTone={runningCount > 0 ? "ok" : "default"}
            actions={
              <div className="flex w-full flex-col gap-2 sm:w-auto sm:flex-row sm:flex-wrap sm:items-center">
                {compact ? (
                  <OutlineSeg
                    ariaLabel={tr("容器状态筛选")}
                    value={filter}
                    onChange={setFilter}
                    options={[
                      { id: "all", label: tr("全部") },
                      { id: "running", label: tr("运行中") },
                      { id: "stopped", label: tr("已停止") },
                    ]}
                  />
                ) : (
                  <CapsuleSeg
                    value={filter}
                    onChange={setFilter}
                    options={[
                      { id: "all", label: tr("全部") },
                      { id: "running", label: tr("运行中") },
                      { id: "stopped", label: tr("已停止") },
                    ]}
                  />
                )}
                <div
                  className={
                    compact
                      ? "flex h-[var(--u5-ctrl-h)] w-full items-center gap-2 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-3 focus-within:border-[var(--u5-blue)]/50"
                      : "u5-search w-full sm:w-[220px]"
                  }
                >
                  <Search size={compact ? 15 : 13.5} className="shrink-0 text-[var(--u5-ink-3)]" />
                  <input
                    type="search"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder={tr("搜索容器 / 镜像")}
                    aria-label={tr("搜索容器")}
                    className={
                      compact
                        ? "w-full bg-transparent text-[length:var(--u5-fs-lg)] text-[var(--u5-ink)] outline-none placeholder:text-[var(--u5-ink-3)]"
                        : undefined
                    }
                  />
                </div>
              </div>
            }
          >
            {docker.length > 0 && (
              <SegmentedCapacityBar
                total={docker.length}
                unit=""
                heightClass="h-2"
                segments={[
                  {
                    id: "running",
                    label: tr("运行中"),
                    value: runningCount,
                    tone: "ok",
                    displayValue: String(runningCount),
                  },
                  {
                    id: "stopped",
                    label: tr("已停止"),
                    value: stoppedCount,
                    tone: "offline",
                    displayValue: String(stoppedCount),
                  },
                ]}
              />
            )}

            {actionError && !active && (
              <p
                role="alert"
                className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]"
              >
                {actionError}
              </p>
            )}

            {filtered.length === 0 ? (
              <ActionEmptyState
                title={tr("未找到匹配的容器")}
                actionLabel={query || filter !== "all" ? tr("清空筛选") : undefined}
                onAction={
                  query || filter !== "all"
                    ? () => {
                        setQuery("");
                        setFilter("all");
                      }
                    : undefined
                }
              />
            ) : (
              <DockerContainerList
                compact={compact}
                containers={filtered}
                busy={busy}
                busyKey={busyKey}
                locked={locked}
                canStart={canStart}
                pendingStop={pendingStop}
                pendingRestart={pendingRestart}
                onSelect={setSelectedId}
                onAction={(c, act) => void runAction(c, act)}
              />
            )}
          </InstrumentPanel>

          <DockerContainerDetail
            active={active}
            compact={compact}
            busy={busy}
            actionError={actionError}
            locked={locked}
            canStart={canStart}
            pendingStop={pendingStop}
            pendingRestart={pendingRestart}
            onAction={(c, act) => void runAction(c, act)}
            onClose={() => setSelectedId(null)}
          />
        </>
      )}
    </div>
  );
}
