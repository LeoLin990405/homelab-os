import { useCallback, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  runModelAction,
  saveModelRoutingPolicy,
  type ModelComputeGuardrails,
  type ModelLaneLiveStatus,
  type ModelRoutingPolicy,
} from "../../engine/api/controlPlaneApi";

const MCP_SNIPPET = `{
  "name": "homelab_models_route",
  "arguments": {
    "lane": "heavy_reasoning",
    "callerApp": "my-agent",
    "allowCloudFallback": true
  }
}`;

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

export function RoutingMcpGuide() {
  const [copied, setCopied] = useState(false);

  const copySnippet = useCallback(() => {
    if (typeof navigator === "undefined" || !navigator.clipboard) return;
    navigator.clipboard
      .writeText(MCP_SNIPPET)
      .then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1800);
      })
      .catch((err) => console.warn("Failed to copy MCP snippet", err));
  }, []);

  return (
    <div className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/35 p-3 text-[length:var(--u5-fs-xs)]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-semibold text-[var(--u5-ink)]">
          {tr("新 App / Agent 接入 Homelab OS 算力路由（MCP 只读工具）")}
        </span>
        <button
          type="button"
          onClick={copySnippet}
          className="u5-btn u5-btn-ghost u5-btn-sm text-[length:var(--u5-fs-xs)]"
        >
          {copied ? tr("已复制") : tr("复制调用示例")}
        </button>
      </div>
      <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
        Endpoint: https://leo-rt-n100.tail47c47e.ts.net:8443/mcp · Tools: homelab_models_route / homelab_models_status / homelab_models_policy
      </div>
      <pre className="u5-mono overflow-x-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] p-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
        {MCP_SNIPPET}
      </pre>
    </div>
  );
}

export function RoutingGuardrailsEditor({
  policy,
  onToast,
  onSaved,
  onResetDone,
}: {
  policy: ModelRoutingPolicy;
  onToast: (msg: string) => void;
  onSaved: () => void;
  onResetDone: () => void;
}) {
  const [draft, setDraft] = useState<ModelComputeGuardrails>(() => ({ ...policy.guardrails }));
  const [savingPolicy, setSavingPolicy] = useState(false);

  const handleSaveGuardrails = useCallback(async () => {
    setSavingPolicy(true);
    onToast("");
    try {
      await saveModelRoutingPolicy({ ...policy, guardrails: draft });
      onToast(tr("算力保护红线已保存生效"));
      onSaved();
    } catch (err) {
      onToast(err instanceof Error ? err.message : tr("保存失败"));
    } finally {
      setSavingPolicy(false);
    }
  }, [policy, draft, onToast, onSaved]);

  const handleResetPolicy = useCallback(async () => {
    setSavingPolicy(true);
    onToast("");
    try {
      const res = await runModelAction({ action: "reset_policy" });
      onToast(res.message || tr("已恢复默认策略"));
      onResetDone();
    } catch (err) {
      onToast(err instanceof Error ? err.message : tr("重置失败"));
    } finally {
      setSavingPolicy(false);
    }
  }, [onToast, onResetDone]);

  return (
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
            className="u5-mono w-16 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[var(--u5-ink)]"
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
            className="u5-mono w-16 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[var(--u5-ink)]"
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
          className="u5-btn u5-btn-ghost u5-btn-sm text-[length:var(--u5-fs-xs)]"
        >
          {tr("恢复默认")}
        </button>
        <button
          type="button"
          onClick={() => void handleSaveGuardrails()}
          disabled={savingPolicy}
          className="u5-btn u5-btn-primary u5-btn-sm text-[length:var(--u5-fs-xs)]"
        >
          {savingPolicy ? tr("保存中") : tr("保存策略")}
        </button>
      </div>
    </div>
  );
}

export function RoutingLaneCard({
  lane,
  busySwap,
  busyProbe,
  onSwapPrimary,
  onProbe,
}: {
  lane: ModelLaneLiveStatus;
  busySwap: boolean;
  busyProbe: boolean;
  onSwapPrimary: (laneId: string) => void;
  onProbe: (laneId: string) => void;
}) {
  const dec = humanRouteDecision(lane.decision);
  const tgt = lane.activeTarget;
  const canSwap = Boolean(lane.fallbackHint) && !lane.fallbackHint?.toUpperCase().startsWith("CLOUD");

  return (
    <div className="flex min-w-0 flex-col justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-2.5">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            <span className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink-3)]">
              P{lane.priority}
            </span>
            <span className="truncate text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
              {lane.name}
            </span>
          </div>
          <div className="mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {lane.apps.join(" · ")}
          </div>
        </div>
        <span className={`u5-badge shrink-0 ${dec.cls}`}>{dec.label}</span>
      </div>

      <div className="flex flex-col gap-0.5 rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)]">
        <div className="flex items-center justify-between gap-2">
          <span className="font-semibold text-[var(--u5-ink)]">
            {tgt ? humanNodeTag(tgt.nodeId) : tr("无可用节点")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tgt?.requireLease ? tr("需 GPU 租约") : tgt?.tier === "L0_resident" ? tr("L0 常驻") : tr("免排队")}
          </span>
        </div>
        <div className="u5-mono truncate text-[var(--u5-ink-2)]">
          {tgt ? tgt.model : lane.reason}
        </div>
        {lane.fallbackHint && (
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("备选")}: {lane.fallbackHint}
          </div>
        )}
      </div>

      <div className="flex items-center justify-between gap-1.5 text-[length:var(--u5-fs-xs)]">
        <span className="truncate text-[var(--u5-ink-3)]" title={lane.reason}>
          {lane.reason}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          {canSwap && (
            <button
              type="button"
              onClick={() => onSwapPrimary(lane.laneId)}
              disabled={busySwap}
              className="u5-btn u5-btn-ghost px-1.5 py-0.5 text-[length:var(--u5-fs-xs)]"
              title={tr("将当前首选与备选节点对调并持久化")}
            >
              {busySwap ? tr("切换中") : tr("切主备")}
            </button>
          )}
          <button
            type="button"
            onClick={() => onProbe(lane.laneId)}
            disabled={busyProbe}
            className="u5-btn u5-btn-ghost px-1.5 py-0.5 text-[length:var(--u5-fs-xs)]"
          >
            {busyProbe ? tr("测算中") : tr("验证")}
          </button>
        </div>
      </div>
    </div>
  );
}
