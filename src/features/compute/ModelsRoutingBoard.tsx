import { useCallback, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  evaluateModelRoute,
  runModelAction,
  type ModelConnectedClient,
  type ModelLaneLiveStatus,
  type ModelRouteDecision,
  type ModelRouteEvent,
  type ModelRoutingPolicy,
} from "../../engine/api/controlPlaneApi";
import { ActionEmptyState, InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import {
  RoutingGuardrailsEditor,
  RoutingLaneCard,
  RoutingMcpGuide,
  humanAgoSec,
  humanNodeTag,
  humanRouteDecision,
} from "./ModelsRoutingControls";

export { humanAgoSec, humanNodeTag, humanRouteDecision };

type RoutingDrawer = "none" | "mcp" | "guardrails";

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
  const [openDrawer, setOpenDrawer] = useState<RoutingDrawer>("none");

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
    } catch (err) {
      console.warn("Failed to evaluate model route", err);
      setSimResult(null);
      if (err instanceof Error && err.message) {
        setActionToast(err.message);
      }
    } finally {
      setSimLane("");
    }
  }, []);

  if (!lanes || lanes.length === 0) return null;

  const hasUnavailable = lanes.some((l) => l.decision !== "local_direct" && l.decision !== "cloud_fallback");

  return (
    <InstrumentPanel
      title={tr("跨机算力调度线（M5 重算力 × M4a 24×7 轻量）")}
      subtitle={tr("{0} 条泳道 · 过载自动排队/降级", lanes.length)}
      tone={hasUnavailable ? "warn" : "ok"}
      actions={
        <>
          <button
            type="button"
            onClick={() => setOpenDrawer((cur) => (cur === "mcp" ? "none" : "mcp"))}
            className="u5-btn u5-btn-ghost u5-btn-sm text-[length:var(--u5-fs-xs)]"
          >
            {openDrawer === "mcp" ? tr("收起接入") : tr("MCP 接入指南")}
          </button>
          {policy?.guardrails && (
            <button
              type="button"
              onClick={() => setOpenDrawer((cur) => (cur === "guardrails" ? "none" : "guardrails"))}
              className="u5-btn u5-btn-ghost u5-btn-sm text-[length:var(--u5-fs-xs)]"
            >
              {openDrawer === "guardrails" ? tr("收起红线") : tr("算力红线调参")}
            </button>
          )}
        </>
      }
    >
      {actionToast && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-ok)]/30 bg-[var(--u5-ok-soft)]/60 px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {actionToast}
        </div>
      )}

      {openDrawer === "mcp" && <RoutingMcpGuide />}

      {openDrawer === "guardrails" && policy?.guardrails && (
        <RoutingGuardrailsEditor
          policy={policy}
          onToast={setActionToast}
          onSaved={onRefresh}
          onResetDone={() => {
            setOpenDrawer("none");
            onRefresh();
          }}
        />
      )}

      <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
        {lanes.map((lane) => (
          <RoutingLaneCard
            key={lane.laneId}
            lane={lane}
            busySwap={busyLane === lane.laneId}
            busyProbe={simLane === lane.laneId}
            onSwapPrimary={(id) => void handleSwapPrimary(id)}
            onProbe={(id) => void runProbe(id)}
          />
        ))}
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
            <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {simResult.leaseCommand}
            </span>
          )}
        </div>
      )}
    </InstrumentPanel>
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
    <InstrumentPanel
      title={tr("已接入 AI 客户端与实时调度流水")}
      subtitle={tr("点击客户端卡片可按 App 筛选流水")}
      tone={clients.some((c) => c.activeRecently) ? "ok" : "default"}
      badge={tr("{0} 个客户端 · {1} 条记录", clients.length, events.length)}
      badgeTone={clients.length > 0 ? "blue" : "default"}
      actions={
        events.length > 0 ? (
          <button
            type="button"
            onClick={() => void handleClear()}
            disabled={clearing}
            className="u5-btn u5-btn-ghost u5-btn-sm text-[length:var(--u5-fs-xs)]"
          >
            {clearing ? tr("清空中") : tr("清空流水")}
          </button>
        ) : undefined
      }
    >
      {clients.length === 0 ? (
        <ActionEmptyState
          title={tr("已接入 AI 客户端")}
          detail={tr("尚未收到外部客户端（Orca / Blurt / OCR MCP）的调度请求；首次调用 homelab_models_route 后将自动在此展示")}
        />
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
                        c.activeRecently ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"
                      }`}
                    />
                    <span className="truncate text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                      {c.label}
                    </span>
                    {c.sources.map((s) => (
                      <span
                        key={s}
                        className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-blue-soft)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-semibold uppercase text-[var(--u5-blue)]"
                      >
                        {s}
                      </span>
                    ))}
                  </div>
                  <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
                </div>
                <div className="u5-mono flex w-full flex-wrap items-center justify-between gap-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  <span className="truncate">
                    {humanNodeTag(c.lastNodeId)} → {c.lastModel || c.lastLane || "—"}
                  </span>
                  <span className="shrink-0 text-[var(--u5-ink-3)]">{humanAgoSec(c.lastSeenAt)}</span>
                </div>
                <div className="u5-mono flex w-full flex-wrap items-center justify-between gap-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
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
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/25 p-2.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink-2)]">
            <span>
              {selectedClient ? tr("筛选流水：{0}", selectedClient) : tr("近期调度决策流水")}
            </span>
            {selectedClient && (
              <button
                type="button"
                onClick={() => setSelectedClient("")}
                className="u5-btn u5-btn-ghost px-1.5 py-0 text-[length:var(--u5-fs-xs)]"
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
                  className="flex flex-col gap-0.5 border-b border-[var(--u5-hairline)]/60 pb-1 text-[length:var(--u5-fs-xs)] last:border-b-0 last:pb-0"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                      <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {humanAgoSec(ev.ts)}
                      </span>
                      <span className="u5-mono shrink-0 rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] uppercase text-[var(--u5-ink-2)]">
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
                    <div className="truncate pl-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" title={ev.reason}>
                      {ev.reason}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}
    </InstrumentPanel>
  );
}
