import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeOpsHost, SpokeThermalHost } from "../../types/network";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { CapsuleSeg, OutlineSeg, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";
import { SpokeHealthStrip } from "../overview/SpokeHealthStrip";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

const selectMachinesSlice = (s: TelemetryState) => ({
  fleetNodes: s.snap.fleetNodes,
  spoke: s.snap.spoke,
});

function formatGb(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(1)}T` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)}G`;
}

function MachineDetailPanel({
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

  return (
    <section className="u5-m-card flex flex-col gap-3.5 border border-[var(--u5-blue)]/40 p-4">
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
        <button type="button" onClick={onClose} className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
          {tr("关闭详情")}
        </button>
      </div>

      <div className="flex flex-wrap gap-x-4 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
        {node.role && <span>{node.role}</span>}
        {node.mac && <span>MAC {node.mac}</span>}
        {typeof node.load1 === "number" && <span>{tr("负载")} {node.load1.toFixed(2)}</span>}
        {typeof node.memUsedGb === "number" && typeof node.memTotalGb === "number" && (
          <span>{tr("内存")} {node.memUsedGb.toFixed(1)}/{node.memTotalGb.toFixed(1)}G</span>
        )}
        {typeof node.tempC === "number" && <span>CPU {Math.round(node.tempC)}°C</span>}
        {typeof node.maxTempC === "number" && <span>{tr("热点")} {Math.round(node.maxTempC)}°C</span>}
        {(node.uptimeSec ?? 0) > 0 && <span>{fmtUptimeZh(node.uptimeSec)}</span>}
      </div>

      {(thermal || ops) && (
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          {thermal && (
            <div className="rounded-[6px] border border-[var(--u5-hairline)] p-2.5 text-[length:var(--u5-fs-xs)]">
              <div className="font-medium text-[var(--u5-ink)]">{tr("硬件温控")} · {thermal.driver}</div>
              <div className="u5-mono text-[var(--u5-ink-2)]">
                {typeof thermal.cpuMaxC === "number" ? `CPU ${Math.round(thermal.cpuMaxC)}°C ` : ""}
                {typeof thermal.gpuMaxC === "number" ? `GPU ${Math.round(thermal.gpuMaxC)}°C ` : ""}
                {typeof thermal.fanRpm === "number" ? `${thermal.fanRpm} RPM ` : ""}
                {thermal.hardGuard ? `Guard:${thermal.hardGuard}` : ""}
              </div>
            </div>
          )}
          {ops && (
            <div className="rounded-[6px] border border-[var(--u5-hairline)] p-2.5 text-[length:var(--u5-fs-xs)]">
              <div className="font-medium text-[var(--u5-ink)]">{tr("三层运维态")}</div>
              <div className="u5-mono text-[var(--u5-ink-2)]">{ops.detail}</div>
            </div>
          )}
        </div>
      )}

      <div className="flex flex-wrap items-center gap-2">
        {node.mac && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void execAction("machine.wake", { mac: node.mac, nodeId: node.id })}
            className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("WoL 远程唤醒")}
          </button>
        )}
        {thermal && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void execAction("thermal.diagnose", { host: thermal.host })}
            className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("实时温控诊断")}
          </button>
        )}
        {ops && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void execAction("ops.tri_layer_status", { only: ops.host })}
            className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("实时三层体检")}
          </button>
        )}
        {node.webUrl && /^https?:\/\//i.test(node.webUrl) && (
          <a
            href={node.webUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
          >
            {tr("打开 Web 控制台")}
          </a>
        )}
      </div>

      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}
      {output && (
        <pre className="max-h-[220px] overflow-auto rounded-[6px] bg-[var(--u5-subtle)] p-2.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {output}
        </pre>
      )}
    </section>
  );
}

