import { useCallback, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  evaluateModelRoute,
  runModelAction,
  saveModelRoutingPolicy,
  type ModelComputeGuardrails,
  type ModelConnectedClient,
  type ModelLaneLiveStatus,
  type ModelRouteDecision,
  type ModelRouteEvent,
  type ModelRoutingPolicy,
} from "../../engine/api/controlPlaneApi";

export function humanRouteDecision(decision: string): { label: string; cls: string } {
  if (decision === "local_direct") return { label: tr("本地直连"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
  if (decision === "local_queued") return { label: tr("租约排队"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  if (decision === "cloud_fallback") return { label: tr("云端降级"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
  return { label: tr("不可用"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
}

export function humanNodeTag(nodeId?: string): string {
  const k = (nodeId || "").toLowerCase();
  if (k === "m5") return "M5 Max";
  if (k === "m4a") return "M4a 24x7";
  if (k === "cloud") return tr("云端");
  return nodeId || "—";
}

export function humanAgoSec(tsMs: number): string {
  if (!tsMs) return "—";
  const sec = Math.max(0, Math.round((Date.now() - tsMs) / 1000));
  if (sec < 60) return tr("{0} 秒前", sec);
  const min = Math.floor(sec / 60);
  if (min < 60) return tr("{0} 分钟前", min);
  return tr("{0} 小时前", Math.floor(min / 60));
}

const MCP_SNIPPET = `{
  "name": "homelab_models_route",
  "arguments": {
    "lane": "heavy_reasoning",
    "callerApp": "my-agent",
    "allowCloudFallback": true
  }
}`;

export function RoutingWorkflowBoard({
  lanes,
  policy,
  onRefresh,
}: {
  lanes: ModelLaneLiveStatus[];
  policy?: ModelRoutingPolicy;
  onRefresh: () => void;
}) {
  const [simResult, setSimResult] = useState<ModelRouteDecision | null>(null);
  const [simLane, setSimLane] = useState<string>("");
  const [busyLane, setBusyLane] = useState<string>("");
  const [actionToast, setActionToast] = useState<string>("");
  const [showGuardrails, setShowGuardrails] = useState(false);
  const [showMcpGuide, setShowMcpGuide] = useState(false);
  const [copied, setCopied] = useState(false);
  const [savingPolicy, setSavingPolicy] = useState(false);
  const [draft, setDraft] = useState<ModelComputeGuardrails | null>(null);

  const openGuardrails = useCallback(() => {
    if (!showGuardrails && policy?.guardrails) {
      setDraft({ ...policy.guardrails });
    }
    setShowGuardrails((v) => !v);
  }, [showGuardrails, policy]);

  const handleSaveGuardrails = useCallback(async () => {
    if (!policy || !draft) return;
    setSavingPolicy(true);
    setActionToast("");
    try {
      await saveModelRoutingPolicy({ ...policy, guardrails: draft });
      setActionToast(tr("算力保护红线已保存生效"));
      onRefresh();
    } catch (err) {
      setActionToast(err instanceof Error ? err.message : tr("保存失败"));
    } finally {
      setSavingPolicy(false);
    }
  }, [policy, draft, onRefresh]);

  const handleResetPolicy = useCallback(async () => {
    setSavingPolicy(true);
    setActionToast("");
    try {
      const res = await runModelAction({ action: "reset_policy" });
      setActionToast(res.message || tr("已恢复默认策略"));
      setShowGuardrails(false);
      onRefresh();
    } catch (err) {
      setActionToast(err instanceof Error ? err.message : tr("重置失败"));
    } finally {
      setSavingPolicy(false);
    }
  }, [onRefresh]);

  const handleSwapPrimary = useCallback(
    async (laneId: string) => {
      setBusyLane(laneId);
      setActionToast("");
      try {
        const res = await runModelAction({ action: "swap_lane_primary", laneId });
        setActionToast(res.message || tr("已切换主备目标"));
        onRefresh();
      } catch (err) {
        setActionToast(err instanceof Error ? err.message : tr("切换失败"));
      } finally {
        setBusyLane("");
      }
    },
    [onRefresh],
  );

  const runProbe = useCallback(async (laneId: string) => {
    setSimLane(laneId);
    try {
      const res = await evaluateModelRoute(laneId, "console-probe");
      setSimResult(res);
    } catch {
      setSimResult(null);
    } finally {
      setSimLane("");
    }
  }, []);

  const copySnippet = useCallback(() => {
    void navigator.clipboard?.writeText(MCP_SNIPPET).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    });
  }, []);

  if (!lanes || lanes.length === 0) return null;

  return (
    <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("跨机算力调度线（M5 重算力 × M4a 24×7 轻量）")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("{0} 条泳道 · 过载自动排队/降级", lanes.length)}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => setShowMcpGuide((v) => !v)}
            className="u5-btn u5-btn-ghost u5-btn-sm text-[11px]"
          >
            {showMcpGuide ? tr("收起接入") : tr("MCP 接入指南")}
          </button>
          {policy?.guardrails && (
            <button
              type="button"
              onClick={openGuardrails}
              className="u5-btn u5-btn-ghost u5-btn-sm text-[11px]"
            >
              {showGuardrails ? tr("收起红线") : tr("算力红线调参")}
            </button>
          )}
        </div>
      </div>

      {actionToast && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-ok)]/30 bg-[var(--u5-ok-soft)]/60 px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {actionToast}
        </div>
      )}

      {showMcpGuide && (
        <div className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/35 p-3 text-[length:var(--u5-fs-xs)]">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-semibold text-[var(--u5-ink)]">
              {tr("新 App / Agent 接入 Homelab OS 算力路由（MCP 只读工具）")}
            </span>
            <button type="button" onClick={copySnippet} className="u5-btn u5-btn-ghost u5-btn-sm text-[11px]">
              {copied ? tr("已复制") : tr("复制调用示例")}
            </button>
          </div>
          <div className="u5-mono text-[11px] text-[var(--u5-ink-2)]">
            Endpoint: https://leo-rt-n100.tail47c47e.ts.net:8443/mcp · Tools: homelab_models_route / homelab_models_status / homelab_models_policy
          </div>
          <pre className="u5-mono overflow-x-auto rounded bg-[var(--u5-surface)] p-2 text-[11px] text-[var(--u5-ink)]">
            {MCP_SNIPPET}
          </pre>
        </div>
      )}

      {showGuardrails && draft && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 px-3 py-2.5 text-[length:var(--u5-fs-xs)]">
          <div className="flex flex-wrap items-center gap-3">
            <label className="flex items-center gap-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("内存上限 %")}</span>
              <input
                type="number"
                min={50}
                max={98}
                value={draft.maxMemoryUsedPct}
                onChange={(e) => setDraft({ ...draft, maxMemoryUsedPct: Number(e.target.value) || 88 })}
                className="u5-mono w-16 rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[var(--u5-ink)]"
              />
            </label>
            <label className="flex items-center gap-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("Swap 红线 GB")}</span>
              <input
                type="number"
                min={1}
                max={32}
                step={0.5}
                value={draft.maxSwapGb}
                onChange={(e) => setDraft({ ...draft, maxSwapGb: Number(e.target.value) || 6 })}
                className="u5-mono w-16 rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[var(--u5-ink)]"
              />
            </label>
            <label className="flex items-center gap-1.5">
              <input
                type="checkbox"
                checked={draft.blockOnCriticalPressure}
                onChange={(e) => setDraft({ ...draft, blockOnCriticalPressure: e.target.checked })}
              />
              <span className="text-[var(--u5-ink-2)]">{tr("高压自动降级")}</span>
            </label>
            <label className="flex items-center gap-1.5">
              <input
                type="checkbox"
                checked={draft.blockOnSeriousThermal}
                onChange={(e) => setDraft({ ...draft, blockOnSeriousThermal: e.target.checked })}
              />
              <span className="text-[var(--u5-ink-2)]">{tr("热节流自动降级")}</span>
            </label>
          </div>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={() => void handleResetPolicy()}
              disabled={savingPolicy}
              className="u5-btn u5-btn-ghost u5-btn-sm text-[11px]"
            >
              {tr("恢复默认")}
            </button>
            <button
              type="button"
              onClick={() => void handleSaveGuardrails()}
              disabled={savingPolicy}
              className="u5-btn u5-btn-primary u5-btn-sm text-[11px]"
            >
              {savingPolicy ? tr("保存中") : tr("保存策略")}
            </button>
          </div>
        </div>
      )}

      <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
        {lanes.map((lane) => {
          const dec = humanRouteDecision(lane.decision);
          const tgt = lane.activeTarget;
          const canSwap = Boolean(lane.fallbackHint) && !lane.fallbackHint?.toUpperCase().startsWith("CLOUD");
          return (
            <div
              key={lane.laneId}
              className="flex min-w-0 flex-col justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-2.5"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="u5-mono rounded bg-[var(--u5-surface)] px-1 py-0.5 text-[10px] font-semibold text-[var(--u5-ink-3)]">
                      P{lane.priority}
                    </span>
                    <span className="truncate text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                      {lane.name}
                    </span>
                  </div>
                  <div className="mt-0.5 truncate text-[11px] text-[var(--u5-ink-3)]">
                    {lane.apps.join(" · ")}
                  </div>
                </div>
                <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
              </div>

              <div className="flex flex-col gap-0.5 rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-2 py-1.5 text-[11px]">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-[var(--u5-ink)]">
                    {tgt ? humanNodeTag(tgt.nodeId) : tr("无可用节点")}
                  </span>
                  <span className="u5-mono text-[10px] text-[var(--u5-ink-3)]">
                    {tgt?.requireLease ? tr("需 GPU 租约") : tgt?.tier === "L0_resident" ? tr("L0 常驻") : tr("免排队")}
                  </span>
                </div>
                <div className="u5-mono truncate text-[var(--u5-ink-2)]">
                  {tgt ? tgt.model : lane.reason}
                </div>
                {lane.fallbackHint && (
                  <div className="truncate text-[10px] text-[var(--u5-ink-3)]">
                    {tr("备选")}: {lane.fallbackHint}
                  </div>
                )}
              </div>

              <div className="flex items-center justify-between gap-1.5 text-[11px]">
                <span className="truncate text-[var(--u5-ink-3)]" title={lane.reason}>
                  {lane.reason}
                </span>
                <div className="flex shrink-0 items-center gap-1">
                  {canSwap && (
                    <button
                      type="button"
                      onClick={() => void handleSwapPrimary(lane.laneId)}
                      disabled={busyLane === lane.laneId}
                      className="u5-btn u5-btn-ghost px-1.5 py-0.5 text-[11px]"
                      title={tr("将当前首选与备选节点对调并持久化")}
                    >
                      {busyLane === lane.laneId ? tr("切换中") : tr("切主备")}
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => void runProbe(lane.laneId)}
                    disabled={simLane === lane.laneId}
                    className="u5-btn u5-btn-ghost px-1.5 py-0.5 text-[11px]"
                  >
                    {simLane === lane.laneId ? tr("测算中") : tr("验证")}
                  </button>
                </div>
              </div>
            </div>
          );
        })}
      </div>

      {simResult && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/50 px-3 py-2 text-[length:var(--u5-fs-xs)]">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="font-semibold text-[var(--u5-ink)]">
              {tr("实测路由")} · {simResult.laneName}:
            </span>
            <span className="u5-mono text-[var(--u5-ink-2)]">
              {simResult.selected
                ? `${humanNodeTag(simResult.selected.nodeId)} → ${simResult.selected.model} (${simResult.selected.endpoint})`
                : simResult.reason}
            </span>
          </div>
          {simResult.leaseCommand && (
            <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">
              {simResult.leaseCommand}
            </span>
          )}
        </div>
      )}
    </div>
  );
}

