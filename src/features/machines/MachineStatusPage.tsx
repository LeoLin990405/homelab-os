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
import {
  ActionEmptyState,
  fmtUptimeZh,
  InstrumentPanel,
  KpiMetricTile,
  MiniSparkline,
  PrecisionGauge,
} from "../../components/v5/UniFiPrimitives";
import {
  fetchFleetHistory,
  runControlPlaneAction,
  type FleetHistorySample,
} from "../../engine/api/controlPlaneApi";
import { MachineResourcePanel } from "../../components/MachineResourcePanel";
import { MachineServicesSection } from "./MachineServicesSection";
import { isOpenWrtRouterNode, OpenWrtRouterPanel } from "./OpenWrtRouterPanel";
import { humanizeMountLabel } from "./machineHumanize";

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
  const latestV = vals.length > 0 ? vals[vals.length - 1] : null;
  const fmtV = (v: number) => (activeMeta?.id === "load1" ? v.toFixed(2) : `${Math.round(v)}`);

  return (
    <InstrumentPanel
      title={tr("24h 运行趋势")}
      badge={samples.length > 0 ? `${tr("在线率")} ${onlinePct}%` : undefined}
      badgeTone={onlinePct >= 95 ? "ok" : onlinePct >= 80 ? "warn" : "offline"}
      actions={
        available.length > 1 ? (
          <div className="flex items-center gap-1 text-[length:var(--u5-fs-xs)]">
            {available.map((m) => (
              <button
                key={m.id}
                type="button"
                onClick={() => setPicked(m.id)}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-0.5 font-medium ${
                  activeMeta?.id === m.id
                    ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                    : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)]"
                }`}
              >
                {m.label}
              </button>
            ))}
          </div>
        ) : undefined
      }
    >
      {vals.length >= 2 && activeMeta ? (
        <div className="flex flex-col gap-2">
          <div className="u5-mono flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>
              {tr("最新")}{" "}
              <strong className="text-[var(--u5-ink)]">
                {latestV !== null ? `${fmtV(latestV)}${activeMeta.unit}` : "—"}
              </strong>
            </span>
            <span>
              {tr("区间")} {fmtV(minV)}–{fmtV(maxV)}
              {activeMeta.unit} · {tr("{0} 点", vals.length)}
            </span>
          </div>
          <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2.5 [&_svg]:h-[54px] [&_svg]:w-full">
            <MiniSparkline values={vals} tone="blue" width={460} height={54} />
          </div>
        </div>
      ) : (
        <ActionEmptyState
          title={tr("趋势数据持续累积中")}
          detail={tr("已采样本 {0} 点，达到 2 个有效采样点后自动生成曲线。", samples.length)}
        />
      )}
    </InstrumentPanel>
  );
}

function MachineInterfacesSection({ interfaces }: { interfaces?: FleetNode["interfaces"] }) {
  if (!interfaces || interfaces.length === 0) return null;
  const activeCount = interfaces.filter((i) => i.online).length;
  return (
    <InstrumentPanel
      title={tr("网络连接与网口")}
      tone={activeCount > 0 ? "ok" : "offline"}
      badge={tr("{0}/{1} 活跃", activeCount, interfaces.length)}
      badgeTone={activeCount > 0 ? "ok" : "offline"}
    >
      <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
        {interfaces.map((iface, idx) => (
          <div key={`${iface.ip ?? iface.mac ?? idx}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className={`h-2 w-2 shrink-0 rounded-full ${iface.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"}`} />
              <span className="font-medium text-[var(--u5-ink)]">{iface.label}</span>
              {iface.primary && (
                <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">{tr("主接口")}</span>
              )}
              {iface.uplink && <span className="text-[var(--u5-ink-2)]">→ {iface.uplink}</span>}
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
              {typeof iface.signalDbm === "number" && iface.signalDbm < 0 && <span>{iface.signalDbm} dBm</span>}
              {((iface.rxMbps ?? 0) > 0.05 || (iface.txMbps ?? 0) > 0.05) && (
                <span>
                  ↑{(iface.txMbps ?? 0).toFixed(1)} ↓{(iface.rxMbps ?? 0).toFixed(1)} Mbps
                </span>
              )}
            </div>
          </div>
        ))}
      </div>
    </InstrumentPanel>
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
    <section className="grid grid-cols-1 gap-4 lg:grid-cols-12">
      {(volumes?.length ?? 0) > 0 && (
        <div className={(longhorn?.length ?? 0) > 0 ? "lg:col-span-6" : "lg:col-span-12"}>
          <InstrumentPanel title={tr("实时挂载卷")} badge={String(volumes!.length)}>
            <div className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-3">
              {volumes!.map((v) => (
                <div key={v.mount} className="flex flex-col gap-1">
                  <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                    <span className="truncate font-medium text-[var(--u5-ink)]">{humanizeMountLabel(v.mount)}</span>
                    <span className="u5-mono shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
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
          </InstrumentPanel>
        </div>
      )}

      {(longhorn?.length ?? 0) > 0 && (
        <div className="lg:col-span-6">
          <InstrumentPanel title={tr("Longhorn 分布式存储卷")} badge={String(longhorn!.length)}>
            <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
              {longhorn!.map((lv) => (
                <div key={lv.name} className="u5-mono flex items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
                  <span className="truncate text-[var(--u5-ink)]">
                    {lv.namespace && lv.pvc ? `${lv.namespace}/${lv.pvc}` : lv.name}
                  </span>
                  <span className={`shrink-0 whitespace-nowrap ${lv.robustness === "healthy" ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                    {lv.actualGb ?? 0}/{lv.sizeGb ?? 0}G · {lv.robustness}
                  </span>
                </div>
              ))}
            </div>
          </InstrumentPanel>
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
  copiedId,
  onCopyCrossDesk,
}: {
  node: FleetNode;
  showWol: boolean;
  isBrowserNode: boolean;
  osInspectChips: OsInspectChip[];
  ops?: SpokeOpsHost;
  thermal?: SpokeThermalHost;
  copiedId: boolean;
  onCopyCrossDesk: () => void;
}) {
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);

  const hints: Array<{ label: string; cmd: string }> = [];
  if (showWol && !node.online) {
    hints.push({
      label: tr("远程唤醒此设备"),
      cmd: `hl action run machine.wake '{"nodeId":"${node.id}","mac":"${node.mac}"}'`,
    });
  }
  if (osInspectChips.length > 0) {
    hints.push({
      label: tr("巡检系统与可更新包"),
      cmd: `hl action run machine.os_inspect '{"host":"${node.id}","kind":"${osInspectChips[0].kind}"}'`,
    });
  }
  hints.push({
    label: tr("检查内存与磁盘缓存"),
    cmd: `hl action run machine.memory_inspect '{"host":"${node.id}"}'`,
  });
  if (thermal && ((node.tags ?? []).includes("macos") || typeof thermal.fanRpm === "number")) {
    hints.push({
      label: tr("查看或调节硬件风扇"),
      cmd: `hl action run thermal.fan_control '{"host":"${thermal.host}","mode":"status"}'`,
    });
  } else if (thermal) {
    hints.push({
      label: tr("诊断硬件温控状态"),
      cmd: `hl action run thermal.diagnose '{"host":"${thermal.host}"}'`,
    });
  }
  if (isBrowserNode) {
    hints.push({
      label: tr("检查浏览器分身就绪态"),
      cmd: `hl action run ops.ego_check '{"node":"${node.id.toLowerCase()}"}'`,
    });
  } else if (ops) {
    hints.push({
      label: tr("执行三层连通体检"),
      cmd: `hl action run ops.tri_layer_status '{"only":"${ops.host}"}'`,
    });
  }

  const copyCmd = async (cmd: string) => {
    try {
      await navigator.clipboard.writeText(cmd);
      setCopiedCmd(cmd);
      window.setTimeout(() => setCopiedCmd((cur) => (cur === cmd ? null : cur)), 1800);
    } catch (err) {
      console.warn("Failed to copy host CLI hint", err);
    }
  };

  return (
    <InstrumentPanel
      title={tr("AI 运维指令参考（CLI / MCP）")}
      actions={
        node.crossdeskId ? (
          <button
            type="button"
            onClick={onCopyCrossDesk}
            className="u5-tactile text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
          >
            {copiedId ? tr("已复制远程码") : tr("远程码 {0}", node.crossdeskId)}
          </button>
        ) : undefined
      }
    >
      <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
        {hints.slice(0, 4).map((h) => (
          <div key={h.cmd} className="flex items-center justify-between gap-3 py-2 text-[length:var(--u5-fs-xs)]">
            <div className="min-w-0">
              <div className="font-medium text-[var(--u5-ink)]">{h.label}</div>
              <div className="u5-mono truncate text-[var(--u5-ink-3)]">{h.cmd}</div>
            </div>
            <button
              type="button"
              onClick={() => void copyCmd(h.cmd)}
              className="u5-tactile shrink-0 font-medium text-[var(--u5-blue)] hover:underline"
            >
              {copiedCmd === h.cmd ? tr("已复制") : tr("复制给 AI")}
            </button>
          </div>
        ))}
      </div>
    </InstrumentPanel>
  );
}

function MachineTelemetryDeck({
  node,
  effectiveHost,
  thermal,
  history,
  isStandby,
  isMac,
}: {
  node: FleetNode;
  effectiveHost?: SpokeHostDetail;
  thermal?: SpokeThermalHost;
  history: FleetHistorySample[];
  isStandby: boolean;
  isMac: boolean;
}) {
  const load1 = node.load1 ?? effectiveHost?.load1;
  const memUsed = node.memUsedGb ?? effectiveHost?.memUsedGb;
  const memTotal = node.memTotalGb ?? effectiveHost?.memTotalGb;
  const memPct =
    memUsed != null && memTotal != null && memTotal > 0 ? Math.min(100, Math.round((memUsed / memTotal) * 100)) : null;
  const diskUsed = node.diskUsedGb ?? effectiveHost?.diskUsedGb;
  const diskTotal = node.diskTotalGb ?? effectiveHost?.diskTotalGb;
  const diskPct =
    effectiveHost?.diskPct != null
      ? Math.round(effectiveHost.diskPct)
      : diskUsed != null && diskTotal != null && diskTotal > 0
        ? Math.min(100, Math.round((diskUsed / diskTotal) * 100))
        : null;
  const cpuTemp = isMac ? (thermal?.cpuAvgC ?? node.tempC ?? thermal?.cpuMaxC) : (node.tempC ?? thermal?.cpuMaxC);
  const uptimeSec = node.uptimeSec ?? effectiveHost?.uptimeSec;
  const batteryPct = effectiveHost?.batteryPct ?? thermal?.batteryPct;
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

  const latencySeries = history
    .map((s) => s.latencyMs)
    .filter((v): v is number => typeof v === "number")
    .slice(-24);
  const loadSeries = history
    .map((s) => s.load1)
    .filter((v): v is number => typeof v === "number")
    .slice(-24);

  if (!hasSystemMetrics) {
    return (
      <section className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <KpiMetricTile
          label={tr("在线与延迟")}
          value={
            node.online
              ? typeof node.latencyMs === "number"
                ? Math.round(node.latencyMs)
                : tr("在线")
              : isStandby
                ? tr("按需休眠")
                : tr("离线")
          }
          unit={node.online && typeof node.latencyMs === "number" ? "ms" : undefined}
          tone={node.online ? "ok" : isStandby ? "offline" : "bad"}
          sparkline={latencySeries}
          detail={node.mac || node.host}
        />
        <KpiMetricTile
          label={tr("监控模式")}
          value={isStandby ? tr("按需冷备") : tr("端点探活")}
          tone={isStandby ? "offline" : "blue"}
          detail={isStandby ? tr("每 5 分钟低噪探活") : node.role || node.host}
        />
      </section>
    );
  }

  return (
    <InstrumentPanel
      title={tr("实时硬件遥测")}
      tone={node.online ? "ok" : isStandby ? "offline" : "bad"}
      badge={
        node.online
          ? typeof node.latencyMs === "number"
            ? `${Math.round(node.latencyMs)} ms`
            : tr("在线")
          : isStandby
            ? tr("按需休眠")
            : tr("离线")
      }
      badgeTone={node.online ? "ok" : isStandby ? "offline" : "bad"}
      subtitle={uptimeSec && uptimeSec > 0 ? `${tr("已运行")} ${fmtUptimeZh(uptimeSec)}` : node.mac || undefined}
    >
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:col-span-5">
          <KpiMetricTile
            label={tr("在线与延迟")}
            value={
              node.online
                ? typeof node.latencyMs === "number"
                  ? Math.round(node.latencyMs)
                  : tr("在线")
                : isStandby
                  ? tr("休眠")
                  : tr("离线")
            }
            unit={node.online && typeof node.latencyMs === "number" ? "ms" : undefined}
            tone={node.online ? "ok" : isStandby ? "offline" : "bad"}
            sparkline={latencySeries}
            detail={uptimeSec && uptimeSec > 0 ? fmtUptimeZh(uptimeSec) : node.mac || node.host}
          />
          <KpiMetricTile
            label={tr("系统负载 (Load1)")}
            value={typeof load1 === "number" ? load1.toFixed(2) : "—"}
            tone={typeof load1 === "number" && load1 >= 8 ? "warn" : "blue"}
            sparkline={loadSeries}
            detail={
              typeof batteryPct === "number"
                ? `${tr("电池")} ${batteryPct}%${effectiveHost?.charging ? " ⚡" : ""}${effectiveHost?.cores ? ` · ${effectiveHost.cores}C` : ""}`
                : effectiveHost?.cores
                  ? `${effectiveHost.cores} cores`
                  : thermalParts[0] || tr("实时负荷")
            }
          />
        </div>

        <div className="grid grid-cols-3 gap-2.5 lg:col-span-7">
          <PrecisionGauge
            label={tr("核心温度")}
            value={typeof cpuTemp === "number" ? cpuTemp : 0}
            max={100}
            unit="°C"
            displayValue={typeof cpuTemp === "number" ? String(Math.round(cpuTemp)) : "—"}
            warnAt={isMac ? 80 : 72}
            badAt={isMac ? 92 : 85}
            tone={typeof cpuTemp === "number" ? undefined : "offline"}
            sublabel={thermalParts.join(" · ") || (typeof cpuTemp === "number" ? tr("散热正常") : tr("无传感器"))}
          />
          <PrecisionGauge
            label={tr("内存占用")}
            value={memPct ?? 0}
            max={100}
            unit="%"
            displayValue={memPct !== null ? String(memPct) : "—"}
            warnAt={80}
            badAt={92}
            tone={memPct !== null ? undefined : "offline"}
            sublabel={
              memUsed != null && memTotal != null
                ? `${memUsed.toFixed(1)} / ${memTotal.toFixed(0)} GB`
                : tr("待采样")
            }
          />
          <PrecisionGauge
            label={tr("主磁盘占用")}
            value={diskPct ?? 0}
            max={100}
            unit="%"
            displayValue={diskPct !== null ? String(diskPct) : "—"}
            warnAt={80}
            badAt={92}
            tone={diskPct !== null ? undefined : "offline"}
            sublabel={
              diskUsed != null && diskTotal != null
                ? `${formatSizeGb(diskUsed)} / ${formatSizeGb(diskTotal)}`
                : tr("待采样")
            }
          />
        </div>
      </div>
    </InstrumentPanel>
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
  const [copiedId, setCopiedId] = useState(false);

  useEffect(() => {
    setLiveHostDetail(null);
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
  const lowId = node.id.toLowerCase();
  const isMac = lowId === "m5" || lowId === "m4a";
  const isBrowserNode = ["m5", "m4a", "n305", "nucbox"].includes(lowId);
  const osInspectChips = getOsInspectChips(node.id);
  const hasOsInspect = osInspectChips.length > 0;
  const showWol = Boolean(node.mac && !localMode);
  const hasActions = Boolean(showWol || node.crossdeskId || isBrowserNode || hasOsInspect || ops || thermal);

  const execAction = async (action: string, args: Record<string, unknown>) => {
    setBusyAction(action);
    try {
      const rec = await runControlPlaneAction(action, args);
      if (action === "machine.services" && rec.result && typeof rec.result === "object") {
        setLiveHostDetail(rec.result as SpokeHostDetail);
      }
    } catch (err) {
      console.warn("Deep service probe failed", err);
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
            <div className="u5-mono flex flex-wrap gap-x-4 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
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
            {node.webUrl && /^https?:\/\//i.test(node.webUrl) && onOpenPortal && (
              <button
                type="button"
                onClick={onOpenPortal}
                className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
              >
                {tr("站内工作台")}
              </button>
            )}
          </div>
        </header>

        {/* Precision Telemetry Strip + Gauges */}
        <MachineTelemetryDeck
          node={node}
          effectiveHost={effectiveHost}
          thermal={thermal}
          history={history}
          isStandby={isStandby}
          isMac={isMac}
        />

        {/* Trend + Safe Control Actions */}
        <section className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          <div className={hasActions ? "lg:col-span-6" : "lg:col-span-12"}>
            <MultiMetricTrendStrip samples={history} />
          </div>
          {hasActions && (
            <div className="lg:col-span-6">
              <MachineActionControls
                node={node}
                showWol={showWol}
                isBrowserNode={isBrowserNode}
                osInspectChips={osInspectChips}
                ops={ops}
                thermal={thermal}
                copiedId={copiedId}
                onCopyCrossDesk={copyCrossDesk}
              />
            </div>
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

        {/* Network Interfaces */}
        <MachineInterfacesSection interfaces={node.interfaces} />

        {/* Storage Volumes & Attached Longhorn PVCs */}
        <MachineStorageSection volumes={node.volumes} longhorn={longhorn} />
      </div>
    </div>
  );
}
