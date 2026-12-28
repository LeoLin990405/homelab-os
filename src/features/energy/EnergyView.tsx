import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchFleetEnergy,
  fetchPortalApps,
  updateEnergyConfig,
  type EnergyPlugItem,
  type FleetEnergyResponse,
  type PortalAppItem,
} from "../../engine/api/controlPlaneApi";
import {
  buildPlugShareSegments,
  buildPowerTrendGeometry,
  formatCurrency,
  formatKwh,
  formatPowerW,
  resolveSmartHomePortalTargets,
  sortPlugsByPower,
  type PlugShareSegment,
} from "./energyHelpers";

let cachedEnergyData: FleetEnergyResponse | null = null;
let cachedPortalList: PortalAppItem[] = [];

function EnergyPowerChart({
  data,
}: {
  data: FleetEnergyResponse;
}) {
  const geom = useMemo(() => buildPowerTrendGeometry(data.history ?? [], 600, 140), [data.history]);

  return (
    <div className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("24h 实时功率趋势")}
        </span>
        {geom.count > 0 && (
          <div className="flex flex-wrap items-center gap-3 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>
              {tr("最低")} {formatPowerW(geom.minW)}
            </span>
            <span>
              {tr("平均")} {formatPowerW(geom.avgW)}
            </span>
            <span className="text-[var(--u5-blue)]">
              {tr("峰值")} {formatPowerW(geom.maxW)}
            </span>
          </div>
        )}
      </div>

      {geom.count === 0 ? (
        <div className="flex h-[140px] items-center justify-center rounded-[var(--u5-r-xs)] bg-[var(--u5-canvas)] text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("正在累积功率采样曲线（每分钟自动记录）…")}
        </div>
      ) : (
        <div className="flex flex-col gap-1.5">
          <svg
            viewBox="0 0 600 140"
            className="h-[140px] w-full overflow-visible rounded-[var(--u5-r-xs)] bg-[var(--u5-canvas)]"
            role="img"
            aria-label={tr("24h 实时功率趋势")}
          >
            <line x1="8" y1="36" x2="592" y2="36" stroke="var(--u5-hairline)" strokeWidth="1" />
            <line x1="8" y1="82" x2="592" y2="82" stroke="var(--u5-hairline)" strokeWidth="1" />
            <line x1="8" y1="128" x2="592" y2="128" stroke="var(--u5-hairline)" strokeWidth="1" />
            <path d={geom.areaPath} fill="var(--u5-blue-soft)" />
            <path
              d={geom.linePath}
              fill="none"
              stroke="var(--u5-blue)"
              strokeWidth="2"
              strokeLinejoin="round"
              strokeLinecap="round"
            />
          </svg>
          <div className="flex items-center justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{geom.startLabel || "-"}</span>
            <span>{tr("共 {0} 个采样点", geom.count)}</span>
            <span>{geom.endLabel || tr("现在")}</span>
          </div>
        </div>
      )}
    </div>
  );
}

