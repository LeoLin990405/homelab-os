import { useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeOpsHost, SpokeThermalHost } from "../../types/network";
import { fmtUptimeZh } from "../../components/v5/UniFiPrimitives";
import {
  fetchFleetHistory,
  runControlPlaneAction,
  type FleetHistorySample,
} from "../../engine/api/controlPlaneApi";

function TempSparkline({ samples }: { samples: FleetHistorySample[] }) {
  const temps = samples.filter((s) => typeof s.tempC === "number");
  const onlinePct = samples.length > 0 ? Math.round((samples.filter((s) => s.online).length / samples.length) * 100) : 0;
  const vals = temps.map((s) => s.tempC as number);
  const minT = vals.length > 0 ? Math.min(...vals) : 0;
  const maxT = vals.length > 0 ? Math.max(...vals) : 0;
  const span = Math.max(4, maxT - minT);

  const pts =
    vals.length >= 2
      ? vals
          .map((v, i) => {
            const x = (i / (vals.length - 1)) * 240;
            const y = 34 - ((v - minT) / span) * 28;
            return `${x.toFixed(1)},${y.toFixed(1)}`;
          })
          .join(" ")
      : "";

  return (
    <div className="flex flex-col gap-1.5 py-2.5 sm:py-0 sm:pr-4 text-[length:var(--u5-fs-xs)]">
      <div className="flex items-center justify-between gap-2">
        <span className="font-medium text-[var(--u5-ink)]">{tr("24h 运行趋势")}</span>
        <span className="u5-mono text-[var(--u5-ink-2)]">
          {tr("在线率")} {onlinePct}%
          {vals.length > 0 ? ` · ${Math.round(minT)}–${Math.round(maxT)}°C` : ""}
        </span>
      </div>
      {pts ? (
        <svg viewBox="0 0 240 38" className="h-[38px] w-full overflow-visible" aria-hidden="true">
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
        <div className="u5-mono text-[var(--u5-ink-3)]">{tr("已采样本 {0} 点，趋势持续累积中", samples.length)}</div>
      )}
    </div>
  );
}

