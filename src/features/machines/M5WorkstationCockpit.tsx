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
