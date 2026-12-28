import { useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type {
  FleetNode,
  SpokeHostDetail,
  SpokeLonghornVolume,
  SpokeNASSnapshot,
  SpokeOpsHost,
  SpokeThermalHost,
} from "../../types/network";
import { fmtUptimeZh } from "../../components/v5/UniFiPrimitives";
import {
  fetchFleetHistory,
  runControlPlaneAction,
  type FleetHistorySample,
} from "../../engine/api/controlPlaneApi";
import { StructuredResultView } from "../../components/v5/StructuredResultView";
import { MachineResourcePanel } from "../../components/MachineResourcePanel";
import { MachineServicesSection } from "./MachineServicesSection";
import { isOpenWrtRouterNode, OpenWrtRouterPanel } from "./OpenWrtRouterPanel";

function formatSizeGb(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`;
}

type TrendMetricKey = "tempC" | "load1" | "memPct" | "latencyMs";

function MultiMetricTrendStrip({ samples }: { samples: FleetHistorySample[] }) {
  const available: Array<{ id: TrendMetricKey; label: string; unit: string }> = [];
  if (samples.some((s) => typeof s.tempC === "number")) available.push({ id: "tempC", label: tr("温度"), unit: "°C" });
  if (samples.some((s) => typeof s.load1 === "number")) available.push({ id: "load1", label: tr("负载"), unit: "" });
  if (samples.some((s) => typeof s.memPct === "number")) available.push({ id: "memPct", label: tr("内存"), unit: "%" });
  if (samples.some((s) => typeof s.latencyMs === "number")) available.push({ id: "latencyMs", label: tr("延迟"), unit: "ms" });

  const [picked, setPicked] = useState<TrendMetricKey>("tempC");
  const activeMeta = available.find((m) => m.id === picked) ?? available[0];
  const vals = activeMeta
    ? samples.map((s) => s[activeMeta.id]).filter((v): v is number => typeof v === "number")
    : [];
  const onlinePct = samples.length > 0 ? Math.round((samples.filter((s) => s.online).length / samples.length) * 100) : 0;
  const minV = vals.length > 0 ? Math.min(...vals) : 0;
  const maxV = vals.length > 0 ? Math.max(...vals) : 0;
  const span = Math.max(activeMeta?.id === "load1" ? 0.5 : 4, maxV - minV);
  const fmtV = (v: number) => (activeMeta?.id === "load1" ? v.toFixed(2) : `${Math.round(v)}`);

  const pts =
    vals.length >= 2
      ? vals
          .map((v, i) => {
            const x = (i / (vals.length - 1)) * 320;
            const y = 34 - ((v - minV) / span) * 26;
            return `${x.toFixed(1)},${y.toFixed(1)}`;
          })
          .join(" ")
      : "";

  return (
    <div className="flex flex-col gap-2 text-[length:var(--u5-fs-xs)]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("24h 运行趋势")}</span>
          {available.length > 1 && (
            <div className="flex items-center gap-1">
              {available.map((m) => (
                <button
                  key={m.id}
                  type="button"
                  onClick={() => setPicked(m.id)}
                  className={`u5-tactile rounded-[var(--u5-r-xs)] px-1.5 py-0.5 ${
                    activeMeta?.id === m.id
                      ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                      : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)]"
                  }`}
                >
                  {m.label}
                </button>
              ))}
            </div>
          )}
        </div>
        <span className="u5-mono text-[var(--u5-ink-2)]">
          {tr("在线率")} {onlinePct}%
          {vals.length > 0 && activeMeta ? ` · ${fmtV(minV)}–${fmtV(maxV)}${activeMeta.unit}` : ""}
        </span>
      </div>
      {pts ? (
        <svg viewBox="0 0 320 38" className="h-[42px] w-full overflow-visible" aria-hidden="true">
          <polyline
            fill="none"
            stroke="var(--u5-blue)"
            strokeWidth="1.75"
            strokeLinecap="round"
            strokeLinejoin="round"
            points={pts}
          />
        </svg>
      ) : (
        <div className="py-2 u5-mono text-[var(--u5-ink-3)]">{tr("已采样本 {0} 点，趋势持续累积中", samples.length)}</div>
      )}
    </div>
  );
}

function MachineInterfacesSection({ interfaces }: { interfaces?: FleetNode["interfaces"] }) {
  if (!interfaces || interfaces.length === 0) return null;
  return (
    <section className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex items-center justify-between">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("网络连接与网口")} ({interfaces.length})
        </span>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("{0}/{1} 活跃", interfaces.filter((i) => i.online).length, interfaces.length)}
        </span>
      </div>
      <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
        {interfaces.map((iface, idx) => (
          <div key={`${iface.ip ?? iface.mac ?? idx}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className={`h-2 w-2 shrink-0 rounded-full ${iface.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"}`} />
              <span className="font-medium text-[var(--u5-ink)]">{iface.label}</span>
              {iface.primary && (
                <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">{tr("主接口")}</span>
              )}
              {iface.uplink && (
                <span className="text-[var(--u5-ink-2)]">→ {iface.uplink}</span>
              )}
              {iface.ip && (
                <span className="u5-mono text-[var(--u5-ink-3)]" title={iface.mac || undefined}>
                  {iface.ip}
                </span>
              )}
            </div>
            <div className="u5-mono flex shrink-0 items-center gap-3 text-[var(--u5-ink-2)]">
              {typeof iface.speedMbps === "number" && iface.speedMbps > 0 && (
                <span>{iface.speedMbps >= 1000 ? `${iface.speedMbps / 1000}GbE` : `${iface.speedMbps}M`}</span>
              )}
              {typeof iface.signalDbm === "number" && iface.signalDbm < 0 && (
                <span>{iface.signalDbm} dBm</span>
              )}
              {((iface.rxMbps ?? 0) > 0.05 || (iface.txMbps ?? 0) > 0.05) && (
                <span>↑{(iface.txMbps ?? 0).toFixed(1)} ↓{(iface.rxMbps ?? 0).toFixed(1)} Mbps</span>
              )}
            </div>
          </div>
        ))}
      </div>
    </section>
  );
}