export function MachineDetailPanel({
  node,
  thermal,
  ops,
  onClose,
}: {
  node: FleetNode;
  thermal?: SpokeThermalHost;
  ops?: SpokeOpsHost;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [output, setOutput] = useState<string>("");
  const [errMsg, setErrMsg] = useState<string>("");
  const [copiedId, setCopiedId] = useState(false);
  const [history, setHistory] = useState<FleetHistorySample[]>([]);

  useEffect(() => {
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

  const execAction = async (action: string, args: Record<string, unknown>) => {
    setBusy(true);
    setErrMsg("");
    setOutput("");
    try {
      const rec = await runControlPlaneAction(action, args);
      setOutput(JSON.stringify(rec.result ?? { ok: true, id: rec.id }, null, 2));
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusy(false);
    }
  };

  const copyCrossDesk = () => {
    if (!node.crossdeskId) return;
    void navigator.clipboard?.writeText(node.crossdeskId);
    setCopiedId(true);
    window.setTimeout(() => setCopiedId(false), 2000);
  };

  return (
    <section className="flex flex-col gap-3.5 border-y border-t-2 border-t-[var(--u5-blue)] border-b-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span
            className={`h-2.5 w-2.5 rounded-full ${
              node.online
                ? "bg-[var(--u5-ok)]"
                : node.powerMode === "on-demand"
                  ? "bg-[var(--u5-ink-3)]"
                  : "bg-[var(--u5-bad)]"
            }`}
          />
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{node.name}</span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{node.host}</span>
        </div>
        <button type="button" onClick={onClose} className="u5-tactile text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
          {tr("关闭详情")}
        </button>
      </div>

      <div className="flex flex-wrap gap-x-4 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
        {node.role && <span>{node.role}</span>}
        {node.mac && <span>MAC {node.mac}</span>}
        {node.crossdeskId && <span>CrossDesk {node.crossdeskId}</span>}
        {typeof node.load1 === "number" && <span>{tr("负载")} {node.load1.toFixed(2)}</span>}
        {typeof node.memUsedGb === "number" && typeof node.memTotalGb === "number" && (
          <span>{tr("内存")} {node.memUsedGb.toFixed(1)}/{node.memTotalGb.toFixed(1)}G</span>
        )}
        {typeof node.tempC === "number" && <span>CPU {Math.round(node.tempC)}°C</span>}
        {typeof node.maxTempC === "number" && <span>{tr("热点")} {Math.round(node.maxTempC)}°C</span>}
        {(node.uptimeSec ?? 0) > 0 && <span>{fmtUptimeZh(node.uptimeSec)}</span>}
      </div>

      <div className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] py-1 sm:grid-cols-3 sm:divide-x sm:divide-y-0 sm:py-3">
        <TempSparkline samples={history} />
        {thermal && (
          <div className="py-2.5 sm:px-4 sm:py-0 text-[length:var(--u5-fs-xs)]">
            <div className="font-medium text-[var(--u5-ink)]">{tr("硬件温控")} · {thermal.driver}</div>
            <div className="mt-1 u5-mono text-[var(--u5-ink-2)]">
              {typeof thermal.cpuMaxC === "number" ? `CPU ${Math.round(thermal.cpuMaxC)}°C ` : ""}
              {typeof thermal.gpuMaxC === "number" ? `GPU ${Math.round(thermal.gpuMaxC)}°C ` : ""}
              {typeof thermal.fanRpm === "number" ? `${thermal.fanRpm} RPM ` : ""}
              {thermal.hardGuard ? `Guard:${thermal.hardGuard}` : ""}
            </div>
          </div>
        )}
        {ops && (
          <div className="py-2.5 sm:pl-4 sm:py-0 text-[length:var(--u5-fs-xs)]">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium text-[var(--u5-ink)]">{tr("三层运维态")}</span>
              <div className="flex items-center gap-1.5">
                {ops.detail?.includes("DUP!") && (
                  <span className="u5-mono u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">DUP!</span>
                )}
                {ops.locked === true && (
                  <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">{tr("已锁屏")}</span>
                )}
              </div>
            </div>
            <div className="mt-1 u5-mono text-[var(--u5-ink-2)]">{ops.detail}</div>
          </div>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        {node.mac && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void execAction("machine.wake", { mac: node.mac, nodeId: node.id })}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("WoL 远程唤醒")}
          </button>
        )}
        {node.crossdeskId && (
          <button
            type="button"
            onClick={copyCrossDesk}
            className="u5-tactile u5-badge min-w-[126px] justify-center bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
          >
            {copiedId ? tr("已复制 CrossDesk ID") : tr("复制 CrossDesk ID")}
          </button>
        )}
        {thermal && (
          <>
            <button
              type="button"
              disabled={busy}
              onClick={() => void execAction("thermal.diagnose", { host: thermal.host })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("实时温控诊断")}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => void execAction("thermal.set_policy", { host: thermal.host, thermal: "server_balanced", ttl: 120 })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("温控: 均衡")}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => void execAction("thermal.set_policy", { host: thermal.host, thermal: "heavy_compute", ttl: 120 })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("温控: 重算")}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => void execAction("thermal.set_policy", { host: thermal.host, thermal: "meeting_quiet", ttl: 120 })}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {tr("温控: 静音")}
            </button>
          </>
        )}
        {ops && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void execAction("ops.tri_layer_status", { only: ops.host })}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("实时三层体检")}
          </button>
        )}
        {["m5", "m4a", "n305", "nucbox"].includes(node.id.toLowerCase()) && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void execAction("ops.ego_check", { node: node.id.toLowerCase() })}
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("Ego-lite 测活")}
          </button>
        )}
        {node.webUrl && /^https?:\/\//i.test(node.webUrl) && (
          <a
            href={node.webUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
          >
            {tr("打开 Web 控制台")}
          </a>
        )}
      </div>

      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}
      {output && (
        <pre className="max-h-[220px] overflow-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {output}
        </pre>
      )}
    </section>
  );
}
