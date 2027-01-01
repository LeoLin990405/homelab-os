import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentSkeleton,
} from "../../components/v5/UniFiPrimitives";
import {
  fetchManagedModels,
  runModelAction,
  type ModelNodeSnapshot,
} from "../../engine/api/controlPlaneApi";
import { M5DualCoolingCard, type M5CoolingThresholds } from "./M5DualCoolingCard";
import { M5MemoryModelsPanel } from "./M5MemoryModelsPanel";

export function M5WorkstationCockpit({
  mode = "overview",
}: {
  mode?: "overview" | "models";
}) {
  const [m5, setM5] = useState<ModelNodeSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState("");
  const [feedback, setFeedback] = useState("");

  const load = useCallback(async () => {
    try {
      const snap = await fetchManagedModels();
      const found = (snap.nodes ?? []).find((n) => n.nodeId.toLowerCase() === "m5") ?? null;
      setM5(found);
    } catch (err) {
      setFeedback((prev) => prev || (err instanceof Error ? err.message : tr("读取 M5 遥测失败")));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const id = window.setInterval(() => {
      if (document.visibilityState === "visible") void load();
    }, 10000);
    return () => window.clearInterval(id);
  }, [load]);

  const execAction = useCallback(
    async (busyKey: string, payload: Parameters<typeof runModelAction>[0], fallbackErr: string) => {
      setBusy(busyKey);
      setFeedback("");
      try {
        const res = await runModelAction(payload);
        setFeedback(res.message);
        await load();
      } catch (err) {
        setFeedback(err instanceof Error ? err.message : fallbackErr);
      } finally {
        setBusy("");
      }
    },
    [load],
  );

  if (loading && !m5) {
    return <InstrumentSkeleton lines={4} minHeightClass="min-h-[180px]" />;
  }
  if (!m5) {
    return (
      <ActionEmptyState
        title={tr("未获取到 M5 Max 本机遥测快照")}
        detail={feedback || tr("请确认本机控制面与模型监控探针运行正常")}
        actionLabel={tr("重新获取")}
        onAction={() => void load()}
      />
    );
  }

  return (
    <div className="flex flex-col gap-4">
      {mode === "overview" && (
        <div className="rounded-[var(--u5-r-md)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-3 flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2 text-[13px] font-semibold text-[var(--u5-ink)]">
              <span>{tr("显示器一键黑屏休眠")}</span>
              <span className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[11px] font-normal text-[var(--u5-ink-2)]">
                {tr("仅关屏 · 算力与模型不休眠")}
              </span>
            </div>
            <p className="mt-0.5 text-[12px] text-[var(--u5-ink-3)]">
              {tr("一键将 M5 内置屏与全部外接显示器黑屏休眠，CPU、本地模型、Tailscale 与后台任务继续 24×7 运行。")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={busy !== ""}
              onClick={() =>
                void execAction(
                  "display:sleep",
                  { action: "set_display_sleep", nodeId: "m5", model: "sleep" },
                  tr("显示器熄屏指令失败"),
                )
              }
              className="rounded-[var(--u5-r-sm)] bg-[var(--u5-ink)] px-3 py-1.5 text-[12px] font-medium text-[var(--u5-canvas)] transition-opacity hover:opacity-90 disabled:opacity-50"
            >
              {busy === "display:sleep" ? tr("熄屏中...") : tr("一键熄屏黑屏")}
            </button>
            <button
              type="button"
              disabled={busy !== ""}
              onClick={() =>
                void execAction(
                  "display:wake",
                  { action: "set_display_sleep", nodeId: "m5", model: "wake" },
                  tr("唤醒屏幕指令失败"),
                )
              }
              className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-1.5 text-[12px] font-medium text-[var(--u5-ink)] transition-colors hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {busy === "display:wake" ? tr("唤醒中...") : tr("唤醒屏幕")}
            </button>
            <button
              type="button"
              disabled={busy !== ""}
              onClick={() =>
                void execAction(
                  "display:status",
                  { action: "set_display_sleep", nodeId: "m5", model: "status" },
                  tr("查询屏幕状态失败"),
                )
              }
              className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-transparent px-2.5 py-1.5 text-[12px] text-[var(--u5-ink-2)] transition-colors hover:bg-[var(--u5-hover)] disabled:opacity-50"
            >
              {busy === "display:status" ? tr("查询中...") : tr("查状态")}
            </button>
          </div>
        </div>
      )}

      {mode === "overview" && (
        <M5DualCoolingCard
          m5={m5}
          busy={busy}
          feedback={feedback}
          onRefresh={() => void load()}
          onSynergy={(preset) =>
            void execAction(
              `synergy:${preset}`,
              { action: "set_cooling_synergy", nodeId: "m5", model: preset, ttlMin: 45 },
              tr("双冷协同切档失败"),
            )
          }
          onFanMode={(fanMode) =>
            void execAction(
              `fan:${fanMode}`,
              { action: "set_fan_mode", nodeId: "m5", model: fanMode, ttlMin: 45 },
              tr("本机双风扇切换失败"),
            )
          }
          onCoolerMode={(coolerMode) =>
            void execAction(
              `cooler:${coolerMode}`,
              { action: "set_cooler_mode", nodeId: "m5", model: coolerMode },
              tr("底部水冷切换失败"),
            )
          }
          onToggleAuto={(enabled) =>
            void execAction(
              "auto",
              { action: "set_cooler_policy", nodeId: "m5", autoEnabled: enabled, clearHold: enabled },
              tr("自动联动策略更新失败"),
            )
          }
          onToggleFanLink={(enabled) =>
            void execAction(
              "fanlink",
              { action: "set_cooler_policy", nodeId: "m5", fanLinkEnabled: enabled },
              tr("内风扇联动开关更新失败"),
            )
          }
          onSaveThresholds={(t: M5CoolingThresholds) =>
            void execAction(
              "save",
              {
                action: "set_cooler_policy",
                nodeId: "m5",
                boostTempC: t.boostTempC,
                maxTempC: t.maxTempC,
                cooldownTempC: t.cooldownTempC,
                boostLoad1: t.boostLoad1,
                dewGuardDeltaC: t.dewGuardDeltaC,
              },
              tr("联动阈值保存失败"),
            )
          }
        />
      )}

      <M5MemoryModelsPanel
        m5={m5}
        busy={busy}
        expandedModels={mode === "models"}
        onUnloadOllama={(model, port) =>
          void execAction(
            `unload:${model}`,
            { action: "unload_ollama", nodeId: "m5", model, port },
            tr("模型卸载失败"),
          )
        }
      />
    </div>
  );
}
