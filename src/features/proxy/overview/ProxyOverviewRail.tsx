import { tr } from "../../../i18n/index.ts";
import KubaiBot from "kubai-icons-react/duotone/icons/bot";
import KubaiCloud from "kubai-icons-react/duotone/icons/cloud";
import KubaiFilm from "kubai-icons-react/duotone/icons/film";
import KubaiGamepad from "kubai-icons-react/duotone/icons/gamepad";
import KubaiHome from "kubai-icons-react/duotone/icons/home";
import KubaiLaptop from "kubai-icons-react/duotone/icons/laptop";
import KubaiLayers from "kubai-icons-react/duotone/icons/layers";
import KubaiMessageCircle from "kubai-icons-react/duotone/icons/message-circle";
import KubaiServer from "kubai-icons-react/duotone/icons/server";
import KubaiTerminal from "kubai-icons-react/duotone/icons/terminal";
import type { MihomoMode, NetworkSnapshot } from "../../../types/network";
import { fmtBytes } from "../../../engine/regionTraffic";
import {
  SafeModePicker,
  SegmentedCapacityBar,
  fmtGb,
  type TelemetryTone,
} from "../../../components/v5/UniFiPrimitives";
import {
  computeProtocolBreakdown,
  proxyOptionPriority,
  type ProxySubTab,
} from "../ProxyHelpers";
import { latencyTextClass } from "../../../lib/signalTone";
import type { AnalyticsWin, AppCategoryItem } from "./types";

