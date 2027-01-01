import { useCallback, useEffect, useRef, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { httpEventSource } from "../../lib/http.ts";
import {
  fetchWorkQueue,
  replayDeadLetterJob,
  setVideoBoostMode,
  type WorkQueueEvent,
  type WorkQueueSnapshot,
} from "../../engine/api/workQueueApi";
import { InstrumentPanel } from "../../components/v5/UniFiPrimitives";

function getLaneMeta(lane: string): { label: string; apps: string } {
  switch (lane) {
    case "L0_realtime":
      return { label: tr("L0 实时交互"), apps: "Blurt ASR · SenseNova" };
    case "L1_video":
      return { label: tr("L1 在线视频"), apps: tr("YouTube QUIC · B站直连 · QSV") };
    case "L2_interactive":
      return { label: tr("L2 检索推理"), apps: tr("Orca · MemFW · Flash 精排") };
    case "L3_batch":
      return { label: tr("L3 编译批处理"), apps: "CI Pipeline · NucBox OCR" };
    case "L4_background":
      return { label: tr("L4 潮汐后台"), apps: tr("夜间索引 · 备份归档") };
    default:
      return { label: lane, apps: "" };
  }
}

function fmtTime(tsMs: number): string {
  const d = new Date(tsMs);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}:${String(d.getSeconds()).padStart(2, "0")}`;
}

export function WorkQueueMonitorPanel() {
  const [snap, setSnap] = useState<WorkQueueSnapshot | null>(null);
  const [events, setEvents] = useState<WorkQueueEvent[]>([]);
  const [laneFilter, setLaneFilter] = useState("all");
  const [loadError, setLoadError] = useState<string | null>(null);
  const [sseLive, setSseLive] = useState(false);
  const [busy, setBusy] = useState(false);
  const [showBreakers, setShowBreakers] = useState(false);
  const reqSeqRef = useRef(0);
  const activeLaneRef = useRef(laneFilter);
  activeLaneRef.current = laneFilter;

  const load = useCallback(async (lane = laneFilter) => {
    const seq = ++reqSeqRef.current;
    try {
      const res = await fetchWorkQueue(lane, 40);
      // HL-18: drop stale out-of-order response if user switched lane or newer fetch completed
      if (seq !== reqSeqRef.current || lane !== activeLaneRef.current) return;
      if (res?.ok) {
        setSnap(res);
        setEvents(res.events ?? []);
        setLoadError(null);
      } else {
        setLoadError(tr("事件队列接口返回异常"));
      }
    } catch (err) {
      if (seq !== reqSeqRef.current || lane !== activeLaneRef.current) return;
      setLoadError(err instanceof Error && err.message ? err.message : tr("无法连接事件队列服务"));
    }
  }, [laneFilter]);

  useEffect(() => {
    void load(laneFilter);
    const id = window.setInterval(() => {
      if (document.visibilityState === "visible") void load(laneFilter);
    }, 20000);
    return () => window.clearInterval(id);
  }, [load, laneFilter]);

  // Live SSE real-time push from n100 SQLite WAL event_store (via unified httpEventSource)
  useEffect(() => {
    if (typeof EventSource === "undefined") return;
    const targetLane = laneFilter;
    const url = `/api/v2/workqueue/events/stream?lane=${encodeURIComponent(targetLane)}`;
    const handle = httpEventSource<WorkQueueEvent>(url, {
      eventName: "workqueue",
      checkAuthOnError: false,
      onReady: () => {
        if (activeLaneRef.current === targetLane) setSseLive(true);
      },
      onMessage: (ev) => {
        if (activeLaneRef.current !== targetLane) return;
        if (targetLane !== "all" && ev.lane !== targetLane) return;
        setEvents((prev) => [ev, ...prev.filter((x) => x.seq !== ev.seq)].slice(0, 60));
      },
      onError: () => setSseLive(false),
      onClose: () => setSseLive(false),
    });
    return () => {
      handle.close();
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

  if (!snap) {
    if (!loadError) return null;
    return (
      <InstrumentPanel
        title={tr("高并发事件库 · 5 车道分流与在线视频加速")}
        badge={tr("加载失败")}
        badgeTone="warn"
        actions={
          <button
            type="button"
            onClick={() => void load(laneFilter)}
            className="u5-btn u5-btn-secondary h-[26px] px-2.5 text-[11px]"
          >
            {tr("重试")}
          </button>
        }
      >
        <div className="py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          {tr("事件队列加载失败：{0}", loadError)}
        </div>
      </InstrumentPanel>
    );
  }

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
            const meta = getLaneMeta(m.lane);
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
                  {preempted && <span className="u5-mono text-[11px] text-[var(--u5-warn)]">{tr("已让路")}</span>}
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
                  ({getLaneMeta(laneFilter).label})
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
          <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-[var(--u5-hairline)] pt-2 text-[11px] text-[var(--u5-ink-3)]">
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
