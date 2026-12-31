import { useCallback, useEffect, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import { fetchManagedAPs, type ManagedAPItem } from "../../engine/api/controlPlaneApi";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  SegmentedCapacityBar,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";

function humanAuthBadge(ap: ManagedAPItem): { label: string; cls: string } {
  if (!ap.online) {
    return { label: tr("离线"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
  if (ap.driver === "miwifi") {
    if (ap.authStatus === "authenticated") {
      return { label: tr("小米官方 API · 已接管"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    }
    if (ap.authStatus === "credentials_required") {
      return { label: tr("待配置访问凭据"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    }
    return { label: tr("接口认证异常"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
  return { label: tr("OpenWrt 主控 · 在线"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
}

function humanTxPower(raw?: string): string {
  const v = (raw || "").trim().toLowerCase();
  if (v === "max" || v === "high") return tr("穿墙满档");
  if (v === "mid" || v === "medium") return tr("标准中档");
  if (v === "min" || v === "low") return tr("节能低档");
  return raw || "—";
}

function humanEncryption(raw?: string): string {
  const v = (raw || "").trim().toLowerCase();
  if (!v) return "";
  if (v === "psk2" || v === "psk2+ccmp") return "WPA2";
  if (v === "mixed-psk") return "WPA/WPA2";
  if (v.includes("sae")) return "WPA3";
  if (v === "none") return tr("未加密");
  return raw!;
}

function humanUptime(sec?: number): string {
  if (!sec || sec <= 0) return "";
  const days = Math.floor(sec / 86400);
  const hours = Math.floor((sec % 86400) / 3600);
  const mins = Math.floor((sec % 3600) / 60);
  if (days > 0) return tr("已运行 {0} 天 {1} 小时", days, hours);
  if (hours > 0) return tr("已运行 {0} 小时 {1} 分", hours, mins);
  return tr("已运行 {0} 分钟", Math.max(1, mins));
}

export function ManagedAPsStrip({ refreshTrigger }: { refreshTrigger: number }) {
  const [aps, setAps] = useState<ManagedAPItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [loadErr, setLoadErr] = useState("");

  const load = useCallback(async (manual = false) => {
    if (manual) setRefreshing(true);
    try {
      const res = await fetchManagedAPs();
      if (res?.ok && Array.isArray(res.aps)) {
        setAps(res.aps);
        setLoadErr("");
      }
    } catch (err) {
      setLoadErr(err instanceof Error ? err.message : tr("AP 实况读取失败"));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
  }, [load, refreshTrigger]);

  if (!loading && aps.length === 0 && !loadErr) return null;

  const onlineCount = aps.filter((a) => a.online).length;
  const panelTone: TelemetryTone =
    aps.length === 0 ? (loadErr ? "bad" : "offline") : onlineCount === aps.length ? "ok" : onlineCount > 0 ? "warn" : "bad";

  return (
    <InstrumentPanel
      title={tr("全屋无线 AP 实时状态")}
      tone={panelTone}
      badge={aps.length > 0 ? tr("{0}/{1} 台在线", onlineCount, aps.length) : undefined}
      badgeTone={panelTone}
      subtitle={tr("信道与功率调优已交由 AI 通过官方 API 统一执行")}
      actions={
        <button
          type="button"
          onClick={() => void load(true)}
          disabled={refreshing}
          className="u5-btn u5-btn-ghost u5-btn-sm inline-flex items-center gap-1"
          aria-label={tr("刷新 AP 状态")}
        >
          <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
          <span>{tr("刷新")}</span>
        </button>
      }
    >
      {loadErr && aps.length === 0 ? (
        <ActionEmptyState
          title={tr("AP 实况读取失败")}
          detail={loadErr}
          actionLabel={tr("重试")}
          onAction={() => void load(true)}
        />
      ) : loading && aps.length === 0 ? (
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <InstrumentSkeleton key={i} lines={3} minHeightClass="min-h-[124px]" />
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
          {aps.map((ap) => {
            const badge = humanAuthBadge(ap);
            const uptime = humanUptime(ap.uptimeSec);
            const memPct = typeof ap.memUsagePct === "number" && ap.memUsagePct > 0 ? Math.min(100, Math.round(ap.memUsagePct)) : null;
            return (
              <div
                key={ap.id}
                className="flex min-w-0 flex-col justify-between gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 p-3"
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-2 w-2 shrink-0 rounded-full ${
                          ap.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                        }`}
                      />
                      <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
                        {ap.name || ap.id}
                      </span>
                    </div>
                    <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {[ap.location, ap.ip, ap.hardware && ap.romVersion ? `${ap.hardware} · ${ap.romVersion}` : ap.model]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  </div>
                  <span className={`u5-badge shrink-0 ${badge.cls}`}>{badge.label}</span>
                </div>

                {ap.radios && ap.radios.length > 0 ? (
                  <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-2 text-[length:var(--u5-fs-xs)]">
                    {ap.radios.map((r) => (
                      <div key={r.wifiIndex} className="flex items-center justify-between gap-2">
                        <span className="u5-mono flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
                          <span
                            className={`h-1.5 w-1.5 rounded-full ${
                              r.band.includes("5") ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-ok)]"
                            }`}
                          />
                          {r.band} · CH {r.channel}
                          {r.bandwidth ? ` (${r.bandwidth}MHz)` : ""}
                        </span>
                        <span className="text-[var(--u5-ink-2)]">
                          {humanTxPower(r.txPower)}
                          {r.encryption ? ` · ${humanEncryption(r.encryption)}` : ""}
                        </span>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)]/80 px-2.5 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                    {ap.driver === "openwrt-ssh"
                      ? tr("网关无线射频数据已并入下方射频与频谱分析表")
                      : ap.error || tr("暂未获取到射频明细")}
                  </div>
                )}

                {memPct != null && (
                  <SegmentedCapacityBar
                    total={100}
                    heightClass="h-1.5"
                    segments={[
                      {
                        id: "mem",
                        label: tr("内存"),
                        value: memPct,
                        tone: memPct >= 85 ? "bad" : memPct >= 70 ? "warn" : "blue",
                        displayValue: `${memPct}%`,
                      },
                      {
                        id: "free",
                        label: tr("空闲"),
                        value: Math.max(0, 100 - memPct),
                        tone: "offline",
                        displayValue: `${Math.max(0, 100 - memPct)}%`,
                      },
                    ]}
                  />
                )}

                <div className="u5-mono flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  <span>
                    {typeof ap.cpuLoad === "number" && ap.cpuLoad > 0
                      ? tr("负载 {0}", ap.cpuLoad.toFixed(2))
                      : memPct != null
                        ? tr("内存占用 {0}%", memPct)
                        : ""}
                  </span>
                  <span>{uptime || (ap.online ? tr("状态正常") : tr("等待重连"))}</span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}