function ProxyCategoryIcon({ id, label }: { id: string; label: string }) {
  const hay = `${id} ${label}`.toLowerCase();
  const monoColor = "var(--u5-ink-2)";
  if (hay.includes("ai") || hay.includes("llm") || hay.includes("gpt") || hay.includes("claude")) {
    return <KubaiBot size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("apple") || hay.includes("icloud")) {
    return <KubaiLaptop size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("云") || hay.includes("办公") || hay.includes("cloud") || hay.includes("microsoft")) {
    return <KubaiCloud size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("自建") || hay.includes("内网") || hay.includes("nas") || hay.includes("server") || hay.includes("homelab")) {
    return <KubaiServer size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("社交") || hay.includes("通讯") || hay.includes("social") || hay.includes("chat") || hay.includes("im")) {
    return <KubaiMessageCircle size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("家居") || hay.includes("iot") || hay.includes("米家")) {
    return <KubaiHome size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("视频") || hay.includes("流媒体") || hay.includes("media") || hay.includes("video")) {
    return <KubaiFilm size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("游戏") || hay.includes("game") || hay.includes("steam")) {
    return <KubaiGamepad size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  if (hay.includes("开发") || hay.includes("代码") || hay.includes("github") || hay.includes("dev")) {
    return <KubaiTerminal size={17} color={monoColor} trigger="parent" className="shrink-0" />;
  }
  return <KubaiLayers size={17} color={monoColor} trigger="parent" className="shrink-0" />;
}

export function ProxyOverviewRail({
  snap,
  analyticsWin,
  refreshing,
  totalRules,
  proxyTotal,
  directTotal,
  proxySharePct,
  busyAction,
  coreNodesList,
  protocolBreakdown,
  appCategories,
  analyticsLoaded,
  reportFailed,
  onSubTabChange,
  onChangeMode,
  onRunDelayTest,
}: {
  snap: NetworkSnapshot;
  analyticsWin: AnalyticsWin;
  refreshing: boolean;
  totalRules: number;
  proxyTotal: string;
  directTotal: string;
  proxySharePct: number | null;
  busyAction: string | null;
  coreNodesList: NetworkSnapshot["usNodes"];
  protocolBreakdown: ReturnType<typeof computeProtocolBreakdown>;
  appCategories: AppCategoryItem[];
  analyticsLoaded: boolean;
  reportFailed: boolean;
  onSubTabChange: (tab: ProxySubTab) => void;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onRunDelayTest: () => Promise<void>;
}) {
  return (
    <aside className="u5-sticky-rail u5-pane-scroll flex min-h-0 flex-col justify-start gap-3 border-r border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-4 py-4">
      <section className="flex flex-col gap-2.5">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("代理核心与分流")}</span>
          <span className={`u5-mono text-[length:var(--u5-fs-xs)] font-medium ${snap.mihomo.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
            {snap.mihomo.online ? tr("运行中") : tr("离线")}
          </span>
        </div>

        <SafeModePicker mode={snap.mihomo.mode} onConfirmMode={(next) => void onChangeMode(next)} />

        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between py-[3px]">
            <span className="text-[var(--u5-ink-2)]">{tr("内核版本")}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">{snap.mihomo.version}</span>
          </div>
          <div className="flex items-center justify-between py-[3px]">
            <span className="text-[var(--u5-ink-2)]">{tr("网络栈 / 内存")}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">
              {snap.mihomo.tunStack} /{" "}
              {typeof snap.mihomo.memoryMb === "number" && snap.mihomo.memoryMb > 0
                ? fmtBytes(snap.mihomo.memoryMb * 1024 * 1024)
                : "—"}
            </span>
          </div>
          <div className="flex items-center justify-between py-[3px]">
            <span className="text-[var(--u5-ink-2)]">{tr("活跃连接")}</span>
            <button
              type="button"
              onClick={() => onSubTabChange("flows")}
              className="u5-mono font-medium text-[var(--u5-blue)] hover:underline"
            >
              {tr("{0} 条明细", snap.mihomo.activeConnections)}
            </button>
          </div>
          <div className="flex items-center justify-between py-[3px]">
            <span className="text-[var(--u5-ink-2)]">{tr("分流规则")}</span>
            <button
              type="button"
              onClick={() => onSubTabChange("policy")}
              className="u5-mono font-medium text-[var(--u5-ink)] hover:text-[var(--u5-blue)]"
            >
              {totalRules > 0
                ? tr("{0} 组 / {1} 条", snap.proxyGroups.length, totalRules.toLocaleString())
                : tr("{0} 个策略组", snap.proxyGroups.length)}
            </button>
          </div>
        </div>
      </section>

      <section aria-busy={refreshing} className="u5-swap flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-sm)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("周期流量分布 ({0})", analyticsWin.toUpperCase())}</span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)]">
            {proxySharePct == null ? "—" : tr("{0}% 代理", proxySharePct)}
          </span>
        </div>

        <SegmentedCapacityBar
          total={100}
          heightClass="h-1.5"
          segments={[
            {
              id: "proxy",
              label: tr("代理累计"),
              value: proxySharePct ?? 0,
              tone: "blue",
              displayValue: proxyTotal,
            },
            {
              id: "direct",
              label: tr("直连累计"),
              value: proxySharePct == null ? 0 : Math.max(0, 100 - proxySharePct),
              tone: "ok",
              displayValue: directTotal,
            },
          ]}
        />
      </section>

      <section className="flex flex-col gap-1 border-t border-[var(--u5-hairline)] pt-3">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("核心节点延迟")}</span>
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void onRunDelayTest()}
            className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline disabled:opacity-50"
          >
            {busyAction === "delay" ? tr("测延迟中...") : tr("重测延迟")}
          </button>
        </div>
        <div className="flex flex-col">
          {coreNodesList.map((n) => {
            const isSelf = proxyOptionPriority(n.name) === 0;
            return (
              <button
                key={n.id}
                type="button"
                onClick={() => onSubTabChange("policy")}
                className="-mx-2 flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] px-2 py-1 text-left text-[length:var(--u5-fs-sm)] transition hover:bg-[var(--u5-hover)]"
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  {isSelf && (
                    <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                      {tr("自建")}
                    </span>
                  )}
                  <span className="[overflow-wrap:anywhere] font-medium text-[var(--u5-ink)]">{n.name}</span>
                </span>
                <span
                  className={`u5-mono shrink-0 text-[length:var(--u5-fs-sm)] font-medium ${
                    n.status === "tripped" ? "text-[var(--u5-bad)]" : latencyTextClass(n.latencyMs)
                  }`}
                >
                  {typeof n.latencyMs === "number" && n.latencyMs > 0 ? `${Math.round(n.latencyMs)} ms` : "—"}
                </span>
              </button>
            );
          })}
        </div>
      </section>

      <section aria-busy={refreshing} className="u5-swap flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("实时连接协议")}</span>
        </div>
        <SegmentedCapacityBar
          total={100}
          heightClass="h-1.5"
          segments={protocolBreakdown.map((p) => {
            const tone: TelemetryTone =
              p.color === "var(--u5-blue)"
                ? "blue"
                : p.color === "var(--u5-ok)"
                  ? "ok"
                  : p.color === "var(--u5-warn)"
                    ? "warn"
                    : "offline";
            return {
              id: p.label,
              label: p.label,
              value: p.pct,
              tone,
              displayValue: `${p.pct}%`,
            };
          })}
        />
      </section>

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3">
        <div className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("应用流量 ({0})", analyticsWin.toUpperCase())}
        </div>
        <div className="flex flex-col">
          {!appCategories.length && (
            <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {reportFailed ? tr("该时段统计暂不可用") : analyticsLoaded ? tr("暂无数据") : tr("正在加载…")}
            </span>
          )}
          {appCategories.map((cat) => (
            <div
              key={cat.id}
              data-kubai-trigger
              className="-mx-1.5 flex items-center justify-between gap-2 rounded-[var(--u5-r-sm)] px-1.5 py-1 text-[length:var(--u5-fs-sm)] transition-colors hover:bg-[var(--u5-hover)]"
            >
              <span className="flex min-w-0 items-center gap-2 font-medium text-[var(--u5-ink)]">
                <ProxyCategoryIcon id={cat.id} label={cat.label} />
                <span className="truncate">{cat.label}</span>
              </span>
              <span className="u5-mono shrink-0 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{fmtGb(cat.gb)}</span>
            </div>
          ))}
        </div>
      </section>
    </aside>
  );
}
