import { useCallback, useEffect, useMemo, useState } from "react";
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
  const [tierFilter, setTierFilter] = useState<"all" | "L0" | "L1">("all");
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

  const filteredCatalog = useMemo(
    () => (tierFilter === "all" ? catalog : catalog.filter((c) => c.tier === tierFilter)),
    [catalog, tierFilter],
  );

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
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-5">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("AI 原生控制面与双向 ActionBus")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("Hub 原生 /mcp 与 Web 按钮共享同一套 L0/L1 白名单、Scope 鉴权与审计流")}
            </p>
          </div>
          <button
            type="button"
            onClick={reload}
            className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
          >
            {tr("刷新状态")}
          </button>
        </header>

        {/* Dual-Spoke Execution Mesh */}
        <section className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("已接入双向 Spoke 执行节点")} ({spokes.length})
            </span>
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void runQuick("knowledge.status")}
                className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
              >
                {tr("测试知识库快照")}
              </button>
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void runQuick("ops.ego_route")}
                className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
              >
                {tr("测试浏览器路由")}
              </button>
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void runQuick("compute.k3s_events", { warningsOnly: true })}
                className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
              >
                {tr("测试 K3s 告警")}
              </button>
            </div>
          </div>

          {spokes.length === 0 ? (
            <div className="border-y border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {loading ? tr("加载中…") : tr("暂无在线 Spoke，请在控制端启动 homelab-spoke。")}
            </div>
          ) : (
            <div
              className={`grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:divide-x sm:divide-y-0 ${
                spokes.length === 1 ? "sm:grid-cols-1" : spokes.length === 2 ? "sm:grid-cols-2" : "sm:grid-cols-2 lg:grid-cols-3"
              }`}
            >
              {spokes.map((sp, idx) => (
                <div key={sp.id} className={`flex flex-col gap-2 py-4 ${idx > 0 ? "sm:pl-6" : ""} ${idx < spokes.length - 1 ? "sm:pr-6" : ""}`}>
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span className={`h-2 w-2 rounded-full ${sp.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                      <span className="u5-mono text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{sp.id}</span>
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

          {testErr && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{testErr}</div>}
          {testOutput && (
            <pre className="max-h-[220px] overflow-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-3 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
              {testOutput}
            </pre>
          )}
        </section>

        {/* Open 2-Column Catalog & Audit Stream */}
        <section className="grid grid-cols-1 gap-8 lg:grid-cols-12">
          <div className="flex flex-col gap-3 lg:col-span-7">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("原生白名单动作目录")} ({filteredCatalog.length})
              </span>
              <div className="flex items-center gap-1 text-[length:var(--u5-fs-xs)]">
                {(["all", "L0", "L1"] as const).map((tier) => (
                  <button
                    key={tier}
                    type="button"
                    onClick={() => setTierFilter(tier)}
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 ${
                      tierFilter === tier
                        ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {tier === "all" ? tr("全部") : tier === "L0" ? tr("只读 L0") : tr("受控写 L1")}
                  </button>
                ))}
              </div>
            </div>
            <div className="max-h-[420px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
              {filteredCatalog.map((item) => (
                <div key={item.name} className="flex items-start justify-between gap-3 py-2.5">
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
          </div>

          <div className="flex flex-col gap-3 lg:col-span-5 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("实时动作审计日志")} ({recent.length})
            </span>
            {recent.length === 0 ? (
              <span className="border-t border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("暂无记录")}
              </span>
            ) : (
              <div className="max-h-[420px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
                {recent.map((r) => (
                  <div key={r.id} className="flex items-center justify-between gap-2 py-2.5 text-[length:var(--u5-fs-xs)]">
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
          </div>
        </section>
      </div>
    </div>
  );
}