export function MachinesView({ compact }: { compact: boolean }) {
  const { fleetNodes, spoke } = useTelemetrySlice(selectMachinesSlice, shallowEqual);
  const [groupFilter, setGroupFilter] = useState("all");
  const [selectedId, setSelectedId] = useState<string | null>(null);

  const list = useMemo(() => fleetNodes ?? [], [fleetNodes]);
  const thermalByHost = useMemo(
    () => new Map((spoke?.thermal ?? []).map((t) => [t.host.toLowerCase(), t])),
    [spoke?.thermal],
  );
  const opsByHost = useMemo(
    () => new Map((spoke?.ops ?? []).map((o) => [o.host.toLowerCase(), o])),
    [spoke?.ops],
  );

  const groups = useMemo(() => {
    const out: string[] = [];
    for (const n of list) {
      const g = n.group || tr("其他节点");
      if (!out.includes(g)) out.push(g);
    }
    return out;
  }, [list]);

  const options = useMemo(
    () => [{ id: "all", label: tr("全部") }, ...groups.map((g) => ({ id: g, label: g }))],
    [groups],
  );

  const visible = useMemo(
    () => (groupFilter === "all" ? list : list.filter((n) => (n.group || tr("其他节点")) === groupFilter)),
    [list, groupFilter],
  );

  const activeNode = useMemo(
    () => (selectedId ? list.find((n) => n.id === selectedId) ?? null : null),
    [list, selectedId],
  );

  return (
    <div className="u5-pane-scroll mx-auto flex w-full max-w-[1440px] flex-1 flex-col gap-5 px-4 py-4 md:px-7 md:py-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <h2 className="u5-sec-title">{tr("全网机器矩阵")}</h2>
          <span className="u5-mono u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
            {tr("{0}/{1} 在线", list.filter((n) => n.online).length, list.length)}
          </span>
        </div>
        <div className="max-w-full overflow-x-auto">
          {compact ? (
            <OutlineSeg ariaLabel={tr("机器分组筛选")} value={groupFilter} onChange={setGroupFilter} options={options} />
          ) : (
            <CapsuleSeg value={groupFilter} onChange={setGroupFilter} options={options} />
          )}
        </div>
      </div>

      {activeNode && (
        <MachineDetailPanel
          node={activeNode}
          thermal={thermalByHost.get(activeNode.id.toLowerCase())}
          ops={opsByHost.get(activeNode.id.toLowerCase())}
          onClose={() => setSelectedId(null)}
        />
      )}

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
        {visible.map((node) => {
          const isSel = selectedId === node.id;
          const isStandby = !node.online && node.powerMode === "on-demand";
          const th = thermalByHost.get(node.id.toLowerCase());
          const hot = node.maxTempC ?? node.tempC ?? th?.cpuMaxC;
          return (
            <button
              key={node.id}
              type="button"
              onClick={() => setSelectedId(isSel ? null : node.id)}
              className={`u5-m-card flex flex-col gap-2 p-3.5 text-left transition hover:bg-[var(--u5-hover)] ${
                isSel ? "border-[var(--u5-blue)]" : ""
              }`}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span
                    className={`mt-0.5 h-2.5 w-2.5 shrink-0 rounded-full ${
                      node.online ? "bg-[var(--u5-ok)]" : isStandby ? "bg-[var(--u5-ink-3)]" : "bg-[var(--u5-bad)]"
                    }`}
                  />
                  <div className="min-w-0">
                    <div className={`truncate text-[length:var(--u5-fs-sm)] font-semibold ${isSel ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"}`}>
                      {node.name}
                    </div>
                    <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {[node.group, node.host].filter(Boolean).join(" · ")}
                    </div>
                  </div>
                </div>
                <span
                  className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] ${
                    node.online ? "text-[var(--u5-ok)]" : isStandby ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-bad)]"
                  }`}
                >
                  {node.online
                    ? typeof node.latencyMs === "number"
                      ? `${node.latencyMs.toFixed(0)}ms`
                      : tr("在线")
                    : isStandby
                      ? tr("按需休眠")
                      : tr("离线")}
                </span>
              </div>
              {isStandby && node.mac && (
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("点击可 WoL 唤醒")}</div>
              )}

              {node.online && (
                <div className="flex flex-wrap gap-x-3 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {typeof node.load1 === "number" && <span>{tr("负载")} {node.load1.toFixed(2)}</span>}
                  {typeof node.memUsedGb === "number" && typeof node.memTotalGb === "number" && (
                    <span>{node.memUsedGb.toFixed(1)}/{node.memTotalGb.toFixed(1)}G</span>
                  )}
                  {typeof hot === "number" && (
                    <span className={hot >= 70 ? "text-[var(--u5-warn)]" : undefined}>{Math.round(hot)}°C</span>
                  )}
                  {(node.failedUnits ?? 0) > 0 && (
                    <span className="text-[var(--u5-bad)]">{tr("异常单元 {0}", node.failedUnits!)}</span>
                  )}
                </div>
              )}

              {(node.volumes ?? []).length > 0 && (
                <div className="flex flex-col gap-1">
                  {node.volumes!.slice(0, 3).map((v) => (
                    <div key={v.mount} className="flex items-center justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span className="truncate">{v.mount}</span>
                      <span className={v.usedPct >= 85 ? "text-[var(--u5-warn)]" : undefined}>
                        {formatGb(v.usedGb)}/{formatGb(v.totalGb)} ({Math.round(v.usedPct)}%)
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </button>
          );
        })}
      </div>

      {groupFilter === "all" && <SpokeHealthStrip spoke={spoke} compact={compact} />}
    </div>
  );
}
