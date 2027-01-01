import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchWorkQueue,
  replayDeadLetterJob,
  setVideoBoostMode,
  type WorkQueueEvent,
  type WorkQueueSnapshot,
} from "../../engine/api/workQueueApi";
import { InstrumentPanel } from "../../components/v5/UniFiPrimitives";

const LANE_META: Record<string, { label: string; apps: string }> = {
  L0_realtime: { label: "L0 实时交互", apps: "Blurt ASR · SenseNova" },
  L1_video: { label: "L1 在线视频", apps: "YouTube QUIC · B站直连 · QSV" },
  L2_interactive: { label: "L2 检索推理", apps: "Orca · MemFW · Flash 精排" },
  L3_batch: { label: "L3 编译批处理", apps: "CI Pipeline · NucBox OCR" },
  L4_background: { label: "L4 潮汐后台", apps: "夜间索引 · 备份归档" },
};

function fmtTime(tsMs: number): string {
  const d = new Date(tsMs);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}:${String(d.getSeconds()).padStart(2, "0")}`;
}

export function WorkQueueMonitorPanel() {
  const [snap, setSnap] = useState<WorkQueueSnapshot | null>(null);
  const [events, setEvents] = useState<WorkQueueEvent[]>([]);
  const [laneFilter, setLaneFilter] = useState("all");
  const [sseLive, setSseLive] = useState(false);
  const [busy, setBusy] = useState(false);
  const [showBreakers, setShowBreakers] = useState(false);

  const load = useCallback(async (lane = laneFilter) => {
    try {
      const res = await fetchWorkQueue(lane, 40);
      if (res?.ok) {
        setSnap(res);
        setEvents(res.events ?? []);
      }
    } catch {
      // silent retry on next interval
    }
  }, [laneFilter]);

  useEffect(() => {
    void load(laneFilter);
    const id = window.setInterval(() => {
      if (document.visibilityState === "visible") void load(laneFilter);
    }, 20000);
    return () => window.clearInterval(id);
  }, [load, laneFilter]);

  // Live SSE real-time push from n100 SQLite WAL event_store
  useEffect(() => {
    if (typeof EventSource === "undefined") return;
    const url = `/api/v2/workqueue/events/stream?lane=${encodeURIComponent(laneFilter)}`;
    const es = new EventSource(url);
    es.addEventListener("ready", () => setSseLive(true));
    es.addEventListener("workqueue", (msg) => {
      try {
        const ev = JSON.parse((msg as MessageEvent).data) as WorkQueueEvent;
        setEvents((prev) => [ev, ...prev.filter((x) => x.seq !== ev.seq)].slice(0, 60));
      } catch {
        // ignore malformed frame
      }
    });
    es.onerror = () => setSseLive(false);
    return () => {
      es.close();
      setSseLive(false);
    };
  }, [laneFilter]);

  const toggleVideoBoost = async () => {
    if (!snap) return;
    setBusy(true);
    try {
      await setVideoBoostMode(!snap.videoBoost.active, 3600, "online-video-playback");
      await load(laneFilter);
    } finally {
      setBusy(false);
    }
  };

  const handleReplay = async (jobId: string) => {
    setBusy(true);
    try {
      await replayDeadLetterJob(jobId);
      await load(laneFilter);
    } finally {
      setBusy(false);
    }
  };

  if (!snap) return null;

  const totalDlq = snap.dlq?.length ?? 0;
  const openBreakers = (snap.breakers ?? []).filter((b) => b.state === "open").length;

  return (
    <InstrumentPanel
      title={tr("高并发事件库 · 5 车道分流与在线视频加速")}
      badge={sseLive ? tr("SQLite WAL · SSE 实时推送中") : tr("SQLite WAL · 轮询同步")}
      badgeTone={openBreakers > 0 || totalDlq > 0 ? "warn" : "default"}
      actions={
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setShowBreakers((v) => !v)}
            className="u5-btn u5-btn-secondary h-[26px] px-2.5 text-[11px]"
          >
            {showBreakers
              ? tr("收起熔断器")
              : tr("熔断器 ({0}/{1} 闭合)", (snap.breakers?.length ?? 0) - openBreakers, snap.breakers?.length ?? 0)}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => void toggleVideoBoost()}
            className={`u5-btn h-[26px] px-2.5 text-[11px] ${
              snap.videoBoost.active ? "u5-btn-primary" : "u5-btn-secondary"
            }`}
          >
            {snap.videoBoost.active ? tr("观影优先已开启 · 点击关闭") : tr("开启在线视频加速")}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        {/* Online Video Acceleration Strip */}
        <div className="grid grid-cols-1 gap-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] sm:grid-cols-2 lg:grid-cols-4">
          <div className="flex flex-col gap-0.5">
            <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("海外 4K/8K 视频出口 (bulk)")}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">
              {snap.videoRoute.bulkNode} {snap.videoRoute.udpEnabled ? "· QUIC UDP" : ""}
              {snap.videoRoute.bulkRttMs > 0 ? ` · ${snap.videoRoute.bulkRttMs}ms` : ""}
            </span>
          </div>
          <div className="flex flex-col gap-0.5">
            <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("国内视频分流")}</span>
            <span className="truncate font-medium text-[var(--u5-ink)]">{snap.videoRoute.domesticMode}</span>
          </div>
          <div className="flex flex-col gap-0.5">
            <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("本机播放硬解")}</span>
            <span className="truncate font-medium text-[var(--u5-ink)]">{snap.videoRoute.hwDecode}</span>
          </div>
          <div className="flex flex-col gap-0.5">
            <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("远程/NAS 实时硬件转码")}</span>
            <span className="truncate font-medium text-[var(--u5-ink)]">{snap.videoRoute.qsvTranscode}</span>
          </div>
        </div>

        {/* 5-Lane Priority QoS Matrix */}
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-5">
          {(snap.lanes ?? []).map((m) => {
            const meta = LANE_META[m.lane] ?? { label: m.lane, apps: "" };
            const active = laneFilter === m.lane;
            const preempted = snap.videoBoost.active && m.lane === "L4_background";
            return (
              <button
                key={m.lane}
                type="button"
                onClick={() => setLaneFilter(active ? "all" : m.lane)}
                className={`flex flex-col gap-1 rounded-[var(--u5-r-xs)] border px-3 py-2 text-left transition-colors ${
                  active
                    ? "border-[var(--u5-ink)] bg-[var(--u5-subtle)]"
                    : "border-[var(--u5-hairline)] hover:bg-[var(--u5-hover)]/50"
                }`}
              >
                <div className="flex items-center justify-between gap-1">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{meta.label}</span>
                  {preempted && <span className="u5-mono text-[10px] text-[var(--u5-warn)]">{tr("已让路")}</span>}
                </div>
                <span className="truncate text-[11px] text-[var(--u5-ink-3)]">{meta.apps}</span>
                <div className="u5-mono mt-1 flex items-center justify-between text-[11px] text-[var(--u5-ink-2)]">
                  <span>
                    {tr("跑")} {m.running} · {tr("排")} {m.queued} · {tr("完")} {m.completed}
                  </span>
                  <span>{m.p95Ms > 0 ? `P95 ${Math.round(m.p95Ms)}ms` : `${m.eventsCount} ev`}</span>
                </div>
              </button>
            );
          })}
        </div>

        {/* Optional Collapsible Circuit Breakers Drawer */}
        {showBreakers && (
          <div className="grid grid-cols-2 gap-2 border-t border-[var(--u5-hairline)] pt-3 text-[11px] sm:grid-cols-4">
            {(snap.breakers ?? []).map((b) => (
              <div
                key={b.backend}
                className="flex flex-col gap-0.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] px-2.5 py-1.5"
              >
                <div className="u5-mono flex items-center justify-between">
                  <span className="font-medium text-[var(--u5-ink)]">{b.backend}</span>
                  <span className={b.state === "open" ? "text-[var(--u5-bad)]" : "text-[var(--u5-ok)]"}>
                    {b.state.toUpperCase()}
                  </span>
                </div>
                <span className="u5-mono text-[var(--u5-ink-3)]">
                  {tr("备路")} {b.fallback} · {b.totalCalls} {tr("次")}
                  {b.lastLatencyMs ? ` · ${b.lastLatencyMs}ms` : ""}
                </span>
              </div>
            ))}
          </div>
        )}

        {/* Dead-Letter Queue (DLQ) Alert + 1-Click Replay */}
        {totalDlq > 0 && (
          <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/40 bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
            <span className="font-medium text-[var(--u5-warn)]">
              {tr("死信队列 DLQ（{0} 条待重放）", totalDlq)}
            </span>
            {snap.dlq.map((dj) => (
              <div key={dj.id} className="flex items-center justify-between gap-2">
                <span className="u5-mono truncate text-[var(--u5-ink-2)]">
                  [{dj.lane}] {dj.app} · {dj.kind} ({dj.attempt}/{dj.maxAttempts}) — {dj.lastError || "failed"}
                </span>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleReplay(dj.id)}
                  className="u5-btn u5-btn-secondary h-[22px] shrink-0 px-2 text-[11px]"
                >
                  {tr("一键重放")}
                </button>
              </div>
            ))}
          </div>
        )}

        {/* Live SQLite Event Store Tail */}
        <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="font-medium text-[var(--u5-ink)]">
              {tr("实时事件库流水")}
              {laneFilter !== "all" && (
                <span className="ml-2 font-normal text-[var(--u5-ink-3)]">
                  ({LANE_META[laneFilter]?.label ?? laneFilter})
                </span>
              )}
            </span>
            {laneFilter !== "all" && (
              <button
                type="button"
                onClick={() => setLaneFilter("all")}
                className="text-[11px] text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
              >
                {tr("恢复全部车道")}
              </button>
            )}
          </div>
          {events.length === 0 ? (
            <div className="py-3 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("等待事件写入（开启视频加速或触发跨机任务后将毫秒级实时推送）")}
            </div>
          ) : (
            <div className="max-h-[220px] overflow-y-auto divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)]">
              {events.slice(0, 20).map((ev) => (
                <div
                  key={ev.seq}
                  className="u5-mono flex items-center justify-between gap-3 px-3 py-1.5 text-[11px]"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${ev.ok ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                    <span className="shrink-0 text-[var(--u5-ink-3)]">#{ev.seq} {fmtTime(ev.tsMs)}</span>
                    <span className="shrink-0 text-[var(--u5-ink-2)]">{ev.app}</span>
                    <span className="truncate font-sans text-[var(--u5-ink)]">{ev.summary || ev.kind}</span>
                  </div>
                  <span className="shrink-0 text-[var(--u5-ink-3)]">
                    {ev.latencyMs && ev.latencyMs > 0 ? `${Math.round(ev.latencyMs)}ms` : ev.nodeId || ev.lane}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>

        {(snap.composedLibraries?.length ?? 0) > 0 && (
          <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-[var(--u5-hairline)] pt-2 text-[10px] text-[var(--u5-ink-3)]">
            <span className="font-sans font-medium text-[var(--u5-ink-2)]">{tr("底层组合三方库")}</span>
            {snap.composedLibraries!.map((lib) => (
              <span key={lib}>{lib.split(" ")[0]}</span>
            ))}
          </div>
        )}
      </div>
    </InstrumentPanel>
  );
}