export function ConnectedClientsAndFeed({
  clients,
  events,
  onRefresh,
}: {
  clients: ModelConnectedClient[];
  events: ModelRouteEvent[];
  onRefresh: () => void;
}) {
  const [selectedClient, setSelectedClient] = useState<string>("");
  const [clearing, setClearing] = useState(false);

  const filteredEvents = selectedClient
    ? events.filter((ev) => {
        const k = (ev.callerApp || "").toLowerCase();
        if (selectedClient === "orca") return k.startsWith("orca") || k.includes("conductor");
        if (selectedClient === "blurt") return k.startsWith("blurt");
        if (selectedClient === "ocr") return k.startsWith("ocr") || k.includes("mineru");
        return k === selectedClient;
      })
    : events;

  const handleClear = useCallback(async () => {
    setClearing(true);
    try {
      await runModelAction({ action: "clear_route_history" });
      setSelectedClient("");
      onRefresh();
    } finally {
      setClearing(false);
    }
  }, [onRefresh]);

  return (
    <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("已接入 AI 客户端与实时调度流水")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("点击客户端卡片可按 App 筛选流水")}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("{0} 个客户端 · {1} 条记录", clients.length, events.length)}
          </span>
          {events.length > 0 && (
            <button
              type="button"
              onClick={() => void handleClear()}
              disabled={clearing}
              className="u5-btn u5-btn-ghost u5-btn-sm text-[11px]"
            >
              {clearing ? tr("清空中") : tr("清空流水")}
            </button>
          )}
        </div>
      </div>

      {clients.length === 0 ? (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("尚未收到外部客户端（Orca / Blurt / OCR MCP）的调度请求；首次调用 homelab_models_route 后将自动在此展示")}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
          {clients.map((c) => {
            const dec = humanRouteDecision(c.lastDecision || "local_direct");
            const active = selectedClient === c.callerApp;
            return (
              <button
                key={c.callerApp}
                type="button"
                onClick={() => setSelectedClient((prev) => (prev === c.callerApp ? "" : c.callerApp))}
                className={`flex min-w-0 flex-col gap-1.5 rounded-[var(--u5-r-xs)] border p-2.5 text-left transition ${
                  active
                    ? "border-[var(--u5-blue)] bg-[var(--u5-blue-soft)]/40"
                    : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 hover:border-[var(--u5-blue)]/50"
                }`}
              >
                <div className="flex w-full items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <span
                      className={`h-2 w-2 shrink-0 rounded-full ${
                        c.activeRecently ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"
                      }`}
                    />
                    <span className="truncate text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                      {c.label}
                    </span>
                    {c.sources.map((s) => (
                      <span
                        key={s}
                        className="u5-mono rounded bg-[var(--u5-blue-soft)] px-1 py-0.5 text-[10px] font-semibold uppercase text-[var(--u5-blue)]"
                      >
                        {s}
                      </span>
                    ))}
                  </div>
                  <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
                </div>
                <div className="u5-mono flex w-full flex-wrap items-center justify-between gap-1 text-[11px] text-[var(--u5-ink-2)]">
                  <span className="truncate">
                    {humanNodeTag(c.lastNodeId)} → {c.lastModel || c.lastLane || "—"}
                  </span>
                  <span className="shrink-0 text-[var(--u5-ink-3)]">{humanAgoSec(c.lastSeenAt)}</span>
                </div>
                <div className="u5-mono flex w-full flex-wrap items-center justify-between gap-1 text-[10px] text-[var(--u5-ink-3)]">
                  <span>
                    {tr("累计 {0} 次（直连 {1} · 排队 {2} · 云端 {3}）", c.totalCalls, c.directCount, c.queuedCount, c.cloudCount)}
                  </span>
                  <span className="truncate">{c.lanes.join(", ")}</span>
                </div>
              </button>
            );
          })}
        </div>
      )}

      {filteredEvents.length > 0 && (
        <div className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/25 p-2.5">
          <div className="flex items-center justify-between text-[11px] font-semibold text-[var(--u5-ink-2)]">
            <span>
              {selectedClient ? tr("筛选流水：{0}", selectedClient) : tr("近期调度决策流水")}
            </span>
            {selectedClient && (
              <button
                type="button"
                onClick={() => setSelectedClient("")}
                className="u5-btn u5-btn-ghost px-1.5 py-0 text-[10px]"
              >
                {tr("显示全部")}
              </button>
            )}
          </div>
          <div className="flex flex-col gap-1">
            {filteredEvents.slice(0, 10).map((ev, idx) => {
              const dec = humanRouteDecision(ev.decision);
              return (
                <div
                  key={`${ev.ts}-${ev.callerApp}-${idx}`}
                  className="flex flex-col gap-0.5 border-b border-[var(--u5-hairline)]/60 pb-1 last:border-b-0 last:pb-0 text-[11px]"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                      <span className="u5-mono shrink-0 text-[10px] text-[var(--u5-ink-3)]">
                        {humanAgoSec(ev.ts)}
                      </span>
                      <span className="u5-mono shrink-0 rounded bg-[var(--u5-surface)] px-1 py-0.5 text-[10px] uppercase text-[var(--u5-ink-2)]">
                        {ev.source}
                      </span>
                      <span className="font-medium text-[var(--u5-ink)]">{ev.callerApp}</span>
                      <span className="text-[var(--u5-ink-3)]">·</span>
                      <span className="u5-mono text-[var(--u5-ink-2)]">{ev.lane}</span>
                      <span className="text-[var(--u5-ink-3)]">→</span>
                      <span className="u5-mono truncate text-[var(--u5-ink)]">
                        {humanNodeTag(ev.nodeId)} / {ev.model || "—"}
                      </span>
                    </div>
                    <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
                  </div>
                  {ev.reason && (
                    <div className="truncate pl-1 text-[10px] text-[var(--u5-ink-3)]" title={ev.reason}>
                      {ev.reason}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
