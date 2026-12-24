import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchV2Actions,
  runControlPlaneAction,
  type ActionAuditRecord,
  type ActionSpecItem,
  type SpokePresence,
} from "../../engine/api/controlPlaneApi";

export function AIControlCenterView() {
  const [spokes, setSpokes] = useState<SpokePresence[]>([]);
  const [catalog, setCatalog] = useState<ActionSpecItem[]>([]);
  const [recent, setRecent] = useState<ActionAuditRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [testOutput, setTestOutput] = useState("");
  const [testErr, setTestErr] = useState("");
  const [busyAction, setBusyAction] = useState<string | null>(null);

  const reload = useCallback(() => {
    fetchV2Actions()
      .then((res) => {
        setSpokes(res.spokes ?? []);
        setCatalog(res.catalog ?? []);
        setRecent(res.recent ?? []);
      })
      .catch((err) => {
        console.warn("Failed to load control-plane actions", err);
      })
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    reload();
  }, [reload]);

  const runQuick = async (action: string, args: Record<string, unknown> = {}) => {
    setBusyAction(action);
    setTestErr("");
    setTestOutput("");
    try {
      const rec = await runControlPlaneAction(action, args);
      setTestOutput(JSON.stringify(rec.result ?? rec, null, 2));
      reload();
    } catch (err) {
      setTestErr(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyAction(null);
    }
  };

  return (
    <div className="u5-pane-scroll mx-auto flex w-full max-w-[1440px] flex-1 flex-col gap-5 px-4 py-4 md:px-7 md:py-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <h2 className="u5-sec-title">{tr("AI 原生控制面与双向 ActionBus")}</h2>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("Hub 原生 /mcp 与 Web 按钮共享同一套 L0/L1 白名单、Scope 鉴权与审计流")}
          </span>
        </div>
        <button
          type="button"
          onClick={reload}
          className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
        >
          {tr("刷新状态")}
        </button>
      </div>

      <section className="u5-m-card flex flex-col gap-3 p-4">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("已接入双向 Spoke 执行节点")} ({spokes.length})
        </span>
        {spokes.length === 0 ? (
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {loading ? tr("加载中…") : tr("暂无在线 Spoke，请在控制端启动 homelab-spoke。")}
          </span>
        ) : (
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
            {spokes.map((sp) => (
              <div key={sp.id} className="flex flex-col gap-1.5 rounded-[6px] border border-[var(--u5-hairline)] p-3">
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <span className={`h-2 w-2 rounded-full ${sp.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                    <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">{sp.id}</span>
                    {typeof sp.priority === "number" && (
                      <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">P{sp.priority}</span>
                    )}
                  </div>
                  <span className={`u5-mono text-[length:var(--u5-fs-xs)] ${sp.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                    {sp.online ? tr("在线") : tr("离线")}
                  </span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {(sp.capabilities ?? []).map((c) => (
                    <span key={c} className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                      {c}
                    </span>
                  ))}
                </div>
              </div>
            ))}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2 pt-1">
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void runQuick("ops.ego_route")}
            className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("测试 Spoke · 浏览器路由表")}
          </button>
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void runQuick("compute.k3s_events", { warningsOnly: true })}
            className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            {tr("测试 Spoke · K3s 告警事件")}
          </button>
        </div>

        {testErr && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{testErr}</div>}
        {testOutput && (
          <pre className="max-h-[220px] overflow-auto rounded-[6px] bg-[var(--u5-subtle)] p-2.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
            {testOutput}
          </pre>
        )}
      </section>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <section className="u5-m-card flex flex-col gap-2.5 p-4">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("原生白名单动作目录")} ({catalog.length + 2})
          </span>
          <div className="flex max-h-[380px] flex-col divide-y divide-[var(--u5-hairline)] overflow-y-auto">
            {catalog.map((item) => (
              <div key={item.name} className="flex items-start justify-between gap-2 py-2">
                <div className="min-w-0">
                  <div className="u5-mono text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{item.name}</div>
                  <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{item.description}</div>
                </div>
                <span
                  className={`u5-mono u5-badge shrink-0 ${
                    item.tier === "L1"
                      ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                      : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  }`}
                >
                  {item.tier} · {item.capability}
                </span>
              </div>
            ))}
          </div>
        </section>

        <section className="u5-m-card flex flex-col gap-2.5 p-4">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("实时动作审计日志")} ({recent.length})
          </span>
          {recent.length === 0 ? (
            <span className="py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("暂无记录")}</span>
          ) : (
            <div className="flex max-h-[380px] flex-col divide-y divide-[var(--u5-hairline)] overflow-y-auto">
              {recent.map((r) => (
                <div key={r.id} className="flex items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
                  <div className="min-w-0">
                    <div className="u5-mono truncate text-[var(--u5-ink)]">
                      {r.action} <span className="text-[var(--u5-ink-3)]">({r.tier})</span>
                    </div>
                    <div className="text-[var(--u5-ink-3)]">
                      {r.actor} → {r.spokeId || "hub"}{r.error ? ` · ${r.error}` : ""}
                    </div>
                  </div>
                  <div className="flex shrink-0 flex-col items-end u5-mono">
                    <span className={r.status === "ok" ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>{r.status}</span>
                    <span className="text-[var(--u5-ink-3)]">{r.durationMs}ms</span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