function PlugSharePanel({
  segments,
  subPlugs,
  totalPowerW,
}: {
  segments: PlugShareSegment[];
  subPlugs: EnergyPlugItem[];
  totalPowerW: number;
}) {
  return (
    <div className="flex flex-col justify-between gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {subPlugs.length > 0 ? tr("主进线功耗与串联支路") : tr("各插座功耗占比")}
        </span>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          {formatPowerW(totalPowerW)}
        </span>
      </div>

      {segments.length === 0 ? (
        <div className="py-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("暂未检测到计量插座")}
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <div className="flex h-[12px] w-full overflow-hidden rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]">
            {segments.map((seg) => (
              <div
                key={seg.id}
                title={`${seg.label}: ${formatPowerW(seg.powerW)} (${seg.sharePct.toFixed(1)}%)`}
                style={{
                  width: `${Math.max(seg.sharePct > 0 ? 2 : 0, seg.sharePct)}%`,
                  backgroundColor: seg.colorVar,
                }}
              />
            ))}
          </div>
          <div className="flex flex-col gap-2">
            {segments.map((seg) => (
              <div
                key={seg.id}
                className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]"
              >
                <div className="flex min-w-0 items-center gap-2">
                  <span
                    className="h-2.5 w-2.5 shrink-0 rounded-[3px]"
                    style={{ backgroundColor: seg.colorVar }}
                  />
                  <span className="truncate font-medium text-[var(--u5-ink)]">{seg.label}</span>
                </div>
                <div className="flex shrink-0 items-center gap-2.5 u5-mono">
                  <span className="text-[var(--u5-ink-2)]">{formatPowerW(seg.powerW)}</span>
                  <span className="w-[44px] text-right text-[var(--u5-ink-3)]">
                    {seg.sharePct.toFixed(1)}%
                  </span>
                </div>
              </div>
            ))}
          </div>
          {subPlugs.length > 0 && (
            <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("串联子路参考（已去重，不重复计总）")}
              </span>
              {subPlugs.map((plug) => (
                <div
                  key={plug.id}
                  className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]"
                >
                  <span className="truncate pl-2">
                    ↳ {plug.alias || plug.id}
                  </span>
                  <div className="flex shrink-0 items-center gap-2.5 u5-mono">
                    <span>{formatPowerW(plug.powerW)}</span>
                    <span className="w-[44px] text-right text-[var(--u5-ink-3)]">
                      {plug.sharePct.toFixed(1)}%
                    </span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

function EnergyPlugRow({
  plug,
  colorVar,
  hasCascade,
  currency,
  saving,
  onSaveAlias,
}: {
  plug: EnergyPlugItem;
  colorVar: string;
  hasCascade: boolean;
  currency: string;
  saving: boolean;
  onSaveAlias: (plugId: string, alias: string) => Promise<void>;
}) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(plug.alias || plug.id);
  const isOn = (plug.state || "").toUpperCase() === "ON";

  const commit = async () => {
    const trimmed = draft.trim();
    if (!trimmed) return;
    await onSaveAlias(plug.id, trimmed);
    setEditing(false);
  };

  return (
    <div className="flex flex-col gap-2 border-b border-[var(--u5-hairline)] py-3 last:border-b-0">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 items-start gap-2.5">
          <span
            className="mt-1.5 h-2.5 w-2.5 shrink-0 rounded-[3px]"
            style={{ backgroundColor: colorVar }}
          />
          <div className="min-w-0 flex-1">
            {editing ? (
              <div className="flex flex-wrap items-center gap-1.5">
                <input
                  type="text"
                  maxLength={48}
                  value={draft}
                  onChange={(e) => setDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void commit();
                    if (e.key === "Escape") setEditing(false);
                  }}
                  aria-label={tr("插座名称")}
                  className="u5-input h-[26px] w-[200px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
                />
                <button
                  type="button"
                  disabled={saving || !draft.trim()}
                  onClick={() => void commit()}
                  className="u5-btn u5-btn-primary h-[26px] px-2 text-[length:var(--u5-fs-xs)]"
                >
                  {tr("保存")}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setDraft(plug.alias || plug.id);
                    setEditing(false);
                  }}
                  className="u5-btn u5-btn-secondary h-[26px] px-2 text-[length:var(--u5-fs-xs)]"
                >
                  {tr("取消")}
                </button>
              </div>
            ) : (
              <div className="flex flex-wrap items-center gap-2">
                <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {plug.alias || plug.id}
                </span>
                <span
                  title={tr("仅只读展示供电状态，防止误切机房电源")}
                  className={`u5-mono u5-badge ${
                    isOn
                      ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  }`}
                >
                  {isOn ? "ON" : plug.state || "OFF"}
                </span>
                {plug.excludedFromTotal ? (
                  <span
                    title={tr("串联在父级插座下游，不重复计入机房总功耗")}
                    className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  >
                    {tr("子路 · 归属 {0}", plug.parentAlias || plug.parentId || "-")}
                  </span>
                ) : hasCascade ? (
                  <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                    {tr("主进线")}
                  </span>
                ) : null}
                <button
                  type="button"
                  onClick={() => {
                    setDraft(plug.alias || plug.id);
                    setEditing(true);
                  }}
                  className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
                >
                  {tr("重命名")}
                </button>
              </div>
            )}

            <div className="mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>{plug.id}</span>
              {(plug.vendor || plug.model) && (
                <span>{[plug.vendor, plug.model].filter(Boolean).join(" ")}</span>
              )}
              {typeof plug.outageCount === "number" && plug.outageCount > 0 && (
                <span>{tr("历史断电 {0} 次", plug.outageCount)}</span>
              )}
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)]">
          <div className="flex flex-col items-end">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {formatPowerW(plug.powerW)}
            </span>
            <span className="text-[var(--u5-blue)]">{plug.sharePct.toFixed(1)}%</span>
          </div>
          <div className="flex flex-col items-end text-[var(--u5-ink-2)]">
            <span>{formatKwh(plug.energyKwh)}</span>
            <span className="text-[var(--u5-ink-3)]">
              {tr("日均")} {formatCurrency(plug.estDailyCost, currency)}
            </span>
          </div>
          <div className="flex flex-col items-end text-[var(--u5-ink-2)]">
            <span>
              {Math.round(plug.voltageV || 0)}V / {(plug.currentA || 0).toFixed(2)}A
            </span>
            <span className="text-[var(--u5-ink-3)]">
              {typeof plug.tempC === "number" ? `${Math.round(plug.tempC)}°C` : "-"}
              {" · "}LQI {typeof plug.lqi === "number" ? plug.lqi : "-"}
            </span>
          </div>
        </div>
      </div>
    </div>
  );
}