function MachineStorageSection({
  volumes,
  longhorn,
}: {
  volumes?: FleetNode["volumes"];
  longhorn?: SpokeLonghornVolume[];
}) {
  if ((volumes?.length ?? 0) === 0 && (longhorn?.length ?? 0) === 0) return null;
  return (
    <section className="grid grid-cols-1 gap-8 border-t border-[var(--u5-hairline)] pt-5 lg:grid-cols-12">
      {(volumes?.length ?? 0) > 0 && (
        <div className={`flex flex-col gap-2.5 ${(longhorn?.length ?? 0) > 0 ? "lg:col-span-6" : "lg:col-span-12"}`}>
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("实时挂载卷")} ({volumes!.length})
          </span>
          <div className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-3">
            {volumes!.map((v) => (
              <div key={v.mount} className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2 u5-mono text-[length:var(--u5-fs-xs)]">
                  <span className="truncate text-[var(--u5-ink)]">{v.mount}</span>
                  <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                    {formatSizeGb(v.usedGb)} / {formatSizeGb(v.totalGb)} ({v.usedPct.toFixed(1)}%)
                  </span>
                </div>
                <div className="u5-meter-track">
                  <div
                    className={`u5-meter-fill ${v.usedPct >= 92 ? "bg-[var(--u5-bad)]" : v.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"}`}
                    style={{ transform: `scaleX(${Math.max(0.02, Math.min(1, v.usedPct / 100))})` }}
                  />
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {(longhorn?.length ?? 0) > 0 && (
        <div className="flex flex-col gap-2.5 lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("Longhorn 分布式存储卷")} ({longhorn!.length})
          </span>
          <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
            {longhorn!.map((lv) => (
              <div key={lv.name} className="flex items-center justify-between gap-2 py-2 u5-mono text-[length:var(--u5-fs-xs)]">
                <span className="truncate text-[var(--u5-ink)]">{lv.namespace && lv.pvc ? `${lv.namespace}/${lv.pvc}` : lv.name}</span>
                <span className={`shrink-0 whitespace-nowrap ${lv.robustness === "healthy" ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                  {lv.actualGb ?? 0}/{lv.sizeGb ?? 0}G · {lv.robustness}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}

interface OsInspectChip {
  kind: "updates" | "uci" | "pmset" | "wsl" | "info";
  label: string;
}

function getOsInspectChips(nodeId: string): OsInspectChip[] {
  const id = nodeId.toLowerCase();
  if (id === "r4s" || id === "datang" || id === "n100") {
    return [
      { kind: "updates", label: tr("opkg 更新") },
      { kind: "uci", label: tr("UCI 配置") },
    ];
  }
  if (id === "m5" || id === "m4a") {
    return [
      { kind: "updates", label: tr("Brew 更新") },
      { kind: "pmset", label: tr("电源状态") },
    ];
  }
  if (id === "n305" || id === "nucbox") {
    return [
      { kind: "wsl", label: tr("WSL2 状态") },
      { kind: "info", label: tr("系统信息") },
    ];
  }
  if (id.startsWith("leo-") || id.startsWith("vps-") || id === "ha500" || id === "gen8") {
    return [
      { kind: "updates", label: tr("系统更新") },
      { kind: "info", label: tr("系统信息") },
    ];
  }
  return [];
}

function MachineActionControls({
  node,
  showWol,
  isBrowserNode,
  osInspectChips,
  ops,
  thermal,
  busyAction,
  copiedId,
  errMsg,
  actionResult,
  onCopyCrossDesk,
  onExec,
  onCloseResult,
}: {
  node: FleetNode;
  showWol: boolean;
  isBrowserNode: boolean;
  osInspectChips: OsInspectChip[];
  ops?: SpokeOpsHost;
  thermal?: SpokeThermalHost;
  busyAction: string | null;
  copiedId: boolean;
  errMsg: string;
  actionResult: { title: string; data: unknown } | null;
  onCopyCrossDesk: () => void;
  onExec: (action: string, args: Record<string, unknown>) => void;
  onCloseResult: () => void;
}) {
  return (
    <div className="flex flex-col gap-2.5 lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-6">
      <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">{tr("运维与温控操作")}</span>
      <div className="flex flex-wrap items-center gap-1.5">
        {showWol && (
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => onExec("machine.wake", { mac: node.mac, nodeId: node.id })}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("WoL 远程唤醒")}
          </button>
        )}
        {node.crossdeskId && (
          <button
            type="button"
            onClick={onCopyCrossDesk}
            className="u5-tactile u5-badge min-w-[126px] justify-center bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
          >
            {copiedId ? tr("已复制 CrossDesk ID") : tr("复制 CrossDesk ID")}
          </button>
        )}
        {isBrowserNode && (
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => onExec("ops.ego_check", { node: node.id.toLowerCase() })}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("Ego-lite 测活")}
          </button>
        )}
        {osInspectChips.map((chip) => (
          <button
            key={chip.kind}
            type="button"
            disabled={busyAction !== null}
            onClick={() => onExec("machine.os_inspect", { host: node.id, kind: chip.kind })}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {chip.label}
          </button>
        ))}
        {ops && (
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => onExec("ops.tri_layer_status", { only: ops.host })}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("实时三层体检")}
          </button>
        )}
        {thermal && (
          <>
            {((node.tags ?? []).includes("macos") || typeof thermal.fanRpm === "number") && (
              <>
                <button
                  type="button"
                  disabled={busyAction !== null}
                  onClick={() => onExec("thermal.fan_control", { host: thermal.host, mode: "boost", ttlMin: 30 })}
                  className="u5-tactile u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
                >
                  {tr("风扇: 强冷 72% (30m)")}
                </button>
                <button
                  type="button"
                  disabled={busyAction !== null}
                  onClick={() => onExec("thermal.fan_control", { host: thermal.host, mode: "max", ttlMin: 15 })}
                  className="u5-tactile u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
                >
                  {tr("风扇: 满速 95% (15m)")}
                </button>
                <button
                  type="button"
                  disabled={busyAction !== null}
                  onClick={() => onExec("thermal.fan_control", { host: thermal.host, mode: "auto" })}
                  className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
                >
                  {tr("风扇: 还原自动")}
                </button>
              </>
            )}
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => onExec("thermal.diagnose", { host: thermal.host })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("实时温控诊断")}
            </button>
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => onExec("thermal.set_policy", { host: thermal.host, thermal: "server_balanced", ttl: 120 })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("温控: 均衡")}
            </button>
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => onExec("thermal.set_policy", { host: thermal.host, thermal: "heavy_compute", ttl: 120 })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("温控: 重算")}
            </button>
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => onExec("thermal.set_policy", { host: thermal.host, thermal: "meeting_quiet", ttl: 120 })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("温控: 静音")}
            </button>
          </>
        )}
      </div>
      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}
      {actionResult && (
        <StructuredResultView title={actionResult.title} data={actionResult.data} onClose={onCloseResult} />
      )}
    </div>
  );
}

export function MachineStatusPage({
  node,
  hostDetail,
  thermal,
  ops,
  nas,
  longhorn,
  localMode = false,
  autoTriage = false,
  onConsumedAutoTriage,
  onOpenPortal,
  onOpenTerminal,
  onBack,
  headerExtra,
}: {
  node: FleetNode;
  hostDetail?: SpokeHostDetail;
  thermal?: SpokeThermalHost;
  ops?: SpokeOpsHost;
  nas?: SpokeNASSnapshot;
  longhorn?: SpokeLonghornVolume[];
  localMode?: boolean;
  autoTriage?: boolean;
  onConsumedAutoTriage?: () => void;
  onOpenPortal?: () => void;
  onOpenTerminal?: () => void;
  onBack?: () => void;
  headerExtra?: React.ReactNode;
}) {
  const [history, setHistory] = useState<FleetHistorySample[]>([]);
  const [liveHostDetail, setLiveHostDetail] = useState<SpokeHostDetail | null>(null);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [actionResult, setActionResult] = useState<{ title: string; data: unknown } | null>(null);
  const [errMsg, setErrMsg] = useState("");
  const [copiedId, setCopiedId] = useState(false);

  useEffect(() => {
    setLiveHostDetail(null);
    setActionResult(null);
    setErrMsg("");
    const ctrl = new AbortController();
    fetchFleetHistory(node.id, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setHistory(res.nodes?.[node.id] ?? []);
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load fleet node history", err);
      });
    return () => ctrl.abort();
  }, [node.id]);

  const effectiveHost = liveHostDetail ?? hostDetail;
  const isStandby = !node.online && node.powerMode === "on-demand";
  const load1 = node.load1 ?? effectiveHost?.load1;
  const memUsed = node.memUsedGb ?? effectiveHost?.memUsedGb;
  const memTotal = node.memTotalGb ?? effectiveHost?.memTotalGb;
  const memPct = memUsed != null && memTotal != null && memTotal > 0 ? Math.min(100, Math.round((memUsed / memTotal) * 100)) : null;
  const diskUsed = node.diskUsedGb ?? effectiveHost?.diskUsedGb;
  const diskTotal = node.diskTotalGb ?? effectiveHost?.diskTotalGb;
  const diskPct =
    effectiveHost?.diskPct != null
      ? Math.round(effectiveHost.diskPct)
      : diskUsed != null && diskTotal != null && diskTotal > 0
        ? Math.min(100, Math.round((diskUsed / diskTotal) * 100))
        : null;
  const lowId = node.id.toLowerCase();
  const isMac = lowId === "m5" || lowId === "m4a";
  const cpuTemp = isMac ? (thermal?.cpuAvgC ?? node.tempC ?? thermal?.cpuMaxC) : (node.tempC ?? thermal?.cpuMaxC);
  const uptimeSec = node.uptimeSec ?? effectiveHost?.uptimeSec;
  const batteryPct = effectiveHost?.batteryPct ?? thermal?.batteryPct;
  const isBrowserNode = ["m5", "m4a", "n305", "nucbox"].includes(lowId);
  const osInspectChips = getOsInspectChips(node.id);
  const hasOsInspect = osInspectChips.length > 0;
  const showWol = Boolean(node.mac && !localMode);
  const hasActions = Boolean(showWol || node.crossdeskId || isBrowserNode || hasOsInspect || ops || thermal);
  const hasSystemMetrics = load1 != null || memPct !== null || diskPct !== null || typeof cpuTemp === "number";
  const fanText =
    typeof thermal?.fanRpm === "number"
      ? typeof thermal?.fan2Rpm === "number"
        ? `${thermal.fanRpm}/${thermal.fan2Rpm} RPM`
        : `${thermal.fanRpm} RPM`
      : "";
  const thermalParts = [
    isMac && typeof thermal?.cpuMaxC === "number" ? `${tr("峰值")} ${Math.round(thermal.cpuMaxC)}°C` : "",
    typeof thermal?.batteryMaxC === "number" ? `${tr("机身")} ${Math.round(thermal.batteryMaxC)}°C` : "",
    typeof thermal?.gpuMaxC === "number" && !isMac ? `GPU ${Math.round(thermal.gpuMaxC)}°C` : "",
    fanText,
  ].filter(Boolean);

  const execAction = async (action: string, args: Record<string, unknown>) => {
    setBusyAction(action);
    setErrMsg("");
    setActionResult(null);
    try {
      const rec = await runControlPlaneAction(action, args);
      if (action === "machine.services" && rec.result && typeof rec.result === "object") {
        setLiveHostDetail(rec.result as SpokeHostDetail);
      } else {
        const kindTag = typeof args.kind === "string" ? ` (${args.kind})` : "";
        setActionResult({ title: `${action}${kindTag} · ${node.id}`, data: rec.result ?? { ok: true, id: rec.id } });
      }
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyAction(null);
    }
  };

  const copyCrossDesk = () => {
    if (!node.crossdeskId) return;
    void navigator.clipboard?.writeText(node.crossdeskId);
    setCopiedId(true);
    window.setTimeout(() => setCopiedId(false), 2000);
  };

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            {!localMode && onBack && (
              <button
                type="button"
                onClick={onBack}
                className="u5-tactile self-start text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
              >
                ← {tr("返回机器矩阵")}
              </button>
            )}
            <div className="flex flex-wrap items-center gap-2.5">
              <span
                className={`h-2.5 w-2.5 shrink-0 rounded-full ${
                  node.online ? "bg-[var(--u5-ok)]" : isStandby ? "bg-[var(--u5-offline)]" : "bg-[var(--u5-bad)]"
                }`}
              />
              <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
                {localMode ? `${tr("本机状态")} · ${node.name}` : node.name}
              </h1>
              <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{node.id}</span>
              {node.group && <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{node.group}</span>}
            </div>
            <div className="flex flex-wrap gap-x-4 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>{effectiveHost?.localIp || node.host}</span>
              {effectiveHost?.tailscaleIp && <span>TS {effectiveHost.tailscaleIp}</span>}
              {effectiveHost?.os && <span>{effectiveHost.os}</span>}
              {effectiveHost?.cpuModel && <span>{effectiveHost.cpuModel}</span>}
              {node.provider && <span>{node.provider}</span>}
              {node.role && <span>{node.role}</span>}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {headerExtra}
            {onOpenTerminal && !(node.tags ?? []).includes("ap") && (
              <button
                type="button"
                onClick={onOpenTerminal}
                className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
              >
                {tr("免密终端")}
              </button>
            )}
            {node.webUrl && /^https?:\/\//i.test(node.webUrl) && onOpenPortal && (
              <button
                type="button"
                onClick={onOpenPortal}
                className="u5-btn u5-btn-primary h-[30px] text-[length:var(--u5-fs-xs)]"
              >
                {tr("站内工作台打开")}
              </button>
            )}
            {node.webUrl && /^https?:\/\//i.test(node.webUrl) && (
              <a
                href={node.webUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
              >
                {tr("打开 Web 控制台")}
              </a>
            )}
          </div>
        </header>

        {/* Hairline Machine Telemetry Strip */}
        {hasSystemMetrics ? (
          <section className="u5-kpi-strip">
            <div className="u5-kpi-cell">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("在线与延迟")}</span>
              <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${node.online ? "text-[var(--u5-ok)]" : isStandby ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-bad)]"}`}>
                {node.online ? (typeof node.latencyMs === "number" ? `${Math.round(node.latencyMs)} ms` : tr("在线")) : isStandby ? tr("按需休眠") : tr("离线")}
              </span>
              {(uptimeSec && uptimeSec > 0) || node.mac ? (
                <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {uptimeSec && uptimeSec > 0 ? fmtUptimeZh(uptimeSec) : node.mac}
                </span>
              ) : null}
            </div>

            <div className="u5-kpi-cell">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("负载与温控")}</span>
              <span className="u5-mono flex items-baseline gap-2 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                <span>{typeof load1 === "number" ? load1.toFixed(2) : "-"}</span>
                {typeof cpuTemp === "number" && (
                  <>
                    <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">/</span>
                    <span className={`text-[length:var(--u5-fs-md)] ${cpuTemp >= 75 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}`}>
                      {Math.round(cpuTemp)}°C
                    </span>
                  </>
                )}
              </span>
              {(thermalParts.length > 0 || typeof batteryPct === "number" || effectiveHost?.cores) && (
                <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {thermalParts.length > 0 && <span>{thermalParts.join(" · ")}</span>}
                  {typeof batteryPct === "number" && (
                    <span className="whitespace-nowrap text-[var(--u5-ok)]">
                      {tr("电池")} {batteryPct}%{effectiveHost?.charging ? " ⚡" : ""}
                    </span>
                  )}
                  {thermalParts.length === 0 && typeof batteryPct !== "number" && effectiveHost?.cores && (
                    <span>{effectiveHost.cores} cores</span>
                  )}
                </div>
              )}
            </div>

            <div className="u5-kpi-cell">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("内存占用")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {memPct !== null ? `${memPct}%` : "-"}
              </span>
              {memPct !== null && (
                <div className="u5-meter-track my-0.5">
                  <div
                    className={`u5-meter-fill ${memPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                    style={{ transform: `scaleX(${Math.max(0.03, memPct / 100)})` }}
                  />
                </div>
              )}
              {memUsed != null && memTotal != null && (
                <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {memUsed.toFixed(1)} / {memTotal.toFixed(1)} GB
                  {effectiveHost?.memWiredGb ? ` · W ${effectiveHost.memWiredGb.toFixed(1)}G` : ""}
                </span>
              )}
            </div>

            <div className="u5-kpi-cell">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("主磁盘占用")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {diskPct !== null ? `${diskPct}%` : "-"}
              </span>
              {diskPct !== null && (
                <div className="u5-meter-track my-0.5">
                  <div
                    className={`u5-meter-fill ${diskPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"}`}
                    style={{ transform: `scaleX(${Math.max(0.03, diskPct / 100)})` }}
                  />
                </div>
              )}
              {diskUsed != null && diskTotal != null && (
                <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {formatSizeGb(diskUsed)} / {formatSizeGb(diskTotal)}
                </span>
              )}
            </div>
          </section>
        ) : (
          <section className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:grid-cols-2 sm:divide-x sm:divide-y-0">
            <div className="flex flex-col gap-1 py-4 sm:pr-6">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("在线与延迟")}</span>
              <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${node.online ? "text-[var(--u5-ok)]" : isStandby ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-bad)]"}`}>
                {node.online ? (typeof node.latencyMs === "number" ? `${Math.round(node.latencyMs)} ms` : tr("在线")) : isStandby ? tr("按需休眠") : tr("离线")}
              </span>
            </div>
            <div className="flex flex-col gap-1 py-4 sm:pl-6">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("监控模式")}</span>
              <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                {isStandby ? tr("按需冷备节点 · 每 5 分钟低噪探活") : tr("网络 / Web 端点探活")}
              </span>
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{node.role || node.host}</span>
            </div>
          </section>
        )}

        {/* Trend + Safe Control Actions */}
        <section className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className={hasActions ? "lg:col-span-6" : "lg:col-span-12"}>
            <MultiMetricTrendStrip samples={history} />
          </div>
          {hasActions && (
            <MachineActionControls
              node={node}
              showWol={showWol}
              isBrowserNode={isBrowserNode}
              osInspectChips={osInspectChips}
              ops={ops}
              thermal={thermal}
              busyAction={busyAction}
              copiedId={copiedId}
              errMsg={errMsg}
              actionResult={actionResult}
              onCopyCrossDesk={copyCrossDesk}
              onExec={(act, args) => void execAction(act, args)}
              onCloseResult={() => setActionResult(null)}
            />
          )}
        </section>

        {/* OpenWrt Native Router Ops (zero LuCI password) */}
        {isOpenWrtRouterNode(node) && <OpenWrtRouterPanel node={node} />}

        {/* Memory, Storage Cache & AI Triage Governance */}
        <MachineResourcePanel
          node={node}
          autoTriage={autoTriage}
          onConsumedAutoTriage={onConsumedAutoTriage}
        />

        {/* Unified Per-Machine Services, Listening Ports & Top Processes */}
        <MachineServicesSection
          node={node}
          hostDetail={effectiveHost}
          nas={nas}
          ops={ops}
          probing={busyAction === "machine.services"}
          onDeepProbe={() => void execAction("machine.services", { host: node.id, addr: node.host })}
        />

        {/* Storage Volumes & Attached Longhorn PVCs */}
        <MachineInterfacesSection interfaces={node.interfaces} />

        <MachineStorageSection volumes={node.volumes} longhorn={longhorn} />
      </div>
    </div>
  );
}