export function EnergyView({
  onOpenPortal,
}: {
  onOpenPortal?: (appId: string) => void;
}) {
  const [data, setData] = useState<FleetEnergyResponse | null>(() => cachedEnergyData);
  const [portalApps, setPortalApps] = useState<PortalAppItem[]>(() => cachedPortalList);
  const [loadPhase, setLoadPhase] = useState<"initial" | "refresh" | "idle">(() =>
    cachedEnergyData ? "idle" : "initial",
  );
  const [configOpen, setConfigOpen] = useState(false);
  const [tariffDraft, setTariffDraft] = useState(() =>
    cachedEnergyData ? String(cachedEnergyData.tariffRmbPerKwh) : "0.68",
  );
  const [saving, setSaving] = useState(false);
  const [banner, setBanner] = useState<{ tone: "ok" | "error"; text: string } | null>(null);

  const loadEnergy = useCallback((refresh = false) => {
    setLoadPhase(refresh ? "refresh" : cachedEnergyData ? "idle" : "initial");
    fetchFleetEnergy(refresh)
      .then((res) => {
        cachedEnergyData = res;
        setData(res);
        setTariffDraft((cur) => (cur ? cur : String(res.tariffRmbPerKwh || 0.68)));
      })
      .catch((err) => {
        setBanner({
          tone: "error",
          text: err instanceof Error ? err.message : tr("加载机房功耗数据失败"),
        });
      })
      .finally(() => setLoadPhase("idle"));
  }, []);

  useEffect(() => {
    loadEnergy(false);
    const ctrl = new AbortController();
    fetchPortalApps(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          cachedPortalList = res.apps ?? [];
          setPortalApps(cachedPortalList);
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load portal apps for energy view", err);
      });
    const timer = window.setInterval(() => {
      fetchFleetEnergy(false)
        .then((res) => {
          cachedEnergyData = res;
          setData(res);
        })
        .catch((err) => console.warn("Background energy poll failed", err));
    }, 30000);
    return () => {
      ctrl.abort();
      window.clearInterval(timer);
    };
  }, [loadEnergy]);

  const sortedPlugs = useMemo(() => sortPlugsByPower(data?.plugs ?? []), [data?.plugs]);
  const subPlugs = useMemo(() => sortedPlugs.filter((p) => p.excludedFromTotal), [sortedPlugs]);
  const segments = useMemo(() => buildPlugShareSegments(sortedPlugs), [sortedPlugs]);
  const colorByPlug = useMemo(() => new Map(segments.map((s) => [s.id, s.colorVar])), [segments]);
  const portalTargets = useMemo(() => resolveSmartHomePortalTargets(portalApps), [portalApps]);

  const handleSaveTariff = async () => {
    const val = Number(tariffDraft);
    if (!Number.isFinite(val) || val < 0.01 || val > 20) {
      setBanner({ tone: "error", text: tr("电价需在 0.01 到 20 之间") });
      return;
    }
    setSaving(true);
    setBanner(null);
    try {
      await updateEnergyConfig({ tariffRmbPerKwh: val });
      setConfigOpen(false);
      setBanner({ tone: "ok", text: tr("已更新电价为 {0}{1}/kWh", data?.currency || "¥", val.toFixed(2)) });
      loadEnergy(true);
    } catch (err) {
      setBanner({ tone: "error", text: err instanceof Error ? err.message : tr("保存电价失败") });
    } finally {
      setSaving(false);
    }
  };

  const handleSaveAlias = async (plugId: string, alias: string) => {
    setSaving(true);
    setBanner(null);
    try {
      await updateEnergyConfig({ plugAliases: { [plugId]: alias } });
      setBanner({ tone: "ok", text: tr("已更新插座名称：{0}", alias) });
      loadEnergy(true);
    } catch (err) {
      setBanner({ tone: "error", text: err instanceof Error ? err.message : tr("保存插座名称失败") });
    } finally {
      setSaving(false);
    }
  };

  const sum = data?.summary;
  const currency = data?.currency || "¥";

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("机房功耗与用电监控")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("实时汇聚 Zigbee2MQTT 智能计量插座功率、24h 负荷曲线与电费估算（仅只读监控，防止误断电）")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {onOpenPortal &&
              portalTargets.map((t) => (
                <button
                  key={t.key}
                  type="button"
                  onClick={() => onOpenPortal(t.appId ?? "")}
                  className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
                >
                  {t.key === "xzg" ? tr("XZG 网关") : t.label}
                </button>
              ))}
            <button
              type="button"
              onClick={() => {
                if (data?.tariffRmbPerKwh) setTariffDraft(String(data.tariffRmbPerKwh));
                setConfigOpen((v) => !v);
              }}
              className="u5-btn u5-btn-secondary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
            >
              {tr("电价与命名")}
            </button>
            <button
              type="button"
              disabled={loadPhase !== "idle"}
              onClick={() => loadEnergy(true)}
              className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
            >
              {loadPhase === "refresh" ? tr("刷新中…") : tr("刷新")}
            </button>
          </div>
        </header>

        {configOpen && (
          <section className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] border-l-2 border-l-[var(--u5-blue)] bg-[var(--u5-surface)] p-4 text-[length:var(--u5-fs-xs)]">
            <div className="flex flex-wrap items-center gap-2.5">
              <span className="font-semibold text-[var(--u5-ink)]">{tr("电价单价 ({0}/kWh)", currency)}</span>
              <input
                type="number"
                step="0.01"
                min="0.01"
                max="20"
                value={tariffDraft}
                onChange={(e) => setTariffDraft(e.target.value)}
                className="u5-input h-[28px] w-[100px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-2.5 u5-mono text-[var(--u5-ink)]"
              />
              <span className="text-[var(--u5-ink-3)]">{tr("插座别名可直接在下方列表点击「重命名」编辑")}</span>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={saving}
                onClick={() => void handleSaveTariff()}
                className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
              >
                {saving ? tr("保存中…") : tr("保存电价")}
              </button>
              <button
                type="button"
                onClick={() => setConfigOpen(false)}
                className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {tr("取消")}
              </button>
            </div>
          </section>
        )}

        {banner && (
          <div
            className={`flex items-center justify-between gap-3 rounded-[var(--u5-r-xs)] px-3.5 py-2 text-[length:var(--u5-fs-xs)] ${
              banner.tone === "ok"
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
            }`}
          >
            <span>{banner.text}</span>
            <button type="button" onClick={() => setBanner(null)} className="opacity-75 hover:opacity-100">
              {tr("关闭")}
            </button>
          </div>
        )}

        {loadPhase === "initial" && !data ? (
          <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] py-12 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {tr("正在连接 Zigbee2MQTT 读取实时功耗…")}
          </div>
        ) : data && !data.configured ? (
          <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {tr("尚未配置 Zigbee2MQTT 能源接入（site.json 的 energy.z2mWsUrl），配置后即可实时监测机房功耗。")}
          </div>
        ) : data && !data.online ? (
          <div className="flex flex-col items-center gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-warn)]">
            <span>{tr("Zigbee2MQTT 网关暂时离线或连接超时")}</span>
            {data.error && <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{data.error}</span>}
          </div>
        ) : data && sum ? (
          <>
            <section className="grid grid-cols-2 gap-px overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-hairline)] sm:grid-cols-5">
              <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("实时总功率")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-blue)]">
                  {formatPowerW(sum.totalPowerW)}
                </span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {(sum.excludedPlugCount ?? 0) > 0
                    ? tr("{0} 主路 · 已去重 {1} 串联子路", sum.rootPlugCount ?? 1, sum.excludedPlugCount ?? 0)
                    : tr("{0}/{1} 插座在线", sum.onlinePlugs, sum.plugCount)}
                </span>
              </div>
              <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("预估日耗 / 今日已用")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {formatKwh(sum.estDailyKwh)}
                </span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("今日已用")} {formatKwh(sum.todayKwh)}
                </span>
              </div>
              <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("预估月电费")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-warn)]">
                  {formatCurrency(sum.estMonthlyCost, currency)}
                </span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {formatCurrency(sum.estDailyCost, currency)}/{tr("天")} · {currency}
                  {(data.tariffRmbPerKwh || 0.68).toFixed(2)}
                </span>
              </div>
              <div className="flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3">
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("24h 峰值功率")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {formatPowerW(sum.peakPower24hW)}
                </span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("近 24h")} {formatKwh(sum.last24hKwh)}
                </span>
              </div>
              <div className="col-span-2 flex flex-col gap-1 bg-[var(--u5-surface)] px-4 py-3 sm:col-span-1">
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("累计总电量")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ok)]">
                  {formatKwh(sum.totalEnergyKwh)}
                </span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {Math.round(sum.avgVoltageV || 0)}V / {(sum.totalCurrentA || 0).toFixed(2)}A
                </span>
              </div>
            </section>

            <section className="grid grid-cols-1 gap-4 lg:grid-cols-12">
              <div className="lg:col-span-7">
                <EnergyPowerChart data={data} />
              </div>
              <div className="lg:col-span-5">
                <PlugSharePanel segments={segments} subPlugs={subPlugs} totalPowerW={sum.totalPowerW} />
              </div>
            </section>

            <section className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] pb-2.5">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("智能计量插座明细")} ({sortedPlugs.length})
                </span>
                <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                  {tr("仅只读监控，禁止网页误切机房电源")}
                </span>
              </div>
              {sortedPlugs.length === 0 ? (
                <div className="py-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("暂未检测到计量插座")}
                </div>
              ) : (
                <div className="flex flex-col">
                  {sortedPlugs.map((plug) => (
                    <EnergyPlugRow
                      key={plug.id}
                      plug={plug}
                      colorVar={
                        plug.excludedFromTotal
                          ? "var(--u5-ink-3)"
                          : (colorByPlug.get(plug.id) ?? "var(--u5-blue)")
                      }
                      hasCascade={subPlugs.length > 0}
                      currency={currency}
                      saving={saving}
                      onSaveAlias={handleSaveAlias}
                    />
                  ))}
                </div>
              )}
            </section>
          </>
        ) : null}
      </div>
    </div>
  );
}
